// Package tls genera y gestiona certificados TLS auto-firmados para la red local (T7.5).
// Crea una CA propia y certificados de servidor con SAN para IP/hostname LAN.
package tls

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

// CertPaths contiene las rutas de los archivos de certificados.
type CertPaths struct {
	CARoot      string // ca.pem (certificado de la CA)
	CAKey       string // ca-key.pem (clave privada de la CA)
	ServerCert  string // server.pem (certificado del servidor)
	ServerKey   string // server-key.pem (clave del servidor)
}

// EnsureCerts genera la CA y el certificado del servidor si no existen.
// Devuelve las rutas y un *tls.Config listo para usar en http.Server.
func EnsureCerts(dataDir string, hostnames ...string) (*CertPaths, error) {
	paths := &CertPaths{
		CARoot:      filepath.Join(dataDir, "ca.pem"),
		CAKey:       filepath.Join(dataDir, "ca-key.pem"),
		ServerCert:  filepath.Join(dataDir, "server.pem"),
		ServerKey:   filepath.Join(dataDir, "server-key.pem"),
	}

	// Si ya existen, cargar y validar
	if filesExist(paths.CARoot, paths.CAKey, paths.ServerCert, paths.ServerKey) {
		cert, _, err := loadServerCert(paths.ServerCert, paths.ServerKey)
		if err == nil && cert != nil && certValidFor(cert, hostnames) {
			return paths, nil
		}
		// Si no son válidos para los hostnames actuales, regenerar solo server
	}

	// Generar CA si no existe
	caCert, caKey, err := loadOrCreateCA(paths.CARoot, paths.CAKey)
	if err != nil {
		return nil, fmt.Errorf("crear CA: %w", err)
	}

	// Generar certificado de servidor
	serverCert, serverKey, err := createServerCert(caCert, caKey, hostnames)
	if err != nil {
		return nil, fmt.Errorf("crear certificado servidor: %w", err)
	}

	// Guardar
	if err := saveCert(paths.ServerCert, serverCert); err != nil {
		return nil, err
	}
	if err := saveKey(paths.ServerKey, serverKey); err != nil {
		return nil, err
	}

	return paths, nil
}

func filesExist(paths ...string) bool {
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			return false
		}
	}
	return true
}

// loadOrCreateCA carga la CA existente o crea una nueva.
func loadOrCreateCA(caPath, keyPath string) (*x509.Certificate, *rsa.PrivateKey, error) {
	if filesExist(caPath, keyPath) {
		cert, key, err := loadCA(caPath, keyPath)
		if err == nil {
			return cert, key, nil
		}
	}
	// Crear nueva CA
	return createCA(caPath, keyPath)
}

func createCA(caPath, keyPath string) (*x509.Certificate, *rsa.PrivateKey, error) {
	caKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, err
	}

	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			Organization:       []string{"Consultorio Local"},
			OrganizationalUnit: []string{"Local CA"},
			CommonName:         "Consultorio Local CA",
		},
		NotBefore:             now,
		NotAfter:              now.AddDate(10, 0, 0), // 10 años
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
	}

	caCertDER, err := x509.CreateCertificate(rand.Reader, template, template, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, nil, err
	}

	caCert, err := x509.ParseCertificate(caCertDER)
	if err != nil {
		return nil, nil, err
	}

	if err := saveCert(caPath, caCert); err != nil {
		return nil, nil, err
	}
	if err := saveKey(keyPath, caKey); err != nil {
		return nil, nil, err
	}

	return caCert, caKey, nil
}

func loadCA(caPath, keyPath string) (*x509.Certificate, *rsa.PrivateKey, error) {
	certPEM, err := os.ReadFile(caPath)
	if err != nil {
		return nil, nil, err
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, nil, err
	}

	certBlock, _ := pem.Decode(certPEM)
	if certBlock == nil {
		return nil, nil, fmt.Errorf("no se pudo decodificar certificado CA")
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, nil, err
	}

	keyBlock, _ := pem.Decode(keyPEM)
	if keyBlock == nil {
		return nil, nil, fmt.Errorf("no se pudo decodificar clave CA")
	}
	key, err := x509.ParsePKCS1PrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, nil, err
	}

	return cert, key, nil
}

