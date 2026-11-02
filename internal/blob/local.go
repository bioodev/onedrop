package blob

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Local guarda los objetos como archivos dentro de un directorio.
type Local struct {
	root string
}

// NewLocal crea el almacenamiento local, creando el directorio si no existe.
func NewLocal(root string) (*Local, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	return &Local{root: root}, nil
}

func (l *Local) path(key string) (string, error) {
	if !filepath.IsLocal(key) {
		return "", fmt.Errorf("clave de almacenamiento insegura: %q", key)
	}
	return filepath.Join(l.root, key), nil
}

// PutPart escribe el trozo en su offset. Se abre y cierra por trozo para no
// retener descriptores entre peticiones; el coste es despreciable.
func (l *Local) PutPart(ctx context.Context, key string, n int, offset, size int64, r io.Reader) error {
	if size < 0 || offset < 0 {
		return errors.New("posición o tamaño inválidos")
	}
	p, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}

	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	written, err := io.Copy(f, r)
	if err != nil {
		return err
	}
	if written != size {
		return fmt.Errorf("trozo %d incompleto: %d de %d bytes", n, written, size)
	}
	return f.Sync()
}

// Complete ajusta el tamaño final (relevante si el último trozo se repitió).
func (l *Local) Complete(ctx context.Context, key string, size int64) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	return os.Truncate(p, size)
}

// Open abre el objeto para lectura.
func (l *Local) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	p, err := l.path(key)
	if err != nil {
		return nil, err
	}
	return os.Open(p)
}

// Delete borra el objeto; no falla si ya no está.
func (l *Local) Delete(ctx context.Context, key string) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
