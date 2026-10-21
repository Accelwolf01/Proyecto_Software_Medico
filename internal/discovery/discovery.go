// Package discovery anuncia el servidor en la red local mediante mDNS
// para que los clientes lo encuentren automáticamente (T7.3).
package discovery

import (
	"context"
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
	mu       sync.Mutex
	server   *mdns.Server
	addr     string
	port     int
	machineKey string
	version  string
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
func NewServer(addr string, port int, machineKey, version string) *Server {
	// Normalizar addr: si es "0.0.0.0" o "::", usar la IP local
	host := addr
	if host == "0.0.0.0" || host == "::" || host == "" {
		host = localIP()
	}
	return &Server{
		addr:       host,
		port:       port,
		machineKey: machineKey,
		version:    version,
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

	// Información del servicio para TXT records
	txt := []string{
		"version=" + s.version,
		"machine_key=" + s.machineKey,
		"path=/",
	}

	service, err := mdns.NewMDNSService(
		"Consultorio "+s.addr,     // Instance name
		ServiceType,               // Service type
		"",                        // Domain (empty = local)
		"",                        // Hostname (empty = auto)
		s.port,                    // Port
		[]net.IP{ip},              // IP (slice)
		txt,                       // TXT records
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

// localIP obtiene una IP local no-loopback para anunciarse en la red.
func localIP() string {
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
	Addr       string
	Port       int
	MachineKey string
	Version    string
	Host       string
}

// Discover busca servidores en la red local por un tiempo límite.
func Discover(ctx context.Context, timeoutSec int) ([]*ServerInfo, error) {
	timeout := time.Duration(timeoutSec) * time.Second
	results := make(chan *ServerInfo, 10)
	entries := make(chan *mdns.ServiceEntry, 10)

	go func() {
		for entry := range entries {
			if strings.HasSuffix(entry.Name, ServiceType+".") {
				info := parseEntry(entry)
				if info != nil {
					select {
					case results <- info:
					case <-ctx.Done():
						return
					}
				}
			}
		}
	}()

	// Configurar la consulta mDNS
	params := &mdns.QueryParam{
		Service:     ServiceType,
		Domain:      "local",
		Timeout:     timeout,
		Entries:     entries,
		DisableIPv6: true,
	}

	if err := mdns.Query(params); err != nil {
		close(entries)
		return nil, err
	}
	close(entries)

	var found []*ServerInfo
	for info := range results {
		found = append(found, info)
	}
	return found, nil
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
		if strings.HasPrefix(txt, "machine_key=") {
			info.MachineKey = strings.TrimPrefix(txt, "machine_key=")
		} else if strings.HasPrefix(txt, "version=") {
			info.Version = strings.TrimPrefix(txt, "version=")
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