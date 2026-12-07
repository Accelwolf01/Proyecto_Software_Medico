package versioncheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/store"
)

func newChecker(t *testing.T, current, url string) (*Checker, context.Context) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("no se pudo abrir la base de pruebas: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx,
		"CREATE TABLE system_config (key TEXT PRIMARY KEY, value TEXT NOT NULL)"); err != nil {
		t.Fatalf("no se pudo crear system_config: %v", err)
	}
	checker := NewChecker(db, current, url)
	checker.SetHTTPClient(&http.Client{Timeout: 2 * time.Second})
	return checker, ctx
}

func TestParseVersion(t *testing.T) {
	cases := []struct {
		text string
		ok   bool
	}{
		{"1.2.3", true},
		{"v1.2.3", true},
		{"1.2", true},
		{"1", true},
		{"1.2.3-rc.1", true},
		{"1.2.3+build.5", true},
		{"dev", false},
		{"", false},
		{"1.2.3.4", false},
		{"v1.x.3", false},
	}
	for _, tc := range cases {
		if _, ok := parseVersion(tc.text); ok != tc.ok {
			t.Errorf("parseVersion(%q) ok = %v, se esperaba %v", tc.text, ok, tc.ok)
		}
	}
}

func TestIsNewer(t *testing.T) {
	cases := []struct {
		current, latest string
		want            bool
	}{
		{"1.0.0", "1.0.1", true},
		{"1.0.0", "1.1.0", true},
		{"1.0.0", "2.0.0", true},
		{"1.0.1", "1.0.1", false},
		{"1.1.0", "1.0.9", false},
		{"v1.0.0", "v1.0.1", true},
		{"1.0.0-rc.1", "1.0.0", true},
		{"1.0.0", "1.0.0-rc.1", false},
		{"dev", "1.0.1", false},
		{"1.0.0", "dev", false},
	}
	for _, tc := range cases {
		if got := isNewer(tc.current, tc.latest); got != tc.want {
			t.Errorf("isNewer(%q, %q) = %v, se esperaba %v", tc.current, tc.latest, got, tc.want)
		}
	}
}

func TestRefreshReportsAvailableRelease(t *testing.T) {
	var pedidos int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&pedidos, 1)
		if got := r.Header.Get("Accept"); got != "application/vnd.github+json" {
			t.Errorf("Accept = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"tag_name": "v1.2.0",
			"html_url": "https://example.test/releases/1.2.0",
			"body": "Corrige el cierre de caja.",
			"published_at": "2026-11-01T12:00:00Z"
		}`))
	}))
	defer server.Close()

	checker, ctx := newChecker(t, "1.1.0", server.URL)
	status, err := checker.Refresh(ctx)
	if err != nil {
		t.Fatalf("Refresh() devolvió error: %v", err)
	}
	if !status.Available {
		t.Error("no detectó la versión nueva")
	}
	if status.Latest != "1.2.0" {
		t.Errorf("Latest = %q, se esperaba 1.2.0", status.Latest)
	}
	if status.URL == "" || status.Notes == "" {
		t.Errorf("faltan enlace o notas: %+v", status)
	}
	if status.CheckedAt.IsZero() {
		t.Error("no registró cuándo se consultó")
	}
}

func TestRefreshReportsNothingWithoutReleases(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	checker, ctx := newChecker(t, "1.0.0", server.URL)
	status, err := checker.Refresh(ctx)
	if err != nil {
		t.Fatalf("un 404 no debería ser error: %v", err)
	}
	if status.Available || status.Latest != "" {
		t.Errorf("con 404 no hay versión que avisar: %+v", status)
	}
	if status.CheckedAt.IsZero() {
		t.Error("no registró cuándo se consultó")
	}
}

func TestStatusUsesCacheUntilItExpires(t *testing.T) {
	var pedidos int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&pedidos, 1)
		_, _ = w.Write([]byte(`{"tag_name":"v1.0.1","html_url":"https://example.test"}`))
	}))
	defer server.Close()

	checker, ctx := newChecker(t, "1.0.0", server.URL)
	now := time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)
	checker.SetNow(func() time.Time { return now })

	for i := 0; i < 3; i++ {
		status := checker.Status(ctx)
		if !status.Available {
			t.Fatalf("llamada %d no vio la versión nueva", i+1)
		}
	}
	if got := atomic.LoadInt32(&pedidos); got != 1 {
		t.Errorf("consultas a la fuente = %d, se esperaba 1 (caché vigente)", got)
	}

	// Doce horas después el caché vence y se vuelve a preguntar.
	now = now.Add(DefaultTTL + time.Minute)
	checker.Status(ctx)
	if got := atomic.LoadInt32(&pedidos); got != 2 {
		t.Errorf("consultas a la fuente = %d, se esperaba 2 (caché vencido)", got)
	}
}

func TestStatusWithoutURLIsDisabled(t *testing.T) {
	checker, ctx := newChecker(t, "1.0.0", "")
	status := checker.Status(ctx)
	if !status.Disabled {
		t.Error("sin URL el chequeo debería estar desactivado")
	}
	if status.Available {
		t.Error("un chequeo desactivado no puede anunciar una versión")
	}
}
