// Package versioncheck averigua si existe una versión más nueva del sistema.
//
// La aplicación es local-first: no hay un servidor propio que avise de las
// actualizaciones. La fuente es la página de versiones publicadas del proyecto
// (por defecto, el último release de GitHub) y la consulta es una petición GET
// sin datos del consultorio. Si no hay internet o la fuente no responde, el
// chequeo falla en silencio: la falta de aviso nunca puede frenar el trabajo.
package versioncheck

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultURL es la fuente por defecto: el último release publicado del
// repositorio del proyecto. Se puede cambiar o desactivar con el arranque.
const DefaultURL = "https://api.github.com/repos/Accelwolf01/Proyecto_Software_Medico/releases/latest"

// DefaultTTL es cada cuánto se vuelve a consultar la fuente. Un consultorio no
// necesita enterarse de una versión nueva en el minuto: doce horas alcanzan y
// evitan golpear la fuente en cada arranque.
const DefaultTTL = 12 * time.Hour

// cacheKey es la clave de system_config donde queda el último resultado. Se
// guarda para que el aviso sobreviva a un reinicio y para no consultar la
// fuente cada vez que alguien abre la aplicación.
const cacheKey = "update_check"

// Status es el estado del chequeo que consume la interfaz.
type Status struct {
	// Current es la versión de este binario.
	Current string `json:"current"`
	// Latest es la última versión publicada, cuando se pudo averiguar.
	Latest string `json:"latest,omitempty"`
	// Available indica que Latest es más nueva que Current.
	Available bool `json:"available"`
	// URL es la página de descarga de esa versión.
	URL string `json:"url,omitempty"`
	// Notes es el texto de la publicación, recortado.
	Notes string `json:"notes,omitempty"`
	// PublishedAt es cuándo se publicó esa versión.
	PublishedAt time.Time `json:"published_at,omitempty"`
	// CheckedAt es la última consulta exitosa a la fuente.
	CheckedAt time.Time `json:"checked_at,omitempty"`
	// Disabled indica que la instalación no consulta la fuente.
	Disabled bool `json:"disabled,omitempty"`
}

// Checker consulta la fuente de versiones y guarda el resultado en la base.
type Checker struct {
	db      *sql.DB
	current string
	url     string
	ttl     time.Duration
	client  *http.Client
	now     func() time.Time

	mu sync.Mutex
}

// NewChecker arma el chequeo para un binario. Una URL vacía lo desactiva: es la
// opción de un consultorio que no quiere que el servidor salga a internet.
func NewChecker(db *sql.DB, current, url string) *Checker {
	return &Checker{
		db:      db,
		current: current,
		url:     strings.TrimSpace(url),
		ttl:     DefaultTTL,
		client:  &http.Client{Timeout: 5 * time.Second},
		now:     time.Now,
	}
}

// SetHTTPClient reemplaza el cliente HTTP. Lo usan las pruebas para apuntar a
// un servidor local y para acortar el tiempo de espera.
func (c *Checker) SetHTTPClient(client *http.Client) { c.client = client }

// SetNow reemplaza el reloj. Lo usan las pruebas para forzar el vencimiento del
// caché sin esperar doce horas.
func (c *Checker) SetNow(now func() time.Time) { c.now = now }

// SetTTL cambia la vigencia del último resultado.
func (c *Checker) SetTTL(ttl time.Duration) { c.ttl = ttl }

// Status devuelve el estado del chequeo. Si el resultado guardado venció,
// intenta actualizarlo; si la consulta falla, devuelve el último resultado
// conocido para no romper la pantalla.
func (c *Checker) Status(ctx context.Context) Status {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.url == "" {
		return Status{Current: c.current, Disabled: true}
	}

	cached, err := c.load(ctx)
	if err == nil && c.fresh(cached) {
		return cached
	}

	refreshed, err := c.refreshLocked(ctx)
	if err != nil {
		// Sin respuesta, se muestra lo último que se supo (si algo se supo).
		if cached.Current != "" {
			return cached
		}
		return Status{Current: c.current}
	}
	return refreshed
}

// Refresh fuerza una consulta a la fuente, sin mirar el caché. Devuelve el
// error para que quien llama pueda distinguir "no hay versión nueva" de "no se
// pudo averiguar".
func (c *Checker) Refresh(ctx context.Context) (Status, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.url == "" {
		return Status{Current: c.current, Disabled: true}, nil
	}
	return c.refreshLocked(ctx)
}

// Run mantiene el chequeo al día mientras el servidor esté vivo. Se lanza en
// una goroutine y termina cuando ctx se cancela.
func (c *Checker) Run(ctx context.Context) {
	if c.url == "" {
		return
	}
	_, _ = c.Refresh(ctx)

	ticker := time.NewTicker(c.ttl)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = c.Refresh(ctx)
		}
	}
}

