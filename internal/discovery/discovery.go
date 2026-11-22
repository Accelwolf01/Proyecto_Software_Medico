// Package discovery anuncia el servidor en la red local mediante mDNS
// para que los clientes lo encuentren automáticamente (T7.3).
package discovery

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/mdns"
)

// ServiceType es el tipo de servicio mDNS que anunciamos.
const ServiceType = "_consultorios._tcp"

// Server anuncia la presencia del servidor en la red local.
type Server struct {
	mu      sync.Mutex
	server  *mdns.Server
	addr    string
	port    int
	version string
	scheme  string
}

// Addr devuelve la dirección IP que se anuncia.
func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addr
}

// Port devuelve el puerto que se anuncia.
func (s *Server) Port() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.port
}

// NewServer crea un anunciante mDNS para el servidor.
//
// scheme viaja en los TXT records porque no siempre es https: si el certificado
// no se pudo generar, el servidor atiende en http y el cliente tiene que saberlo
// antes de intentar conectarse.
//
// La clave de emparejamiento NO se anuncia: si viajara en un TXT record,
// cualquiera en la red local la leería y el emparejamiento dejaría de ser una
// barrera. La clave se escribe a mano una vez, en el asistente del puesto.
func NewServer(addr string, port int, version, scheme string) *Server {
	// Normalizar addr: si es "0.0.0.0" o "::", usar la IP local
	host := addr
	if host == "0.0.0.0" || host == "::" || host == "" {
		host = localIP()
	}
	if scheme == "" {
		scheme = "https"
	}
	return &Server{
		addr:    host,
		port:    port,
		version: version,
		scheme:  scheme,
	}
}

// Start inicia el anuncio mDNS.
func (s *Server) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.server != nil {
		return nil // ya iniciado
	}

	// Obtener IP local para el registro
	ip := net.ParseIP(s.addr)
	if ip == nil {
		// Intentar resolver si es hostname
		addrs, err := net.LookupIP(s.addr)
		if err != nil || len(addrs) == 0 {
			ip = net.ParseIP(localIP())
		} else {
			ip = addrs[0]
		}
	}

	// Un servidor que escucha sólo en loopback no es alcanzable desde ningún
	// puesto: anunciarlo haría que el asistente de los demás equipos ofreciera
	// una dirección que apunta a sí mismos.
	if ip.IsLoopback() {
		return fmt.Errorf("el servidor escucha sólo en %s: no se anuncia en la red local", s.addr)
	}

	// Información del servicio para TXT records
	txt := s.announcementFields()

	service, err := mdns.NewMDNSService(
		"Consultorio "+s.addr, // Instance name
		ServiceType,           // Service type
		"",                    // Domain (empty = local)
		"",                    // Hostname (empty = auto)
		s.port,                // Port
		[]net.IP{ip},          // IP (slice)
		txt,                   // TXT records
	)
	if err != nil {
		return fmt.Errorf("crear servicio mDNS: %w", err)
	}

	s.server, err = mdns.NewServer(&mdns.Config{Zone: service})
	if err != nil {
		return fmt.Errorf("iniciar servidor mDNS: %w", err)
	}

	return nil
}

// Stop detiene el anuncio mDNS.
func (s *Server) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.server != nil {
		err := s.server.Shutdown()
		s.server = nil
		return err
	}
	return nil
}

// announcementFields arma los TXT records del anuncio mDNS.
//
// La clave de emparejamiento no viaja acá a propósito: un TXT record lo lee
// cualquiera en la red local y la clave dejaría de separar un puesto de
// trabajo de cualquier otro equipo.
func (s *Server) announcementFields() []string {
	return []string{
		"version=" + s.version,
		"scheme=" + s.scheme,
		"path=/",
	}
}

// localIP obtiene la IP con la que el servidor es alcanzable desde la red del
// consultorio.
//
// No alcanza con tomar la primera interfaz no-loopback: una VPN de soporte
// remoto (Hamachi, Radmin, Tailscale) también es una interfaz, aparece antes y
// deja el anuncio apuntando a una red que los puestos no comparten. Se pregunta
// por la interfaz de salida, que es la que tiene la ruta por defecto. La
// conexión UDP no envía un solo paquete: sólo consulta la tabla de rutas.
func localIP() string {
	if conn, err := net.Dial("udp4", "192.0.2.1:80"); err == nil {
		defer conn.Close()
		if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok {
			if ip := addr.IP.To4(); ip != nil && !ip.IsLoopback() {
				return ip.String()
			}
		}
	}

	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "127.0.0.1"
	}
	for _, addr := range addrs {
		if ipnet, ok := addr.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
			if ipnet.IP.To4() != nil {
				return ipnet.IP.String()
			}
		}
	}
	return "127.0.0.1"
}

// Client descubre servidores en la red local.
type Client struct {
	results chan *ServerInfo
	done    chan struct{}
	wg      sync.WaitGroup
}

