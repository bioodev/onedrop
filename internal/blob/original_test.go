package blob

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestOriginalLeeContenido(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "informe.txt")
	if err := os.WriteFile(ruta, []byte("hola mundo"), 0o600); err != nil {
		t.Fatal(err)
	}

	bl := NewOriginal(ruta, 10)
	rc, err := bl.Open(context.Background(), "ignorada")
	if err != nil {
		t.Fatalf("abriendo: %v", err)
	}
	defer rc.Close()
	got, _ := io.ReadAll(rc)
	if string(got) != "hola mundo" {
		t.Fatalf("contenido %q", got)
	}
}

func TestOriginalFallaSiCambiaTamano(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "informe.txt")
	if err := os.WriteFile(ruta, []byte("hola"), 0o600); err != nil {
		t.Fatal(err)
	}

	// El tamaño registrado al crear el envío ya no coincide.
	if _, err := NewOriginal(ruta, 10).Open(context.Background(), ""); err == nil {
		t.Fatal("esperaba error por tamaño distinto")
	}
}

func TestOriginalNoBorraNiEscribe(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "informe.txt")
	if err := os.WriteFile(ruta, []byte("hola"), 0o600); err != nil {
		t.Fatal(err)
	}
	bl := NewOriginal(ruta, 4)
	ctx := context.Background()

	if err := bl.Delete(ctx, ""); err != nil {
		t.Fatalf("Delete debería devolver nil: %v", err)
	}
	if _, err := os.Stat(ruta); err != nil {
		t.Fatalf("el original debe seguir existiendo: %v", err)
	}
	if err := bl.PutPart(ctx, "", 1, 0, 4, nil); err == nil {
		t.Error("PutPart debería fallar")
	}
	if err := bl.Complete(ctx, "", 4); err == nil {
		t.Error("Complete debería fallar")
	}
}
