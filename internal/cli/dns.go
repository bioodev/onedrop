package cli

import (
	"context"
	"net"
	"strings"
	"time"
)

const (
	tiempoDNS    = 20 * time.Second
	intervaloDNS = 500 * time.Millisecond
)

// esperarDNS espera a que el nombre recién creado del túnel exista. Pregunta a
// los servidores autoritativos y no al DNS del sistema: este guardaría el «no
// existe» y el enlace fallaría durante un minuto. Es de mejor esfuerzo: si no se
// puede consultar, sigue al agotarse el tiempo.
func esperarDNS(ctx context.Context, host string) {
	ctx, cancel := context.WithTimeout(ctx, tiempoDNS)
	defer cancel()

	_, zona, _ := strings.Cut(host, ".")
	servidores, err := net.DefaultResolver.LookupNS(ctx, zona)
	if err != nil || len(servidores) == 0 {
		return
	}
	r := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, red, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, red, net.JoinHostPort(servidores[0].Host, "53"))
		},
	}
	sondear(ctx, intervaloDNS, func(ctx context.Context) bool {
		ips, err := r.LookupHost(ctx, host+".")
		return err == nil && len(ips) > 0
	})
}

// sondear repite lista hasta que devuelva true o termine el contexto.
func sondear(ctx context.Context, cada time.Duration, lista func(context.Context) bool) bool {
	t := time.NewTicker(cada)
	defer t.Stop()
	for {
		if lista(ctx) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
		}
	}
}

// abrirTunelListo abre el túnel y no lo entrega hasta que su nombre resuelve.
func abrirTunelListo(ctx context.Context, binario string, puerto int) (string, <-chan struct{}, func(), error) {
	url, caido, cerrar, err := abrirTunel(ctx, binario, puerto)
	if err == nil {
		esperarDNS(ctx, strings.TrimPrefix(url, "https://"))
	}
	return url, caido, cerrar, err
}
