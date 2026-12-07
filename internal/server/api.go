package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/auth"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/client"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/discovery"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/permissions"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/provision"
)

// handleSetupStatus informa si falta el arranque inicial.
func (s *server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"setup_required": s.isSetupRequired()})
}

// setupRequest es el cuerpo del arranque inicial.
type setupRequest struct {
	Mode     string `json:"mode"`    // "server" | "client"
	Profile  string `json:"profile"` // "dental" | "medical" | "mixed"
	FullName string `json:"full_name"`
	Username string `json:"username"`
	Password string `json:"password"`
	// Demo carga los cinco pacientes de prueba con historia clínica firmada.
	// Es opcional a propósito: esas atenciones son inmutables y no se borran.
	Demo bool `json:"demo"`
	// Para modo cliente: dirección del servidor y clave de emparejamiento
	ServerAddress string `json:"server_address"`
	ServerKey     string `json:"server_key"`
}

// handleSetup crea el primer superadministrador (modo servidor) o registra
// un cliente (modo cliente). Solo funciona mientras no exista ningún usuario
// (servidor) o configuración de cliente.
func (s *server) handleSetup(w http.ResponseWriter, r *http.Request) {
	var in setupRequest
	if !decodeJSON(w, r, &in) {
		return
	}

	// Validar modo
	if in.Mode != "server" && in.Mode != "client" {
		writeError(w, http.StatusBadRequest, "modo inválido: debe ser 'server' o 'client'")
		return
	}

	if !s.isSetupRequired() {
		// El cuerpo se lee antes de la barrera para poder explicar el caso del
		// puesto cliente: en un equipo que ya es servidor, emparejarlo como
		// cliente dejaría la instalación a medias.
		if in.Mode == "client" {
			writeError(w, http.StatusConflict, "este equipo ya está configurado como servidor del consultorio; para usarlo como puesto hay que instalarlo como cliente")
			return
		}
		writeError(w, http.StatusConflict, "el sistema ya fue configurado")
		return
	}

	if in.Mode == "server" {
		// Modo servidor: crear superadministrador, generar clave de máquina
		// Sin perfil explícito se asume medicina general: el consultorio médico es
		// el caso base y una especialidad extra se habilita después, no al revés.
		if in.Profile == "" {
			in.Profile = "medical"
		}
		if in.Profile != "dental" && in.Profile != "medical" && in.Profile != "mixed" {
			writeError(w, http.StatusBadRequest, "perfil inválido: debe ser 'dental', 'medical' o 'mixed'")
			return
		}
		if in.FullName == "" || in.Username == "" || in.Password == "" {
			writeError(w, http.StatusBadRequest, "faltan datos del administrador")
			return
		}

		user, err := s.opts.Users.Create(r.Context(), 0, auth.CreateUserInput{
			Username:     in.Username,
			FullName:     in.FullName,
			Password:     auth.PersonCredential(in.Password),
			IsSuperadmin: true,
		})
		if err != nil {
			writeServiceError(w, err)
			return
		}

		// Generar y guardar clave de máquina para emparejamiento (T7.2)
		machineKey, err := generateMachineKey()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "no se pudo generar la clave del servidor")
			return
		}
		if err := s.saveMachineKey(r.Context(), machineKey); err != nil {
			writeServiceError(w, err)
			return
		}

		// Aplicar perfil: habilitar especialidades según perfil
		if err := s.applyProfile(r.Context(), in.Profile); err != nil {
			writeServiceError(w, err)
			return
		}

		// Completar el sistema inicial: roles de trabajo y cuentas genéricas.
		// Una falla acá no deja al consultorio sin administrador: se informa en
		// la respuesta y todo eso se puede crear a mano desde Usuarios.
		var (
			accounts     []provision.Account
			demoPatients int
			warnings     []string
		)
		if s.opts.Provision != nil {
			primary := "medicine"
			if in.Profile == "dental" {
				primary = "dentistry"
			}
			structure, err := s.opts.Provision.EnsureStructure(r.Context(), user.ID, primary)
			if err != nil {
				log.Printf("ADVERTENCIA: no se pudo completar el sistema inicial: %v", err)
				warnings = append(warnings, "No se pudieron crear las cuentas genéricas: "+err.Error())
			} else {
				accounts = structure.Accounts
				if in.Demo {
					cargados, err := s.opts.Provision.SeedDemoPatientsOnly(r.Context(), user.ID)
					if err != nil {
						log.Printf("ADVERTENCIA: no se pudieron cargar los datos de demostración: %v", err)
						warnings = append(warnings, "No se pudieron cargar los pacientes de demostración: "+err.Error())
					} else {
						demoPatients = cargados
					}
				}
			}
		}

		s.setSetupComplete()
		if err := s.startSession(w, r, user); err != nil {
			writeError(w, http.StatusInternalServerError, "se creó el administrador, pero no se pudo iniciar sesión")
			return
		}
		payload, err := s.identityPayload(r.Context(), user)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "no se pudieron resolver los permisos")
			return
		}
		// Incluir clave de máquina en la respuesta para que el admin la anote
		payload["machine_key"] = machineKey
		payload["accounts"] = accounts
		payload["demo_patients"] = demoPatients
		if len(warnings) > 0 {
			payload["warnings"] = warnings
		}
		writeJSON(w, http.StatusCreated, payload)
		return
	}

	// Modo cliente: este equipo pasa a ser un puesto de trabajo del consultorio.
	s.pairClient(w, r, in)
}

