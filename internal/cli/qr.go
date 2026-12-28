package cli

import (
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
