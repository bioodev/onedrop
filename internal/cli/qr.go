package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"rsc.io/qr"
)

// qrTerminal dibuja el QR con medios bloques, con margen de 2 módulos y
// colores explícitos (negro sobre blanco) para leerse en terminales claras
// y oscuras.
func qrTerminal(texto string) (string, error) {
	code, err := qr.Encode(texto, qr.M)
	if err != nil {
		return "", err
	}

	const margen = 2
	n := code.Size + 2*margen
	negro := func(x, y int) bool {
		x, y = x-margen, y-margen
		return x >= 0 && y >= 0 && x < code.Size && y < code.Size && code.Black(x, y)
	}

	var b strings.Builder
	for y := 0; y < n; y += 2 {
		b.WriteString("\x1b[47;30m")
		for x := 0; x < n; x++ {
			arriba, abajo := negro(x, y), negro(x, y+1)
			switch {
			case arriba && abajo:
				b.WriteString("█")
			case arriba:
				b.WriteString("▀")
			case abajo:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		b.WriteString("\x1b[0m\n")
	}
	return b.String(), nil
}

// reservarImagen crea vacío el archivo de la imagen y devuelve su ruta. Nunca
// pisa uno existente. Con pedida usa esa ruta; si no, onedrop-qr.png en la
// carpeta actual, o en respaldo si ahí no se puede escribir.
func reservarImagen(pedida, respaldo string) (string, error) {
	if pedida != "" {
		ruta, err := crearNuevo(pedida)
		if errors.Is(err, fs.ErrExist) {
			return "", fmt.Errorf("--qr: %s ya existe", pedida)
		}
		return ruta, err
	}
	for _, carpeta := range []string{".", respaldo} {
		for n := 1; n <= 20; n++ {
			nombre := "onedrop-qr.png"
			if n > 1 {
				nombre = fmt.Sprintf("onedrop-qr-%d.png", n)
			}
			ruta, err := crearNuevo(filepath.Join(carpeta, nombre))
			if err == nil {
				return ruta, nil
			}
			if !errors.Is(err, fs.ErrExist) {
				break
			}
		}
	}
	return "", errors.New("no se pudo crear la imagen del QR: usa --qr para elegir dónde guardarla")
}

// crearNuevo crea un archivo que no existía y devuelve su ruta absoluta.
func crearNuevo(ruta string) (string, error) {
	abs, err := filepath.Abs(ruta)
	if err != nil {
		return "", err
	}
	f, err := os.OpenFile(abs, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	return abs, f.Close()
}

// escribirQR guarda el QR como PNG, con tamaño para verse bien en un chat.
func escribirQR(ruta, texto string) error {
	code, err := qr.Encode(texto, qr.M)
	if err != nil {
		return err
	}
	code.Scale = 16
	return os.WriteFile(ruta, code.PNG(), 0o600)
}