// pairClient empareja este equipo con el servidor del consultorio.
//
// El servidor usa una CA propia, así que el puesto no puede validar su
// certificado de entrada y el navegador tampoco. El emparejamiento lo resuelve
// en dos pasos: primero baja el certificado de la CA por una conexión todavía no
// verificada y, desde ahí, comprueba la clave con esa CA ya fijada. Si la clave
// es correcta, la CA que bajó es la del servidor real: quien la hubiera servido
// desde otro equipo habría tenido que reenviar el POST, y con él la clave. Ese
// certificado queda guardado y es el que el puesto usa de ahí en adelante.
func (s *server) pairClient(w http.ResponseWriter, r *http.Request, in setupRequest) {
	addr := client.NormalizeAddress(in.ServerAddress)
	if addr == "" {
		writeError(w, http.StatusBadRequest, "la dirección del servidor no es válida: escribila como https://192.168.1.50:8080")
		return
	}
	clave := strings.TrimSpace(in.ServerKey)
	if clave == "" {
		writeError(w, http.StatusBadRequest, "falta la clave del servidor")
		return
	}

	caPEM, err := fetchServerCA(r.Context(), addr)
	if err != nil {
		writeError(w, http.StatusBadGateway, "no se pudo obtener el certificado del servidor: "+err.Error())
		return
	}

	cfg := &client.Config{
		Mode:          "client",
		ServerAddress: addr,
		ServerKey:     clave,
		CAPEM:         caPEM,
		PairedAt:      time.Now().Format(time.RFC3339),
	}
	if err := verifyServerPairing(r.Context(), cfg); err != nil {
		writeError(w, http.StatusUnauthorized, "no se pudo emparejar con el servidor: "+err.Error())
		return
	}
	if s.opts.ClientConfigDir == "" {
		writeError(w, http.StatusInternalServerError, "no se sabe dónde guardar el emparejamiento en este equipo")
		return
	}
	if err := client.Save(s.opts.ClientConfigDir, cfg); err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudo guardar el emparejamiento: "+err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"mode":           "client",
		"server_address": addr,
		"paired":         true,
		"ca_saved":       caPEM != "",
	})
}

