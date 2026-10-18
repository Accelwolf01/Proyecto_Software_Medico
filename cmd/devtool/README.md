# devtool — verificaciones del proyecto en un solo comando

Reúne el formato, el análisis estático y las pruebas, para no encadenar comandos
a mano ni depender de un Makefile que no existe en Windows.

## Uso

Desde la raíz del repositorio (o desde cualquier subdirectorio del módulo):

```powershell
go run ./cmd/devtool        # verifica formato, análisis estático y pruebas
go run ./cmd/devtool -fix   # corrige el formato con gofmt -w y luego verifica
go run ./cmd/devtool -v     # igual que el primero, con salida detallada de pruebas
```

El comando devuelve código de salida 0 solo si las tres comprobaciones pasan.
Con `-fix` nunca falla por formato: primero lo corrige.

## Qué ejecuta

1. `gofmt -l .` (o `gofmt -w .` con `-fix`), sobre todo el árbol del módulo.
2. `go vet ./...`.
3. `go test ./...` (`-v` opcional).

## Por qué en Go y no en un script

Un comando escrito en Go funciona igual en Windows PowerShell y en Linux sin
depender de `make`, `bash` ni de rutas de herramientas. Es la forma de mantener
el objetivo de "un solo comando" sin atar el proyecto a una shell concreta.
