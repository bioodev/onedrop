package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bioodev/onedrop/internal/blob"
	"github.com/bioodev/onedrop/internal/config"
	"github.com/bioodev/onedrop/internal/store"
)

func newTestServer(t *testing.T) (*httptest.Server, *store.Store, string) {
	t.Helper()

	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("abriendo store: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	bl, err := blob.NewLocal(filepath.Join(dir, "blobs"))
	if err != nil {
		t.Fatalf("creando blob local: %v", err)
	}

	cfg := config.Server{
		BaseURL:    "http://ejemplo",
		Token:      "tok",
		PartSize:   1024,
		MaxSize:    1 << 20,
		DefaultTTL: time.Hour,
		MaxTTL:     24 * time.Hour,
	}
	srv, err := New(cfg, st, bl, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("creando servidor: %v", err)
	}
	return httptest.NewServer(srv.Handler()), st, dir
}

func TestFlujoCompleto(t *testing.T) {
	ts, st, dir := newTestServer(t)
	defer ts.Close()

	content := bytes.Repeat([]byte("onedrop-"), 375) // 3000 bytes

	// crear
	resp := do(t, http.MethodPost, ts.URL+"/api/shipments",
		`{"filename":"prueba.bin","size":3000}`, true)
	var created createResponse
	decode(t, resp, &created)

	if want := 3; created.Parts != want {
		t.Fatalf("trozos esperados %d, obtenidos %d", want, created.Parts)
	}

	// subir trozos
	for n := 1; n <= created.Parts; n++ {
		offset := (n - 1) * int(created.PartSize)
		end := offset + int(created.PartSize)
		if end > len(content) {
			end = len(content)
		}
		url := ts.URL + "/api/shipments/" + created.ID + "/parts/" + strconv.Itoa(n)
		resp := doBody(t, http.MethodPut, url, content[offset:end], true)
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("trozo %d: %s", n, resp.Status)
		}
		resp.Body.Close()
	}

	// completar
	resp = do(t, http.MethodPost, ts.URL+"/api/shipments/"+created.ID+"/complete", `{}`, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("complete: %s", resp.Status)
	}
	resp.Body.Close()

	// página (no debe consumir)
	resp = do(t, http.MethodGet, ts.URL+"/s/"+created.Token, "", false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("página: %s", resp.Status)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "prueba.bin") {
		t.Fatalf("la página no muestra el nombre")
	}

	// descargar
	resp = do(t, http.MethodPost, ts.URL+"/d/"+created.Token, "", false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("descarga: %s", resp.Status)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Equal(got, content) {
		t.Fatalf("contenido distinto: %d vs %d bytes", len(got), len(content))
	}

	// el blob desaparece del disco
	if _, err := os.Stat(filepath.Join(dir, "blobs", "objects", created.ID)); !os.IsNotExist(err) {
		t.Fatalf("el archivo debería haberse borrado: %v", err)
	}

	// segundo intento: 410
	resp = do(t, http.MethodPost, ts.URL+"/d/"+created.Token, "", false)
	if resp.StatusCode != http.StatusGone {
		t.Fatalf("segunda descarga: esperaba 410, obtuve %s", resp.Status)
	}
	resp.Body.Close()

	// sin token: 401
	resp = do(t, http.MethodPost, ts.URL+"/api/shipments", `{"filename":"x","size":1}`, false)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("sin token: esperaba 401, obtuve %s", resp.Status)
	}
	resp.Body.Close()

	// el envío quedó como lápida
	sh, err := st.Get(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("leyendo envío: %v", err)
	}
	if sh.State != store.StateDeleted {
		t.Fatalf("estado esperado %q, obtenido %q", store.StateDeleted, sh.State)
	}
}

func TestTrozosIncompletos(t *testing.T) {
	ts, _, _ := newTestServer(t)
	defer ts.Close()

	resp := do(t, http.MethodPost, ts.URL+"/api/shipments",
		`{"filename":"a.bin","size":2048}`, true)
	var created createResponse
	decode(t, resp, &created)

	resp = do(t, http.MethodPost, ts.URL+"/api/shipments/"+created.ID+"/complete", `{}`, true)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("esperaba 409 por trozos faltantes, obtuve %s", resp.Status)
	}
	resp.Body.Close()
}

func TestTamanoExcesivo(t *testing.T) {
	ts, _, _ := newTestServer(t)
	defer ts.Close()

	resp := do(t, http.MethodPost, ts.URL+"/api/shipments",
		`{"filename":"a.bin","size":99999999}`, true)
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("esperaba 413, obtuve %s", resp.Status)
	}
	resp.Body.Close()
}

// ---- utilidades de test ----

func do(t *testing.T, method, url, body string, auth bool) *http.Response {
	t.Helper()
	return doBody(t, method, url, []byte(body), auth)
}

func doBody(t *testing.T, method, url string, body []byte, auth bool) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("creando petición: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth {
		req.Header.Set("Authorization", "Bearer tok")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("haciendo petición: %v", err)
	}
	return resp
}

func decode(t *testing.T, resp *http.Response, v any) {
	t.Helper()
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("respuesta %s: %s", resp.Status, b)
	}
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatalf("decodificando respuesta: %v", err)
	}
}