// fetchServerCA baja el certificado de la CA del servidor.
//
// La conexión de esta descarga no verifica el certificado a propósito: es el
// paso que establece la confianza. Lo que se baja se valida como PEM y se usa
// inmediatamente para verificar la conexión del emparejamiento.
func fetchServerCA(ctx context.Context, addr string) (string, error) {
	cliente := &http.Client{
		Timeout: 8 * time.Second,
		Transport: &http.Transport{
			Proxy:           http.ProxyFromEnvironment,
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true},
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr+"/api/setup/ca", nil)
	if err != nil {
		return "", err
	}
	resp, err := cliente.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("el servidor respondió %d", resp.StatusCode)
	}
	var out struct {
		PEM string `json:"pem"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return "", fmt.Errorf("respuesta ilegible: %w", err)
	}
	if out.PEM == "" {
		return "", errors.New("el servidor no devolvió su certificado")
	}
	// Un PEM sin certificado dejaría al puesto sin forma de validar la conexión
	// y el error aparecería más tarde, lejos de la causa.
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(out.PEM)) {
		return "", errors.New("lo que devolvió el servidor no es un certificado PEM válido")
	}
	return out.PEM, nil
}

// verifyServerPairing comprueba la clave del servidor con su CA ya fijada.
func verifyServerPairing(ctx context.Context, cfg *client.Config) error {
	cliente, err := client.HTTPClient(cfg)
	if err != nil {
		return err
	}
	cuerpo, err := json.Marshal(map[string]string{"key": cfg.ServerKey})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.ServerAddress+"/api/setup/pairing", bytes.NewReader(cuerpo))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := cliente.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized:
		return errors.New("la clave del servidor no coincide")
	default:
		return fmt.Errorf("el servidor respondió %d", resp.StatusCode)
	}
}

// handleServerCA entrega el certificado de la CA para que un puesto pueda
// confiar en este servidor. Es información pública: no identifica pacientes ni
// da acceso a nada por sí sola.
func (s *server) handleServerCA(w http.ResponseWriter, r *http.Request) {
	if s.opts.DataDir == "" {
		writeError(w, http.StatusNotFound, "este servidor no tiene una carpeta de datos configurada")
		return
	}
	data, err := os.ReadFile(filepath.Join(s.opts.DataDir, "ca.pem"))
	if err != nil {
		writeError(w, http.StatusNotFound, "este servidor todavía no generó su certificado")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"pem": string(data)})
}

// handleDiscovery busca servidores del consultorio en la red local.
//
// Lo consulta el asistente del puesto: sin esto, quien instala tiene que
// averiguar a mano la IP del servidor, que es exactamente donde se traba una
// instalación en un consultorio.
func (s *server) handleDiscovery(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()

	buscar := s.opts.Discover
	if buscar == nil {
		buscar = discovery.Discover
	}
	encontrados, err := buscar(ctx, 3)
	if err != nil {
		writeError(w, http.StatusBadGateway, "no se pudo buscar servidores en la red: "+err.Error())
		return
	}
	type servidorJSON struct {
		Address string `json:"address"`
		URL     string `json:"url"`
		Host    string `json:"host,omitempty"`
		Version string `json:"version,omitempty"`
	}
	lista := make([]servidorJSON, 0, len(encontrados))
	for _, srv := range encontrados {
		lista = append(lista, servidorJSON{Address: srv.URL(), URL: srv.URL(), Host: srv.Host, Version: srv.Version})
	}
	writeJSON(w, http.StatusOK, map[string]any{"servers": lista})
}

// handleClientTrustCA instala el certificado del servidor en el almacén del
// usuario del puesto, para que el navegador abra el sistema sin advertencias.
func (s *server) handleClientTrustCA(w http.ResponseWriter, r *http.Request) {
	if s.opts.ClientConfigDir == "" {
		writeError(w, http.StatusConflict, "este equipo no tiene una carpeta de configuración de puesto")
		return
	}
	cfg, err := client.Load(s.opts.ClientConfigDir)
	if err != nil {
		writeError(w, http.StatusConflict, "todavía no hay un emparejamiento guardado en este equipo")
		return
	}
	confiable, err := client.TrustCA(cfg.CAPEM)
	if err != nil {
		// No es un fallo del emparejamiento: el puesto ya funciona y puede
		// abrir el sistema. Lo único que cambia es que el navegador va a pedir
		// aceptar la conexión la primera vez.
		writeJSON(w, http.StatusOK, map[string]any{
			"trusted": false,
			"reason":  err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"trusted": confiable})
}

// generateMachineKey genera una clave aleatoria para el emparejamiento servidor-cliente.
func generateMachineKey() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// saveMachineKey guarda la clave de máquina en la base de datos.
func (s *server) saveMachineKey(ctx context.Context, key string) error {
	if s.opts.Auditor == nil {
		return nil
	}
	// Se guarda como configuración del sistema; auditoría implícita
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO system_config (key, value) VALUES ('machine_key', ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key)
	return err
}

// applyProfile habilita especialidades según el perfil elegido.
func (s *server) applyProfile(ctx context.Context, profile string) error {
	if s.opts.Catalog == nil {
		return nil
	}
	var toEnable []string
	switch profile {
	case "dental":
		toEnable = []string{"dentistry"}
	case "medical":
		toEnable = []string{"medicine"}
	case "mixed":
		toEnable = []string{"medicine", "dentistry"}
	}
	for _, code := range toEnable {
		if _, err := s.opts.Catalog.SetEnabled(ctx, 0, code, true); err != nil {
			return err
		}
	}
	return nil
}

// handleSetupPairing verifica la clave de emparejamiento del servidor.
// Es llamado por el cliente durante el modo cliente para validar la clave.
func (s *server) handleSetupPairing(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key string `json:"key"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.Key == "" {
		writeError(w, http.StatusBadRequest, "falta la clave")
		return
	}
	// Leer la clave de máquina guardada
	var storedKey string
	err := s.db.QueryRowContext(r.Context(),
		`SELECT value FROM system_config WHERE key = 'machine_key'`).Scan(&storedKey)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "clave de máquina no configurada")
		return
	}
	if in.Key != storedKey {
		writeError(w, http.StatusUnauthorized, "clave de emparejamiento inválida")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// loginRequest es el cuerpo del inicio de sesión.
type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// handleLogin valida las credenciales y abre una sesión.
func (s *server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in loginRequest
	if !decodeJSON(w, r, &in) {
		return
	}

	user, err := s.opts.Users.Authenticate(r.Context(), in.Username, auth.PersonCredential(in.Password))
	if err != nil {
		// El intento fallido se audita sin actor. Nunca se registra la contraseña.
		s.auditEvent(r, 0, "session.login_failed", "user", "", fmt.Sprintf(`{"username":%q}`, in.Username))
		writeError(w, http.StatusUnauthorized, "usuario o contraseña incorrectos")
		return
	}

	if err := s.startSession(w, r, user); err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudo iniciar la sesión")
		return
	}
	payload, err := s.identityPayload(r.Context(), user)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudieron resolver los permisos")
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

// handleLogout cierra la sesión vigente.
func (s *server) handleLogout(w http.ResponseWriter, r *http.Request) {
	rc := currentRequest(r)
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		if err := s.opts.Sessions.Close(r.Context(), cookie.Value); err != nil {
			writeServiceError(w, err)
			return
		}
	}
	http.SetCookie(w, s.clearSessionCookie())
	s.auditEvent(r, rc.user.ID, "session.logout", "session", strconv.FormatInt(rc.session.ID, 10), "")
	w.WriteHeader(http.StatusNoContent)
}

