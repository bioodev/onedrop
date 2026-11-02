// Paquete blob define el almacenamiento de los archivos y su implementación local.
package blob

import (
	"context"
	"io"
)

// Blob es el almacenamiento subyacente. La subida siempre va por trozos para
// poder atravesar proxies con límite de tamaño de petición.
type Blob interface {
	// PutPart escribe el trozo n (empezando en 1) en el offset indicado.
	// Debe escribir exactamente size bytes o devolver error.
	PutPart(ctx context.Context, key string, n int, offset, size int64, r io.Reader) error
	// Complete cierra la escritura y deja el objeto con el tamaño final.
	Complete(ctx context.Context, key string, size int64) error
	// Open abre el objeto para lectura.
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	// Delete borra el objeto. No falla si no existe.
	Delete(ctx context.Context, key string) error
}
