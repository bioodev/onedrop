package blob

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
)

// Original sirve un archivo que el usuario ya tiene en disco, sin copiarlo.
// Es de solo lectura: nunca escribe ni borra el archivo original.
type Original struct {
	ruta   string
	tamano int64
}

// NewOriginal envuelve un archivo existente. tamano es el que tenía al crear
// el envío; si cambia, Open falla en vez de servir datos incoherentes.
func NewOriginal(ruta string, tamano int64) *Original {
	return &Original{ruta: ruta, tamano: tamano}
}

// PutPart no está permitido: el original no se escribe.
func (o *Original) PutPart(ctx context.Context, key string, n int, offset, size int64, r io.Reader) error {
	return errors.New("el archivo original es de solo lectura")
}

// Complete no está permitido: el original no se escribe.
func (o *Original) Complete(ctx context.Context, key string, size int64) error {
	return errors.New("el archivo original es de solo lectura")
}

// Open abre el archivo comprobando que sigue siendo regular y de su tamaño.
func (o *Original) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	info, err := os.Stat(o.ruta)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s ya no es un archivo regular", o.ruta)
	}
	if info.Size() != o.tamano {
		return nil, fmt.Errorf("%s cambió de tamaño: %d en vez de %d bytes", o.ruta, info.Size(), o.tamano)
	}
	return os.Open(o.ruta)
}

// Delete no hace nada: el archivo original jamás se borra.
func (o *Original) Delete(ctx context.Context, key string) error {
	return nil
}