// handleMe devuelve la identidad y los permisos efectivos del usuario actual.
func (s *server) handleMe(w http.ResponseWriter, r *http.Request) {
	rc := currentRequest(r)
	payload, err := s.identityPayload(r.Context(), rc.user)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudieron resolver los permisos")
		return
	}
	// La pantalla de bloqueo necesita saber que la sesión está bloqueada sin
	// intentar operar.
	payload["locked"] = rc.session.Locked()
	writeJSON(w, http.StatusOK, payload)
}

// changeOwnPasswordRequest es el cuerpo para cambiar la propia contraseña.
type changeOwnPasswordRequest struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

// handleChangeOwnPassword permite al usuario autenticado cambiar su contraseña
// verificando la actual. Cierra todas sus sesiones; deberá volver a iniciar sesión.
func (s *server) handleChangeOwnPassword(w http.ResponseWriter, r *http.Request) {
	var in changeOwnPasswordRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.OldPassword) == "" || strings.TrimSpace(in.NewPassword) == "" {
		writeError(w, http.StatusBadRequest, "ambas contraseñas son obligatorias")
		return
	}
	rc := currentRequest(r)
	if err := s.opts.Users.ChangePassword(r.Context(), rc.user.ID, auth.PersonCredential(in.OldPassword), auth.PersonCredential(in.NewPassword)); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changed": true})
}

