package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bioodev/onedrop/internal/blob"
	"github.com/bioodev/onedrop/internal/config"
	"github.com/bioodev/onedrop/internal/store"
)

// servidorCompartir monta un servidor que sirve el archivo ruta sin copiarlo.
func servidorCompartir(t *testing.T, ruta string, tamano int64) (*Server, *httptest.Server) {
	t.Helper()

	st, err := store.Open(filepath.Join(t.TempDir(), "compartir.db"))
	if err != nil {
		t.Fatalf("abriendo store: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	cfg := config.Server{
		BaseURL:    "http://ejemplo",
		Token:      "tok",
		PartSize:   1024,
		MaxSize:    1 << 20,
		DefaultTTL: time.Hour,
		MaxTTL:     24 * time.Hour,
	}
	srv, err := New(cfg, st, blob.NewOriginal(ruta, tamano), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("creando servidor: %v", err)
	}
	ts := httptest.NewServer(srv.HandlerCompartir())
	t.Cleanup(ts.Close)
	return srv, ts
}

func archivoTemporal(t *testing.T, contenido string) string {
	t.Helper()
	ruta := filepath.Join(t.TempDir(), "informe.txt")
	if err := os.WriteFile(ruta, []byte(contenido), 0o600); err != nil {
		t.Fatal(err)
	}
	return ruta
}

func TestPublicarValida(t *testing.T) {
	ruta := archivoTemporal(t, "hola")
	srv, _ := servidorCompartir(t, ruta, 4)
	ctx := t.Context()

	casos := map[string]struct {
		nombre string
		tam    int64
		ttl    time.Duration
		max    int
	}{
		"nombre vacío": {"", 4, time.Hour, 1},
		"tamaño cero":  {"a.txt", 0, time.Hour, 1},
		"ttl cero":     {"a.txt", 4, 0, 1},
		"max cero":     {"a.txt", 4, time.Hour, 0},
		"max superior": {"a.txt", 4, time.Hour, 101},
	}
	for nombre, c := range casos {
		if _, err := srv.Publicar(ctx, c.nombre, c.tam, c.ttl, c.max); err == nil {
			t.Errorf("%s: esperaba error", nombre)
		}
	}
}

func TestCompartirPaginaYDescarga(t *testing.T) {
	ruta := archivoTemporal(t, "hola")
	srv, ts := servidorCompartir(t, ruta, 4)

	var restantes []int
	var completas []bool
	srv.AlDescargar = func(r int, c bool) {
		restantes = append(restantes, r)
		completas = append(completas, c)
	}

	token, err := srv.Publicar(t.Context(), "informe.txt", 4, time.Hour, 1)
	if err != nil {
		t.Fatalf("publicando: %v", err)
	}

	resp := do(t, http.MethodGet, ts.URL+"/s/"+token, "", false)
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(page), "informe.txt") {
		t.Fatalf("página: %s", resp.Status)
	}

	resp = do(t, http.MethodPost, ts.URL+"/d/"+token, "", false)
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(got) != "hola" {
		t.Fatalf("descarga: %s %q", resp.Status, got)
	}

	// El original sigue en disco.
	if _, err := os.Stat(ruta); err != nil {
		t.Fatalf("el original debe seguir existiendo: %v", err)
	}

	resp = do(t, http.MethodPost, ts.URL+"/d/"+token, "", false)
	resp.Body.Close()
	if resp.StatusCode != http.StatusGone {
		t.Fatalf("segunda descarga: esperaba 410, obtuve %s", resp.Status)
	}

	if len(restantes) != 1 || restantes[0] != 0 || !completas[0] {
		t.Fatalf("AlDescargar: restantes=%v completas=%v, esperaba [0] [true]", restantes, completas)
	}
}

func TestAlDescargarSinCompletarSiFallaLaApertura(t *testing.T) {
	ruta := archivoTemporal(t, "hola")
	srv, ts := servidorCompartir(t, ruta, 4)

	var completas []bool
	srv.AlDescargar = func(_ int, c bool) { completas = append(completas, c) }

	token, err := srv.Publicar(t.Context(), "informe.txt", 4, time.Hour, 1)
	if err != nil {
		t.Fatalf("publicando: %v", err)
	}

	// El archivo cambia de tamaño después de publicarlo.
	if err := os.WriteFile(ruta, []byte("cambiado a otro tamaño"), 0o600); err != nil {
		t.Fatal(err)
	}

	resp := do(t, http.MethodPost, ts.URL+"/d/"+token, "", false)
	resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("esperaba 500, obtuve %s", resp.Status)
	}
	if len(completas) != 1 || completas[0] {
		t.Fatalf("AlDescargar: completas=%v, esperaba [false]", completas)
	}
}

func TestHandlerCompartirSoloRutasPermitidas(t *testing.T) {
	ruta := archivoTemporal(t, "hola")
	_, ts := servidorCompartir(t, ruta, 4)

	casos := []struct{ metodo, ruta string }{
		{http.MethodGet, "/"},
		{http.MethodGet, "/qr?d=x"},
		{http.MethodPost, "/api/shipments"},
	}
	for _, c := range casos {
		resp := do(t, c.metodo, ts.URL+c.ruta, `{"filename":"a","size":1}`, true)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s %s: esperaba 404, obtuve %s", c.metodo, c.ruta, resp.Status)
		}
	}

	resp := do(t, http.MethodGet, ts.URL+"/healthz", "", false)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("healthz: %s", resp.Status)
	}
}
