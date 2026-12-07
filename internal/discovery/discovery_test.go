package discovery

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/hashicorp/mdns"
)

// TestServerInfoURL arma la dirección de conexión a partir del anuncio.
func TestServerInfoURL(t *testing.T) {
	casos := []struct {
		info     ServerInfo
		esperado string
	}{
		{ServerInfo{Addr: "192.168.1.50", Port: 8080, Scheme: "https"}, "https://192.168.1.50:8080"},
		{ServerInfo{Addr: "192.168.1.50", Port: 9090, Scheme: "http"}, "http://192.168.1.50:9090"},
		// Un anuncio viejo, sin el TXT del esquema, tiene que seguir sirviendo.
		{ServerInfo{Addr: "10.0.0.7", Port: 8080}, "https://10.0.0.7:8080"},
	}
	for _, caso := range casos {
		if got := caso.info.URL(); got != caso.esperado {
			t.Errorf("URL() = %q, se esperaba %q", got, caso.esperado)
		}
	}
}

// TestParseEntryReadsTheAnnouncement: el puerto, la versión y el esquema salen
// de los TXT records, que es lo único que el cliente puede leer sin conectarse.
func TestParseEntryReadsTheAnnouncement(t *testing.T) {
	entrada := &mdns.ServiceEntry{
		Name:       "Consultorio 192.168.1.50." + ServiceType + ".",
		AddrV4:     net.IPv4(192, 168, 1, 50).To4(),
		Port:       8080,
		InfoFields: []string{"version=1.0.0", "scheme=https", "path=/"},
	}
	info := parseEntry(entrada)
	if info == nil {
		t.Fatal("no se pudo interpretar el anuncio")
	}
	if info.Addr != "192.168.1.50" || info.Port != 8080 {
		t.Errorf("dirección = %s:%d", info.Addr, info.Port)
	}
	if info.Version != "1.0.0" {
		t.Errorf("versión = %q", info.Version)
	}
	if info.URL() != "https://192.168.1.50:8080" {
		t.Errorf("URL = %q", info.URL())
	}
}

// TestParseEntryIgnoresAnnouncementsWithoutAddress: un anuncio a medio armar no
// puede llegar al asistente como una opción vacía.
func TestParseEntryIgnoresAnnouncementsWithoutAddress(t *testing.T) {
	if info := parseEntry(&mdns.ServiceEntry{Port: 8080}); info != nil {
		t.Errorf("se aceptó un anuncio sin dirección: %+v", info)
	}
}

// TestDedupeCollapsesRepeatedAnnouncements: un mismo servidor responde una vez
// por interfaz; el asistente no puede listar el mismo consultorio cuatro veces.
func TestDedupeCollapsesRepeatedAnnouncements(t *testing.T) {
	entradas := []*ServerInfo{
		{Addr: "192.168.1.50", Port: 8080, Version: "1.0.0"},
		{Addr: "192.168.1.50", Port: 8080, Version: "1.0.0"},
		{Addr: "192.168.1.51", Port: 8080, Version: "1.0.0"},
		{Addr: "192.168.1.50", Port: 8080, Version: "2.0.0"},
		nil,
	}
	salida := dedupe(entradas)
	if len(salida) != 2 {
		t.Fatalf("quedaron %d servidores, se esperaban 2: %+v", len(salida), salida)
	}
	if salida[0].Addr != "192.168.1.50" || salida[1].Addr != "192.168.1.51" {
		t.Errorf("se perdió el orden o la dirección: %+v", salida)
	}
}

// TestNewServerFallsBackToTheLocalIP: anunciar "0.0.0.0" no le dice nada a un
// puesto; el anuncio tiene que llevar una dirección concreta.
func TestNewServerFallsBackToTheLocalIP(t *testing.T) {
	for _, entrada := range []string{"0.0.0.0", "::", ""} {
		srv := NewServer(entrada, 8080, "1.0.0", "https")
		if srv.Addr() == "" || srv.Addr() == "0.0.0.0" || srv.Addr() == "::" {
			t.Errorf("NewServer(%q) anunciaría %q", entrada, srv.Addr())
		}
		if srv.Port() != 8080 {
			t.Errorf("puerto = %d", srv.Port())
		}
	}
}

// TestDiscoverTerminaSinServidores: la búsqueda del asistente tiene que
// terminar siempre. Antes se colgaba para siempre y el botón «Buscar en la red»
// dejaba el pedido HTTP abierto hasta que el navegador cortaba solo.
func TestDiscoverTerminaSinServidores(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	hecho := make(chan error, 1)
	go func() {
		_, err := Discover(ctx, 1)
		hecho <- err
	}()

	select {
	case err := <-hecho:
		// Con o sin servidores en la red, lo único inaceptable es no volver.
		// Un error de red es un resultado legítimo de esta máquina.
		_ = err
	case <-time.After(20 * time.Second):
		t.Fatal("Discover no terminó: la búsqueda en la red se cuelga")
	}
}

// TestStartRefusesToAnnounceLoopback: si el servidor escucha sólo en 127.0.0.1,
// anunciarlo llevaría a los demás equipos a intentar conectarse consigo mismos.
func TestStartRefusesToAnnounceLoopback(t *testing.T) {
	srv := NewServer("127.0.0.1", 8080, "1.0.0", "https")
	if err := srv.Start(context.Background()); err == nil {
		_ = srv.Stop()
		t.Fatal("se anunció en la red un servidor que sólo escucha en loopback")
	}
}

// TestEsDelServicio: el nombre completo de una instancia incluye la instancia
// delante del tipo, así que comparar contra el final del nombre descartaba
// todos los anuncios reales.
func TestEsDelServicio(t *testing.T) {
	casos := []struct {
		nombre   string
		esperado bool
	}{
		{"Consultorio 192.168.10.49._consultorios._tcp.local.", true},
		{"_consultorios._tcp.local.", true},
		{"Impresora del consultorio._ipp._tcp.local.", false},
		{"", false},
	}
	for _, caso := range casos {
		if got := esDelServicio(caso.nombre); got != caso.esperado {
			t.Errorf("esDelServicio(%q) = %v, se esperaba %v", caso.nombre, got, caso.esperado)
		}
	}
}

// TestThePairingKeyIsNotAnnounced: la clave viajaba en un TXT record, o sea que
// cualquiera en la red local la leía y el emparejamiento no separaba nada.
func TestThePairingKeyIsNotAnnounced(t *testing.T) {
	srv := NewServer("192.168.1.50", 8080, "1.0.0", "https")
	for _, txt := range srv.announcementFields() {
		if len(txt) >= 12 && txt[:12] == "machine_key=" {
			t.Errorf("el anuncio publica la clave de emparejamiento: %q", txt)
		}
	}
}
