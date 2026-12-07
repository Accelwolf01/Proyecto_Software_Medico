# AGENTS.md — Instrucciones para agentes en este repositorio

## Resumen del proyecto
Aplicación local-first para gestión de consultorios médicos/odontológicos en Colombia.
- **Stack**: Go 1.26.5, SQLite (modernc.org/sqlite, pure Go), HTML/CSS/JS vanilla embebido (`//go:embed`)
- **Arquitectura**: Clean/Hexagonal, permisos por roles + excepciones, auditoría append-only con hash chain
- **Binario único**: `consultorios.exe` sirve como servidor y cliente (modo `-mode client`)

## Comandos clave

| Acción | Comando |
|--------|---------|
| Build | `go build ./...` |
| Tests + lint + fmt | `go run ./cmd/devtool` (o `go run ./cmd/devtool -v` para verbose, `-fix` para formatear) |
| Solo tests | `go test ./...` |
| Solo tests verbose | `go test -v ./...` |
| Servidor (dev) | `go run ./cmd/app -addr=:8080 -data .tmp/dev` |
| Cliente (WebView fallback) | `./consultorios.exe client -data .tmp/client` |
| Rescate admin (presencia física) | `consultorios.exe rescate-admin -data "C:\ruta\a\los\datos"` |

## Estructura clave

```
cmd/
  app/main.go          # Entry point (server + client + rescue)
  devtool/main.go      # gofmt + go vet + go test unificados
internal/
  backup/              # T8.1 snapshot + restore (ZIP + SHA-256)
  clinical/            # Historia clínica inmutable, correcciones, alergias, antecedentes
  patients/            # Padrón + odontograma (FDI)
  server/              # HTTP server, routing, authGuard
  tls/                 # CA auto-firmada + cert servidor (T7.5)
  discovery/           # mDNS (T7.3)
  client/              # WebView + fallback navegador (T7.6)
  client/              # WebView client mode (T7.6)
  tls/                 # TLS auto-firmado
  catalog/             # Especialidades, campos configurables
  patients/            # Padrón + odontograma (FDI)
  clinical/            # Historia clínica inmutable
  server/              # HTTP server, routing, authGuard
web/
  app.js               # SPA vanilla (IndexedDB queue + Service Worker offline)
  sw.js                # Service Worker (app shell cache)
cmd/app/main.go        # Entry point: server / client / rescue
```

## Variables de entorno / Config

| Variable | Uso |
|----------|-----|
| `DB_PATH` | Ruta al archivo `.db` (ej: `.tmp/dev/clinic.db`) |
| `COOKIE_FILE` | Archivo de cookies para cliente |
| `SESSION_SECRET` | Secreto para cookies de sesión |
| `ADDR` | Puerto del servidor (ej: `:8080`) |

## Pruebas

```bash
go run ./cmd/devtool          # fmt + vet + test
go run ./cmd/devtool -v       # verbose
go run ./cmd/devtool -fix     # auto-fix formato
go test ./...                 # solo tests
go test ./internal/backup -v  # tests de backup/restore
```

## Convenciones críticas

1. **Inmutabilidad clínica**: `UPDATE`/`DELETE` en tablas clínicas → `RAISE(ABORT)`. Correcciones = nuevo registro tipo `correction` con `corrects_record_id`.
2. **Permisos**: Módulo declara capabilities → roles componen → excepciones por usuario. Denegación explícita gana. `authGuard` en *todas* las rutas API.
3. **Auditoría**: Lecturas también se auditan. `audit_log` append-only + hash chain (prev_hash + entry_hash).
4. **TLS**: CA auto-firmada (10 años) + cert servidor (2 años) con SAN dinámico (IPs LAN + hostname + localhost). Fallback a HTTP si falla.
5. **Offline**: IndexedDB queue (mutaciones) + Service Worker (app shell cache-first, API network-first). Backoff exponencial 1s→30s, max 10 retries.
6. **WebView**: `webview_go` requiere CGO+MinGW; fallback a navegador por defecto (`rundll32/url.dll`, `open`, `xdg-open`).

## Rutas API clave

| Recurso | Endpoint | Permiso |
|---------|----------|---------|
| Setup | `GET/POST /api/setup` | sin auth (solo 1ª vez) |
| Login | `POST /api/login` | — |
| Pacientes | `GET/POST /api/patients` | `patients.read` / `patients.create` |
| Historia clínica | `GET/POST /api/patients/{id}/clinical/records` | `clinical.read` / `clinical.write` |
| Backup | `POST /api/backup` | `backup.run` |
| Restaurar | `POST /api/restore` | `backup.run` |

## Tests importantes

| Paquete | Qué prueba |
|---------|------------|
| `internal/backup` | Create + Verify, ExcludeAttachments, CorruptionDetection, **Restore** (todos PASS) |
| `internal/clinical` | Inmutabilidad, correcciones, hashes |
| `internal/patients` | Padrón, odontograma FDI, alergias, antecedentes |
| `internal/server` | AuthGuard, permisos, navegación |

## Gotchas Windows

- **CGO**: WebView nativo requiere `CGO_ENABLED=1` + MinGW-w64 + WebView2 Runtime. Sin CGO → fallback a navegador.
- **Bloqueo de archivos**: En tests, usa directorios separados (`t.TempDir()` separado para BD origen) para evitar "file in use".
- **Rutas**: Usa `filepath.Join` + `filepath.ToSlash` para paths en ZIP/manifest.
- **SQLite WAL**: Copiar `.db` + `-wal` no sirve para respaldar: el ZIP solo lleva el `.db` y queda vacío. Usa `VACUUM INTO` (ver `internal/backup/snapshotDB`) y borra la copia con sus `-wal`/`-shm`.

## Referencias clave

- **Hoja de ruta**: `odd/tasks/sistema-consultorios-v1.md` (fases 0-10, tareas T0.x-T10.x)
- **ADRs**: `docs/adr/0001-*.md` (decisiones: sin cifrado BD viva, llave consultorio, etc.)
- **Base legal**: Ley 1581/2012 (datos personales), Res. 1995/99 art. 18 (inmutabilidad), Res. 839/17 (retención 15 años)
- **Próximo hito**: Fase 8 (T8.2 backup programado + UI aviso "no cifrado", T8.3 restore flow, T8.4 promoción cliente→servidor)