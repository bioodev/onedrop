package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func sumaHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// prepararDescarga sirve data desde un servidor de prueba y aísla PATH y la
// caché. Devuelve el contador de peticiones recibidas.
func prepararDescarga(t *testing.T, data []byte, sum string, tgz bool) *atomic.Int32 {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write(data)
	}))
	t.Cleanup(ts.Close)

	urlAnterior, tablaAnterior := urlCloudflared, tablaCloudflared
	t.Cleanup(func() { urlCloudflared, tablaCloudflared = urlAnterior, tablaAnterior })
	urlCloudflared = ts.URL + "/"
	tablaCloudflared = map[string]descarga{
		runtime.GOOS + "/" + runtime.GOARCH: {archivo: "binario", sha256: sum, tgz: tgz},
	}
	return &hits
}

func TestBuscarCloudflaredDescargaCorrecta(t *testing.T) {
	data := []byte("#!/bin/sh\necho falso\n")
	hits := prepararDescarga(t, data, sumaHex(data), false)

	ruta, err := buscarCloudflared(t.Context(), false, strings.NewReader("s\n"), true)
	if err != nil {
		t.Fatalf("descargando: %v", err)
	}
	got, err := os.ReadFile(ruta)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("contenido descargado distinto: %v", err)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(ruta); info.Mode()&0o100 == 0 {
			t.Errorf("el binario debería ser ejecutable: %v", info.Mode())
		}
	}

	// La segunda vez sale de la caché, sin red.
	otra, err := buscarCloudflared(t.Context(), true, nil, false)
	if err != nil || otra != ruta {
		t.Fatalf("segunda búsqueda: %q %v", otra, err)
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("peticiones de red: %d, esperaba 1", n)
	}
}

func TestBuscarCloudflaredSumaIncorrecta(t *testing.T) {
	data := []byte("contenido alterado")
	prepararDescarga(t, data, strings.Repeat("0", 64), false)

	_, err := buscarCloudflared(t.Context(), true, nil, false)
	if err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("esperaba error de suma, obtuve %v", err)
	}
	// La caché de la prueba es la que preparó prepararDescarga.
	dir := filepath.Join(os.Getenv("XDG_CACHE_HOME"), "onedrop")
	if entradas, _ := os.ReadDir(dir); len(entradas) != 0 {
		t.Errorf("quedaron archivos en caché tras la suma incorrecta: %d", len(entradas))
	}
}

func TestBuscarCloudflaredRespuestaNo(t *testing.T) {
	data := []byte("x")
	hits := prepararDescarga(t, data, sumaHex(data), false)

	if _, err := buscarCloudflared(t.Context(), false, strings.NewReader("n\n"), true); err == nil {
		t.Fatal("esperaba error al rechazar la descarga")
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("no debía descargar: %d peticiones", n)
	}
}

func TestBuscarCloudflaredSinTerminal(t *testing.T) {
	data := []byte("x")
	hits := prepararDescarga(t, data, sumaHex(data), false)

	_, err := buscarCloudflared(t.Context(), false, nil, false)
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("esperaba error que mencione --yes, obtuve %v", err)
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("no debía descargar: %d peticiones", n)
	}
}

func TestBuscarCloudflaredTgz(t *testing.T) {
	data := []byte("binario dentro del tgz")
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range []struct{ nombre, cuerpo string }{{"LEEME", "no es el binario"}, {"cloudflared", string(data)}} {
		tw.WriteHeader(&tar.Header{Name: e.nombre, Mode: 0o755, Size: int64(len(e.cuerpo)), Typeflag: tar.TypeReg})
		tw.Write([]byte(e.cuerpo))
	}
	tw.Close()
	gz.Close()

	prepararDescarga(t, buf.Bytes(), sumaHex(buf.Bytes()), true)
	ruta, err := buscarCloudflared(t.Context(), true, nil, false)
	if err != nil {
		t.Fatalf("descargando tgz: %v", err)
	}
	got, _ := os.ReadFile(ruta)
	if !bytes.Equal(got, data) {
		t.Fatalf("se extrajo otra entrada: %q", got)
	}
}

func TestBuscarCloudflaredPlataformaSinBinario(t *testing.T) {
	prepararDescarga(t, nil, "", false)
	tablaCloudflared = map[string]descarga{}

	_, err := buscarCloudflared(t.Context(), true, nil, false)
	if err == nil || !strings.Contains(err.Error(), "a mano") {
		t.Fatalf("esperaba error de instalación manual, obtuve %v", err)
	}
}

func TestBuscarCloudflaredUsaElDelPath(t *testing.T) {
	dir := t.TempDir()
	ruta := filepath.Join(dir, "cloudflared")
	if err := os.WriteFile(ruta, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	got, err := buscarCloudflared(context.Background(), false, nil, false)
	if err != nil || got != ruta {
		t.Fatalf("debía usar el del PATH: %q %v", got, err)
	}
}
