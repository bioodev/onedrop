package api

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestVariasDescargas comprueba que un envío con max_downloads > 1 sirve esas
// veces y solo entonces se borra.
func TestVariasDescargas(t *testing.T) {
	ts, _, dir := newTestServer(t)
	defer ts.Close()

	var created createResponse
	decode(t, do(t, http.MethodPost, ts.URL+"/api/shipments",
		`{"filename":"a.txt","size":4,"max_downloads":3}`, true), &created)
	do(t, http.MethodPut, ts.URL+"/api/shipments/"+created.ID+"/parts/1", "hola", true).Body.Close()
	do(t, http.MethodPost, ts.URL+"/api/shipments/"+created.ID+"/complete", `{}`, true).Body.Close()
	blob := filepath.Join(dir, "blobs", "objects", created.ID)

	for i := 1; i <= 3; i++ {
		resp := do(t, http.MethodGet, ts.URL+"/s/"+created.Token, "", false)
		page, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if quedan := []string{"quedan 3 descargas", "quedan 2 descargas", "queda 1 descarga"}[i-1]; !strings.Contains(string(page), quedan) {
			t.Errorf("antes de la descarga %d la página no dice %q", i, quedan)
		}

		resp = do(t, http.MethodPost, ts.URL+"/d/"+created.Token, "", false)
		got, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || string(got) != "hola" {
			t.Fatalf("descarga %d: %s %q", i, resp.Status, got)
		}
		if _, err := os.Stat(blob); i < 3 && err != nil {
			t.Fatalf("tras la descarga %d el archivo ya no está: %v", i, err)
		}
	}

	if _, err := os.Stat(blob); !os.IsNotExist(err) {
		t.Errorf("tras la última descarga el archivo debería haberse borrado: %v", err)
	}
	resp := do(t, http.MethodPost, ts.URL+"/d/"+created.Token, "", false)
	resp.Body.Close()
	if resp.StatusCode != http.StatusGone {
		t.Errorf("cuarta descarga: esperaba 410, obtuve %s", resp.Status)
	}
}
