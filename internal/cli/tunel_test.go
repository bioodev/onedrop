package cli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAnalizarLinea(t *testing.T) {
	url, reg := analizarLinea("2026 INF |  https://abc-123.trycloudflare.com  |")
	if url != "https://abc-123.trycloudflare.com" || reg {
		t.Fatalf("url=%q registrado=%v", url, reg)
	}

	_, reg = analizarLinea("2026 INF Registered tunnel connection connIndex=0")
	if !reg {
		t.Fatal("no detectó la conexión registrada")
	}

	if url, _ := analizarLinea("2026 INF https://ejemplo.com"); url != "" {
		t.Fatalf("no debe tomar dominios ajenos: %q", url)
	}
}

func TestEsLineaError(t *testing.T) {
	if !esLineaError("2026-12-28T00:00:00Z ERR fallo al conectar") {
		t.Error("una línea ERR debe contarse como error")
	}
	if esLineaError("2026-12-28T00:00:00Z INF todo bien") {
		t.Error("una línea INF no es error")
	}
}

// scriptFalso crea un cloudflared de mentira: un script sh con el cuerpo dado.
func scriptFalso(t *testing.T, cuerpo string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("el ejecutable falso es un script sh")
	}
	ruta := filepath.Join(t.TempDir(), "cloudflared")
	if err := os.WriteFile(ruta, []byte("#!/bin/sh\n"+cuerpo+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return ruta
}

func TestAbrirTunelExito(t *testing.T) {
	bin := scriptFalso(t, `echo "INF args $*" >&2
echo "INF |  https://abc-123.trycloudflare.com  |" >&2
echo "INF Registered tunnel connection connIndex=0" >&2
exec sleep 60`)

	url, _, cerrar, err := abrirTunel(t.Context(), bin, 8080)
	if err != nil {
		t.Fatalf("abriendo túnel: %v", err)
	}
	if url != "https://abc-123.trycloudflare.com" {
		t.Errorf("url %q", url)
	}

	inicio := time.Now()
	cerrar()
	cerrar() // puede llamarse dos veces
	if d := time.Since(inicio); d > 10*time.Second {
		t.Errorf("cerrar tardó %s con un proceso que muere con SIGINT", d)
	}
}

func TestAbrirTunelArgumentos(t *testing.T) {
	// El script guarda sus argumentos junto a sí mismo ($0.args).
	bin := scriptFalso(t, `echo "$*" > "$0.args"
echo "INF |  https://abc-123.trycloudflare.com  |" >&2
echo "INF Registered tunnel connection connIndex=0" >&2
exec sleep 60`)

	_, _, cerrar, err := abrirTunel(t.Context(), bin, 8080)
	if err != nil {
		t.Fatalf("abriendo túnel: %v", err)
	}

	crudo, err := os.ReadFile(bin + ".args")
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Fields(string(crudo))
	for _, esperado := range []string{"tunnel", "--no-autoupdate", "--url", "http://127.0.0.1:8080"} {
		if !slices.Contains(args, esperado) {
			t.Errorf("falta el argumento %q en %v", esperado, args)
		}
	}

	// El config temporal debe existir mientras corre y desaparecer al cerrar.
	i := slices.Index(args, "--config")
	if i < 0 || i+1 >= len(args) {
		t.Fatalf("falta --config en %v", args)
	}
	cfg := args[i+1]
	if _, err := os.Stat(cfg); err != nil {
		t.Fatalf("el config temporal no existe mientras corre el túnel: %v", err)
	}
	cerrar()
	if _, err := os.Stat(cfg); !os.IsNotExist(err) {
		t.Errorf("el config temporal debía borrarse al cerrar: %v", err)
	}
}

func TestAbrirTunelMuerePronto(t *testing.T) {
	bin := scriptFalso(t, `echo "2026 ERR Unable to reach the origin service" >&2
exit 1`)

	_, _, _, err := abrirTunel(t.Context(), bin, 8080)
	if err == nil || !strings.Contains(err.Error(), "Unable to reach the origin service") {
		t.Fatalf("esperaba error con la línea ERR, obtuve: %v", err)
	}
}

func TestAbrirTunelCancelacion(t *testing.T) {
	bin := scriptFalso(t, `echo "INF |  https://abc-123.trycloudflare.com  |" >&2
exec sleep 60`)

	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(300*time.Millisecond, cancel)

	inicio := time.Now()
	if _, _, _, err := abrirTunel(ctx, bin, 8080); err == nil {
		t.Fatal("esperaba error por cancelación")
	}
	if d := time.Since(inicio); d > 10*time.Second {
		t.Errorf("la cancelación tardó %s", d)
	}
}
