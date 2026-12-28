package cli

import (
	"context"
	"testing"
	"time"
)

func TestSondearEsperaHastaQueEsteListo(t *testing.T) {
	n := 0
	ok := sondear(t.Context(), time.Millisecond, func(context.Context) bool { n++; return n == 3 })
	if !ok || n != 3 {
		t.Errorf("ok=%v tras %d intentos, quiero true tras 3", ok, n)
	}
}

func TestSondearTerminaConElContexto(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if sondear(ctx, time.Millisecond, func(context.Context) bool { return false }) {
		t.Error("sin respuesta debe devolver false")
	}
}