// release es lo que devuelve la fuente de versiones.
type release struct {
	TagName     string    `json:"tag_name"`
	HTMLURL     string    `json:"html_url"`
	Body        string    `json:"body"`
	PublishedAt time.Time `json:"published_at"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
}

// refreshLocked consulta la fuente y guarda el resultado. El llamador ya tiene
// el mutex.
func (c *Checker) refreshLocked(ctx context.Context) (Status, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return Status{}, fmt.Errorf("armar la consulta de versión: %w", err)
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "consultorios/"+c.current)

	response, err := c.client.Do(request)
	if err != nil {
		return Status{}, fmt.Errorf("consultar la versión publicada: %w", err)
	}
	defer func() { _ = response.Body.Close() }()

	checkedAt := c.now().UTC()

	// Un 404 significa que el proyecto todavía no publicó ninguna versión: no
	// es un error, simplemente no hay nada que avisar.
	if response.StatusCode == http.StatusNotFound {
		status := Status{Current: c.current, CheckedAt: checkedAt}
		c.save(ctx, status)
		return status, nil
	}
	if response.StatusCode != http.StatusOK {
		return Status{}, fmt.Errorf("la fuente de versiones respondió %s", response.Status)
	}

	var latest release
	if err := json.NewDecoder(response.Body).Decode(&latest); err != nil {
		return Status{}, fmt.Errorf("leer la versión publicada: %w", err)
	}
	if latest.Draft || latest.Prerelease || latest.TagName == "" {
		status := Status{Current: c.current, CheckedAt: checkedAt}
		c.save(ctx, status)
		return status, nil
	}

	status := Status{
		Current:     c.current,
		Latest:      strings.TrimPrefix(latest.TagName, "v"),
		URL:         latest.HTMLURL,
		Notes:       truncate(latest.Body, 400),
		PublishedAt: latest.PublishedAt,
		CheckedAt:   checkedAt,
	}
	status.Available = isNewer(c.current, status.Latest)
	c.save(ctx, status)
	return status, nil
}

// fresh indica si el resultado guardado todavía sirve.
func (c *Checker) fresh(status Status) bool {
	if status.Current == "" {
		return false
	}
	// Un chequeo fallido se guarda con la hora de la consulta y sin versión: no
	// hay que repetirlo en cada apertura de la aplicación.
	return c.now().Sub(status.CheckedAt) < c.ttl
}

// load lee el último resultado de system_config.
func (c *Checker) load(ctx context.Context) (Status, error) {
	var raw string
	err := c.db.QueryRowContext(ctx,
		"SELECT value FROM system_config WHERE key = ?", cacheKey).Scan(&raw)
	if err != nil {
		return Status{}, err
	}
	var status Status
	if err := json.Unmarshal([]byte(raw), &status); err != nil {
		return Status{}, err
	}
	return status, nil
}

// save guarda el resultado. Un fallo al guardar no invalida el resultado: el
// aviso ya se mostró y la próxima consulta lo volverá a intentar.
func (c *Checker) save(ctx context.Context, status Status) {
	raw, err := json.Marshal(status)
	if err != nil {
		return
	}
	_, _ = c.db.ExecContext(ctx,
		"INSERT OR REPLACE INTO system_config (key, value) VALUES (?, ?)", cacheKey, string(raw))
}

// isNewer responde si latest es más nueva que current. Si alguna de las dos no
// es una versión numérica (por ejemplo, "dev"), no hay forma de saberlo y la
// respuesta es que no.
func isNewer(current, latest string) bool {
	a, okA := parseVersion(current)
	b, okB := parseVersion(latest)
	if !okA || !okB {
		return false
	}
	return compare(a, b) < 0
}

// version es una versión numérica con su sufijo de prepublicación.
type version struct {
	core [3]int
	pre  string
}

// parseVersion acepta "1.2.3", "v1.2.3" y las formas con menos componentes.
// Rechaza cualquier cosa que no empiece con números: "dev" es un binario de
// desarrollo y no se compara contra una versión publicada.
func parseVersion(text string) (version, bool) {
	text = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "v"))
	if text == "" {
		return version{}, false
	}

	if index := strings.IndexByte(text, '+'); index >= 0 {
		text = text[:index]
	}
	pre := ""
	if index := strings.IndexByte(text, '-'); index >= 0 {
		pre = text[index+1:]
		text = text[:index]
	}

	parts := strings.Split(text, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return version{}, false
	}

	var parsed version
	parsed.pre = pre
	for i, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return version{}, false
		}
		parsed.core[i] = number
	}
	return parsed, true
}

// compare devuelve -1 si a es menor que b, 0 si son iguales y 1 si es mayor.
func compare(a, b version) int {
	for i := range a.core {
		if a.core[i] != b.core[i] {
			if a.core[i] < b.core[i] {
				return -1
			}
			return 1
		}
	}
	// La prepublicación de una misma versión va antes que la versión final:
	// 1.0.0-rc.1 es anterior a 1.0.0.
	switch {
	case a.pre == b.pre:
		return 0
	case a.pre == "":
		return 1
	case b.pre == "":
		return -1
	case a.pre < b.pre:
		return -1
	default:
		return 1
	}
}

// truncate recorta el texto de la publicación para no mandar un documento
// entero a la interfaz.
func truncate(text string, limit int) string {
	text = strings.TrimSpace(text)
	if len(text) <= limit {
		return text
	}
	return strings.TrimSpace(text[:limit]) + "…"
}
