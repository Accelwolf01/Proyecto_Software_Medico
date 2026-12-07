// Command devtool reúne en un solo comando las verificaciones del proyecto:
// formato (gofmt), análisis estático (go vet) y pruebas (go test).
//
// Es el equivalente a un Makefile, pero escrito en Go para que funcione igual en
// Windows PowerShell y en cualquier otro sistema, sin depender de herramientas
// externas. Ver también cmd/devtool/README.md.
//
// Uso:
//
//	go run ./cmd/devtool        # verifica formato, análisis estático y pruebas
//	go run ./cmd/devtool -fix   # corrige el formato y luego verifica
//	go run ./cmd/devtool -v     # igual que el anterior, con salida detallada de pruebas
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func main() {
	fix := flag.Bool("fix", false, "aplica gofmt -w antes de verificar")
	verbose := flag.Bool("v", false, "agrega -v a la ejecución de las pruebas")
	flag.Parse()

	if err := run(*fix, *verbose); err != nil {
		fmt.Fprintf(os.Stderr, "\nFAIL: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("\nOK: formato, análisis estático y pruebas en orden")
}

func run(fix, verbose bool) error {
	goBin, err := findGo()
	if err != nil {
		return err
	}
	gofmtBin, err := findGofmt(goBin)
	if err != nil {
		return err
	}

	root, err := moduleRoot(goBin)
	if err != nil {
		return err
	}
	if err := os.Chdir(root); err != nil {
		return fmt.Errorf("no se pudo entrar al módulo %q: %w", root, err)
	}
	fmt.Printf("módulo: %s\n", root)

	if err := checkFormat(gofmtBin, fix); err != nil {
		return err
	}

	fmt.Println("\n==> go vet ./...")
	if err := execute(goBin, "vet", "./..."); err != nil {
		return fmt.Errorf("go vet falló: %w", err)
	}

	testArgs := []string{"test", "./..."}
	if verbose {
		testArgs = append(testArgs, "-v")
	}
	fmt.Println("\n==> go test ./...")
	if err := execute(goBin, testArgs...); err != nil {
		return fmt.Errorf("las pruebas fallaron: %w", err)
	}
	return nil
}

// checkFormat verifica el formato de todo el árbol. Con fix aplica los cambios
// en el lugar; sin fix, falla si algún archivo necesita formato.
func checkFormat(gofmtBin string, fix bool) error {
	if fix {
		fmt.Println("\n==> gofmt -w .")
		if err := execute(gofmtBin, "-w", "."); err != nil {
			return fmt.Errorf("gofmt -w falló: %w", err)
		}
		return nil
	}

	fmt.Println("\n==> gofmt -l .")
	var out bytes.Buffer
	cmd := exec.Command(gofmtBin, "-l", ".")
	cmd.Stdout = &out
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gofmt falló: %w", err)
	}
	files := strings.Fields(strings.TrimSpace(out.String()))
	if len(files) > 0 {
		return fmt.Errorf("estos archivos necesitan formato (use -fix): %s", strings.Join(files, ", "))
	}
	return nil
}

func execute(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

// moduleRoot devuelve la raíz del módulo actual, para que el comando funcione
// igual aunque se invoque desde un subdirectorio.
func moduleRoot(goBin string) (string, error) {
	out, err := exec.Command(goBin, "env", "GOMOD").Output()
	if err != nil {
		return "", fmt.Errorf("no se pudo consultar GOMOD: %w", err)
	}
	gomod := strings.TrimSpace(string(out))
	if gomod == "" || gomod == os.DevNull {
		return "", errors.New("no se encontró go.mod: ejecute el comando dentro del módulo")
	}
	return filepath.Dir(gomod), nil
}

// findGo localiza el ejecutable de Go: la variable GO, luego el PATH y por
// último la instalación informada por el propio binario.
func findGo() (string, error) {
	if v := os.Getenv("GO"); v != "" {
		return v, nil
	}
	if path, err := exec.LookPath("go"); err == nil {
		return path, nil
	}
	if root := runtime.GOROOT(); root != "" {
		candidate := filepath.Join(root, "bin", exeName("go"))
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", errors.New("no se encontró el ejecutable 'go' en GO, el PATH ni GOROOT")
}

// findGofmt localiza gofmt, que vive junto a go en la instalación estándar.
func findGofmt(goBin string) (string, error) {
	next := filepath.Join(filepath.Dir(goBin), exeName("gofmt"))
	if _, err := os.Stat(next); err == nil {
		return next, nil
	}
	if path, err := exec.LookPath("gofmt"); err == nil {
		return path, nil
	}
	if root := runtime.GOROOT(); root != "" {
		candidate := filepath.Join(root, "bin", exeName("gofmt"))
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", errors.New("no se encontró el ejecutable 'gofmt'")
}

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}