// handleListPermissions devuelve el catálogo de capacidades declaradas.
func (s *server) handleListPermissions(w http.ResponseWriter, r *http.Request) {
	defs := s.opts.Perms.Registry().All()
	items := make([]map[string]string, 0, len(defs))
	for _, def := range defs {
		items = append(items, map[string]string{"key": def.Key, "module": def.Module, "description": def.Description})
	}
	writeJSON(w, http.StatusOK, map[string]any{"permissions": items})
}

// handleListRoles devuelve los roles como datos, para asignarlos en la interfaz.
func (s *server) handleListRoles(w http.ResponseWriter, r *http.Request) {
	roles, err := s.opts.Perms.ListRoles(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	items := make([]map[string]any, 0, len(roles))
	for _, role := range roles {
		items = append(items, map[string]any{
			"id": role.ID, "name": role.Name, "description": role.Description,
			"is_system": role.IsSystem, "disabled": role.Disabled,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"roles": items})
}

// handleListUsers lista las cuentas, sin exponer nunca la contraseña ni su hash.
// Cada cuenta viaja con las especialidades que ejerce: es lo que la pantalla y
// la agenda necesitan para saber quién puede recibir pacientes.
func (s *server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.opts.Users.List(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}

	porUsuario := map[int64][]string{}
	if s.opts.Catalog != nil {
		porUsuario, err = s.opts.Catalog.SpecialtiesByUser(r.Context())
		if err != nil {
			writeServiceError(w, err)
			return
		}
	}

	items := make([]map[string]any, 0, len(users))
	for _, user := range users {
		item := userJSON(user)
		item["specialties"] = specialtiesListJSON(porUsuario[user.ID])
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": items})
}

// createUserRequest es el cuerpo de alta de usuario.
type createUserRequest struct {
	FullName       string `json:"full_name"`
	Username       string `json:"username"`
	Password       string `json:"password"`
	RoleID         int64  `json:"role_id"`
	IsSuperadmin   bool   `json:"is_superadmin"`
	DocumentType   string `json:"document_type"`
	DocumentNumber string `json:"document_number"`
}

// handleCreateUser crea una cuenta y audita la acción del administrador.
func (s *server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var in createUserRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	rc := currentRequest(r)
	user, err := s.opts.Users.Create(r.Context(), rc.user.ID, auth.CreateUserInput{
		Username:       in.Username,
		FullName:       in.FullName,
		Password:       auth.PersonCredential(in.Password),
		RoleID:         in.RoleID,
		IsSuperadmin:   in.IsSuperadmin,
		DocumentType:   in.DocumentType,
		DocumentNumber: in.DocumentNumber,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user": userJSON(user)})
}

// updateUserRequest usa punteros para distinguir un campo ausente de uno vacío.
type updateUserRequest struct {
	FullName     *string `json:"full_name"`
	RoleID       *int64  `json:"role_id"`
	IsSuperadmin *bool   `json:"is_superadmin"`
}

// handleUpdateUser edita los datos o el rol de una cuenta.
func (s *server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in updateUserRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	rc := currentRequest(r)
	user, err := s.opts.Users.Update(r.Context(), rc.user.ID, id, auth.UpdateUserInput{
		FullName:     in.FullName,
		RoleID:       in.RoleID,
		IsSuperadmin: in.IsSuperadmin,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": userJSON(user)})
}

// handleDisableUser desactiva una cuenta, respetando la protección del último
// superadministrador activo.
func (s *server) handleDisableUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	rc := currentRequest(r)
	if err := s.opts.Users.Disable(r.Context(), rc.user.ID, id); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleEnableUser vuelve a habilitar una cuenta.
func (s *server) handleEnableUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	rc := currentRequest(r)
	if err := s.opts.Users.Enable(r.Context(), rc.user.ID, id); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// overrideRequest es el cuerpo de una excepción individual.
type overrideRequest struct {
	Permission string `json:"permission"`
	Effect     string `json:"effect"`
	Reason     string `json:"reason"`
}

// handleListOverrides devuelve las excepciones vigentes de un usuario.
func (s *server) handleListOverrides(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	overrides, err := s.opts.Perms.OverridesForUser(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	items := make([]map[string]any, 0, len(overrides))
	for _, override := range overrides {
		items = append(items, map[string]any{
			"permission": override.Permission,
			"effect":     string(override.Effect),
			"reason":     override.Reason,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"overrides": items})
}

// handleSetOverride concede o deniega un permiso a un usuario.
func (s *server) handleSetOverride(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in overrideRequest
	if !decodeJSON(w, r, &in) {
		return
	}
	rc := currentRequest(r)
	if err := s.opts.Perms.SetOverride(r.Context(), rc.user.ID, id, in.Permission, permissions.Effect(in.Effect), in.Reason); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user_id": id, "permission": in.Permission, "effect": in.Effect})
}

// handleDeleteOverride revoca una excepción individual.
func (s *server) handleDeleteOverride(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	permission := r.PathValue("permission")
	rc := currentRequest(r)
	if err := s.opts.Perms.RevokeOverride(r.Context(), rc.user.ID, id, permission); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// identityPayload arma la respuesta con el usuario, sus permisos efectivos y los
// módulos que puede ver. La navegación la decide el servidor: el cliente no
// adivina qué pestañas mostrar.
func (s *server) identityPayload(ctx context.Context, user auth.User) (map[string]any, error) {
	principal := permissions.Principal{UserID: user.ID, RoleID: user.RoleID, IsSuperadmin: user.IsSuperadmin}
	granted, err := s.effectivePermissions(ctx, principal)
	if err != nil {
		return nil, err
	}
	modules, err := s.opts.Perms.Navigation(ctx, principal)
	if err != nil {
		return nil, err
	}
	navigation := make([]map[string]any, 0, len(modules))
	for _, module := range modules {
		navigation = append(navigation, map[string]any{
			"key":   module.Key,
			"label": module.Label,
		})
	}
	return map[string]any{"user": userJSON(user), "permissions": granted, "navigation": navigation}, nil
}

// effectivePermissions devuelve las claves vigentes ordenadas.
func (s *server) effectivePermissions(ctx context.Context, p permissions.Principal) ([]string, error) {
	set, err := s.opts.Perms.Effective(ctx, p)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(set))
	for key, granted := range set {
		if granted {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys, nil
}

// startSession crea la sesión, entrega la cookie y audita el acceso.
func (s *server) startSession(w http.ResponseWriter, r *http.Request, user auth.User) error {
	token, session, err := s.opts.Sessions.Create(r.Context(), user.ID, r.RemoteAddr)
	if err != nil {
		return err
	}
	http.SetCookie(w, s.sessionCookie(token))
	s.auditEvent(r, user.ID, "session.login", "session", strconv.FormatInt(session.ID, 10), "")
	return nil
}

// userJSON serializa un usuario sin contraseña ni hash.
func userJSON(user auth.User) map[string]any {
	out := map[string]any{
		"id":            user.ID,
		"username":      user.Username,
		"full_name":     user.FullName,
		"role_id":       user.RoleID,
		"is_superadmin": user.IsSuperadmin,
		"disabled":      user.Disabled(),
		"has_pin":       user.HasPIN,
		"created_at":    user.CreatedAt,
	}
	if user.DocumentType != "" {
		out["document_type"] = user.DocumentType
	}
	if user.DocumentNumber != "" {
		out["document_number"] = user.DocumentNumber
	}
	return out
}

// pathID lee el identificador de la ruta y responde con un error si es inválido.
func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	raw := r.PathValue("id")
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "el identificador de usuario no es válido")
		return 0, false
	}
	return id, true
}