// ServerInfo contiene la información de un servidor descubierto.
type ServerInfo struct {
	Addr    string
	Port    int
	Version string
	Host    string
	Scheme  string
}

// URL devuelve la dirección con la que el puesto se conecta al servidor.
func (i *ServerInfo) URL() string {
	scheme := i.Scheme
	if scheme == "" {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s:%d", scheme, i.Addr, i.Port)
}

// Discover busca servidores en la red local por un tiempo límite.
//
// Un mismo servidor responde varias veces (una por cada interfaz y por cada
// registro del anuncio), así que el resultado se deduplica por dirección: sin
// eso el asistente mostraría el mismo consultorio cuatro veces.
//
// Dos detalles del paquete mDNS obligan a la forma de este código. El canal de
// entradas NO se cierra al terminar la consulta, así que se lee hasta vaciarlo
// en vez de recorrerlo con range: un range sobre ese canal no termina nunca, y
// con él quedaba colgado el pedido del asistente. Y la consulta se lanza por
// QueryContext, que sí respeta la cancelación; Query pelado ignoraba el contexto
// y podía sobrevivir al corte del cliente.
func Discover(ctx context.Context, timeoutSec int) ([]*ServerInfo, error) {
	if timeoutSec <= 0 {
		timeoutSec = 3
	}

	entries := make(chan *mdns.ServiceEntry, 64)

	params := &mdns.QueryParam{
		Service:     ServiceType,
		Domain:      "local",
		Timeout:     time.Duration(timeoutSec) * time.Second,
		Entries:     entries,
		DisableIPv6: true,
	}

	// El contexto del pedido HTTP ya trae su propio plazo; si no lo trae, la
	// búsqueda se acota sola para no dejar al asistente esperando sin fin.
	consulta := ctx
	if _, tienePlazo := ctx.Deadline(); !tienePlazo {
		var cancel context.CancelFunc
		consulta, cancel = context.WithTimeout(ctx, time.Duration(timeoutSec+2)*time.Second)
		defer cancel()
	}

	if err := mdns.QueryContext(consulta, params); err != nil {
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
	}

	var encontrados []*ServerInfo
	for {
		select {
		case entry, abierto := <-entries:
			if !abierto {
				return dedupe(encontrados), nil
			}
			if entry == nil || !esDelServicio(entry.Name) {
				continue
			}
			if info := parseEntry(entry); info != nil {
				encontrados = append(encontrados, info)
			}
		default:
			return dedupe(encontrados), nil
		}
	}
}

// dedupe deja un solo registro por dirección: un servidor responde una vez por
// interfaz y por registro del anuncio, y el asistente no debe mostrar el mismo
// consultorio cuatro veces.
func dedupe(entradas []*ServerInfo) []*ServerInfo {
	vistos := map[string]bool{}
	salida := make([]*ServerInfo, 0, len(entradas))
	for _, info := range entradas {
		if info == nil {
			continue
		}
		clave := info.URL()
		if vistos[clave] {
			continue
		}
		vistos[clave] = true
		salida = append(salida, info)
	}
	return salida
}

// esDelServicio distingue las respuestas del consultorio de cualquier otro
// servicio mDNS de la red.
//
// El nombre completo de una instancia es "Consultorio <ip>.<tipo>.local.", así
// que comparar el final contra el tipo de servicio nunca coincide: hay que
// buscar el tipo como segmento del nombre.
func esDelServicio(nombre string) bool {
	if nombre == "" {
		return false
	}
	return strings.Contains("."+nombre, "."+ServiceType+".")
}

func parseEntry(entry *mdns.ServiceEntry) *ServerInfo {
	if len(entry.AddrV4) == 0 && len(entry.AddrV6) == 0 {
		return nil
	}
	var ip string
	if len(entry.AddrV4) > 0 {
		// AddrV4 es []byte (4 bytes por IP)
		if len(entry.AddrV4) >= 4 {
			ip = net.IP(entry.AddrV4[:4]).String()
		}
	} else if len(entry.AddrV6) > 0 {
		if len(entry.AddrV6) >= 16 {
			ip = net.IP(entry.AddrV6[:16]).String()
		}
	}
	if ip == "" {
		return nil
	}

	info := &ServerInfo{
		Addr: ip,
		Port: entry.Port,
		Host: entry.Host,
	}
	for _, txt := range entry.InfoFields {
		switch {
		case strings.HasPrefix(txt, "version="):
			info.Version = strings.TrimPrefix(txt, "version=")
		case strings.HasPrefix(txt, "scheme="):
			info.Scheme = strings.TrimPrefix(txt, "scheme=")
		}
	}
	return info
}

// DiscoverOne busca y devuelve el primer servidor encontrado.
func DiscoverOne(ctx context.Context, timeoutSec int) (*ServerInfo, error) {
	servers, err := Discover(ctx, timeoutSec)
	if err != nil {
		return nil, err
	}
	if len(servers) == 0 {
		return nil, fmt.Errorf("no se encontró ningún servidor en la red")
	}
	return servers[0], nil
}