func createServerCert(caCert *x509.Certificate, caKey *rsa.PrivateKey, hostnames []string) (*x509.Certificate, *rsa.PrivateKey, error) {
	serverKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, err
	}

	// Serial aleatorio
	serial, _ := rand.Int(rand.Reader, new(big.Int).SetUint64(1<<62))

	var ips []net.IP
	var dnsNames []string
	for _, h := range hostnames {
		if ip := net.ParseIP(h); ip != nil {
			ips = append(ips, ip)
		} else {
			dnsNames = append(dnsNames, h)
		}
	}
	// Siempre agregar localhost y 127.0.0.1
	dnsNames = append(dnsNames, "localhost")
	ips = append(ips, net.IPv4(127, 0, 0, 1), net.IPv6loopback)

	template := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization:       []string{"Consultorio Local"},
			OrganizationalUnit: []string{"Server"},
			CommonName:         "consultorio.local",
		},
		NotBefore:    time.Now(),
		NotAfter:     time.Now().AddDate(2, 0, 0), // 2 años
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  ips,
		DNSNames:     dnsNames,
	}

	certDER, err := x509.CreateCertificate(rand.Reader, template, caCert, &serverKey.PublicKey, caKey)
	if err != nil {
		return nil, nil, err
	}

	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		return nil, nil, err
	}

	return cert, serverKey, nil
}

func certValidFor(cert *x509.Certificate, hostnames []string) bool {
	if time.Now().After(cert.NotAfter) || time.Now().Before(cert.NotBefore) {
		return false
	}
	for _, h := range hostnames {
		if ip := net.ParseIP(h); ip != nil {
			for _, certIP := range cert.IPAddresses {
				if certIP.Equal(ip) {
					return true
				}
			}
		} else {
			for _, dns := range cert.DNSNames {
				if dns == h {
					return true
				}
			}
		}
	}
	return false
}

func loadServerCert(certPath, keyPath string) (*x509.Certificate, *rsa.PrivateKey, error) {
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return nil, nil, err
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, nil, err
	}

	certBlock, _ := pem.Decode(certPEM)
	if certBlock == nil {
		return nil, nil, fmt.Errorf("no se pudo decodificar certificado servidor")
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, nil, err
	}

	keyBlock, _ := pem.Decode(keyPEM)
	if keyBlock == nil {
		return nil, nil, fmt.Errorf("no se pudo decodificar clave servidor")
	}
	key, err := x509.ParsePKCS1PrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, nil, err
	}

	return cert, key, nil
}

func saveCert(path string, cert *x509.Certificate) error {
	pemBlock := &pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}
	return os.WriteFile(path, pem.EncodeToMemory(pemBlock), 0600)
}

func saveKey(path string, key *rsa.PrivateKey) error {
	pemBlock := &pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}
	return os.WriteFile(path, pem.EncodeToMemory(pemBlock), 0600)
}

// TLSConfigForServer devuelve un *tls.Config con el certificado cargado.
func TLSConfigForServer(certPath, keyPath string) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		CipherSuites: []uint16{
			tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384,
			tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256,
			tls.TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305,
		},
		CurvePreferences: []tls.CurveID{
			tls.CurveP256,
			tls.CurveP384,
			tls.CurveP521,
			tls.X25519,
		},
	}, nil
}

// GetLocalHostnames devuelve IPs y hostnames locales para SAN del certificado.
func GetLocalHostnames() ([]string, error) {
	var hosts []string
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok && !ipnet.IP.IsLoopback() && ipnet.IP.To4() != nil {
			hosts = append(hosts, ipnet.IP.String())
		}
	}
	hostname, _ := os.Hostname()
	if hostname != "" {
		hosts = append(hosts, hostname)
	}
	hosts = append(hosts, "localhost", "127.0.0.1", "::1")
	return hosts, nil
}