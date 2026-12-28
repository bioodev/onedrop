package cli

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

var reANSI = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func TestQRTerminal(t *testing.T) {
	salida, err := qrTerminal("https://ejemplo.com/s/abc")
	if err != nil {
		t.Fatalf("generando QR: %v", err)
	}

	lineas := strings.Split(strings.TrimRight(salida, "\n"), "\n")
	if len(lineas) < 10 {
		t.Fatalf("QR demasiado pequeño: %d líneas", len(lineas))
	}
	ancho := -1
	for i, l := range lineas {
		sin := reANSI.ReplaceAllString(l, "")
		n := utf8.RuneCountInString(sin)
		if ancho < 0 {
			ancho = n
		}
		if n != ancho {
			t.Fatalf("línea %d de ancho %d, esperaba %d", i, n, ancho)
		}
		if strings.ContainsAny(sin, "abcdefghijklmnopqrstuvwxyz") {
			t.Fatalf("línea %d con texto en vez de bloques", i)
		}
	}
	if !strings.Contains(salida, "\x1b[47;30m") {
		t.Error("falta el color negro sobre blanco")
	}
}
