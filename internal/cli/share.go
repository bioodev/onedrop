package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/bioodev/onedrop/internal/api"
	"github.com/bioodev/onedrop/internal/blob"
	"github.com/bioodev/onedrop/internal/config"
	"github.com/bioodev/onedrop/internal/store"
)

// ErrCancelado indica que el usuario canceló el enlace con Ctrl+C.
var ErrCancelado = errors.New("cancelado")

const (
	ttlShareMax = 24 * time.Hour
	ttlShareMin = time.Minute
)

// opcionesShare reúne lo que necesita compartir. El túnel es inyectable para
// probar el flujo sin red.
type opcionesShare struct {
	ruta         string
	nombre       string
	tamano       int64
	ttl          time.Duration
	maxDescargas int
	binario      string
	abrirTunel   func(ctx context.Context, binario string, puerto int) (string, <-chan struct{}, func(), error)
	stdout       io.Writer
	stderr       io.Writer
	tty          bool
	rutaQR       string // imagen pedida con --qr; vacía = automática
}

// Share publica un archivo local con un enlace temporal por túnel.
func Share(version string, args []string) error {
	fs := flag.NewFlagSet("share", flag.ExitOnError)
	expires := fs.Duration("expires", time.Hour, "vida del enlace (máximo 24h)")
	maxDownloads := fs.Int("max-downloads", 1, "descargas permitidas (1..100)")
	yes := fs.Bool("yes", false, "descargar cloudflared sin preguntar")
	imagenQR := fs.String("qr", "", "dónde guardar la imagen del QR (def: onedrop-qr.png en esta carpeta)")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "uso: onedrop share <archivo> [opciones]\n\nOpciones:")
		fs.PrintDefaults()
	}
	pos := parseArgs(fs, args)
	if len(pos) != 1 {
		return errors.New("uso: onedrop share <archivo> [--expires 1h] [--max-downloads 1] [--qr imagen.png] [--yes]")
	}
	if *expires < ttlShareMin || *expires > ttlShareMax {
		return fmt.Errorf("--expires debe estar entre %s y %s", ttlShareMin, ttlShareMax)
	}
	if *maxDownloads < 1 || *maxDownloads > 100 {
		return errors.New("--max-downloads debe estar entre 1 y 100")
	}

	path := pos[0]
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s no es un archivo regular", path)
	}
	if info.Size() == 0 {
		return errors.New("el archivo está vacío")
	}
	ruta, err := filepath.Abs(path)
	if err != nil {
		return err
	}

	// Cloudflared se resuelve antes de capturar Ctrl+C: así cancelar la
	// pregunta de descarga funciona sin esperar a que se pulse Enter.
	tty := isTTY(os.Stdin)
	binario, err := buscarCloudflared(context.Background(), *yes, os.Stdin, tty)
	if err != nil {
		return err
	}

	// SIGHUP: cerrar la ventana de la terminal también debe limpiar.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	return compartir(ctx, opcionesShare{
		ruta:         ruta,
		nombre:       info.Name(),
		tamano:       info.Size(),
		ttl:          *expires,
		maxDescargas: *maxDownloads,
		binario:      binario,
		abrirTunel:   abrirTunelListo,
		stdout:       os.Stdout,
		stderr:       os.Stderr,
		tty:          isTTY(os.Stderr),
		rutaQR:       *imagenQR,
	})
}

// compartir levanta un servidor de solo descarga, lo expone por el túnel y
// espera a que el enlace se agote, caduque o se cancele.
func compartir(ctx context.Context, o opcionesShare) error {
	dir, err := os.MkdirTemp("", "onedrop-share-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	// La imagen se borra al salir: cuando share termina, su enlace ya no sirve.
	var imagen string
	if o.tty || o.rutaQR != "" {
		if imagen, err = reservarImagen(o.rutaQR, dir); err != nil {
			return err
		}
		defer os.Remove(imagen)
	}

	st, err := store.Open(filepath.Join(dir, "share.db"))
	if err != nil {
		return err
	}
	defer st.Close()

	srv, err := api.New(config.Server{
		PartSize:   1 << 20,
		MaxSize:    o.tamano,
		DefaultTTL: o.ttl,
		MaxTTL:     o.ttl,
	}, st, blob.NewOriginal(o.ruta, o.tamano), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		return err
	}

	token, err := srv.Publicar(ctx, o.nombre, o.tamano, o.ttl, o.maxDescargas)
	if err != nil {
		return err
	}

	// Una entrada por descarga terminada; con esa capacidad nunca bloquea.
	descargas := make(chan bool, o.maxDescargas)
	srv.AlDescargar = func(_ int, completa bool) { descargas <- completa }

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	httpSrv := &http.Server{
		Handler:           srv.HandlerCompartir(),
		ReadHeaderTimeout: 15 * time.Second,
	}
	go httpSrv.Serve(ln)

	puerto := ln.Addr().(*net.TCPAddr).Port
	base, caido, cerrarTunel, err := o.abrirTunel(ctx, o.binario, puerto)
	if err != nil {
		httpSrv.Close()
		if ctx.Err() != nil {
			return cancelado(o.stderr)
		}
		return fmt.Errorf("no se pudo abrir el túnel: %w", err)
	}
	// Cancelar corta también las descargas en curso; así el túnel cierra enseguida.
	cancelar := func() error {
		httpSrv.Close()
		cerrarTunel()
		return cancelado(o.stderr)
	}

	enlace := base + "/s/" + token
	if imagen != "" {
		if err := escribirQR(imagen, enlace); err != nil {
			fmt.Fprintln(o.stderr, "aviso: no se pudo guardar la imagen del QR:", err)
			imagen = ""
		}
	}
	pantalla(o, enlace, imagen)

	caduca := time.NewTimer(o.ttl)
	defer caduca.Stop()

	// Se cuentan descargas terminadas, no iniciadas: puede haber varias a la vez.
	terminadas, cortadas := 0, 0
	anotar := func(completa bool) {
		terminadas++
		if !completa {
			cortadas++
		}
	}
	caducado := false
	for terminadas < o.maxDescargas && !caducado {
		select {
		case completa := <-descargas:
			anotar(completa)
		case <-caduca.C:
			// No entran descargas nuevas, pero las que están en curso terminan.
			if httpSrv.Shutdown(ctx) != nil {
				return cancelar()
			}
			for len(descargas) > 0 {
				anotar(<-descargas)
			}
			caducado = true
		case <-caido:
			httpSrv.Close()
			cerrarTunel()
			// Ctrl+C llega a la vez a cloudflared: se espera por si fue eso.
			select {
			case <-ctx.Done():
				return cancelado(o.stderr)
			case <-time.After(300 * time.Millisecond):
			}
			return errors.New("el túnel se cerró y el enlace dejó de funcionar: vuelve a compartirlo")
		case <-ctx.Done():
			return cancelar()
		}
	}

	if httpSrv.Shutdown(ctx) != nil {
		return cancelar()
	}
	cerrarTunel()
	switch {
	case cortadas > 0:
		return fmt.Errorf("se interrumpieron %d de %d descargas y el enlace ya no existe: vuelve a compartirlo", cortadas, terminadas)
	case terminadas < o.maxDescargas:
		return fmt.Errorf("el enlace caducó con %d de %d descargas hechas", terminadas, o.maxDescargas)
	}
	fmt.Fprintln(o.stderr, "\n  Entregado. El enlace ya no existe; tu archivo sigue aquí.")
	return nil
}

// cancelado deja el aviso y devuelve ErrCancelado para salir con 130.
func cancelado(w io.Writer) error {
	fmt.Fprintln(w, "Cancelado.")
	return ErrCancelado
}

// pantalla escribe el enlace en stdout y lo demás en stderr, en el orden en que
// se lee en una terminal. El QR solo aparece si hay terminal.
func pantalla(o opcionesShare, enlace, imagen string) {
	w := o.stderr
	if o.tty {
		fmt.Fprint(w, "\n  💧 onedrop\n\n")
	}
	plural := "descarga"
	if o.maxDescargas != 1 {
		plural = "descargas"
	}
	fmt.Fprintf(w, "  %s · %s · %d %s · caduca en %s\n\n",
		o.nombre, api.HumanSize(o.tamano), o.maxDescargas, plural, formatoDuracion(o.ttl))
	fmt.Fprintln(o.stdout, enlace)
	if o.tty {
		if q, err := qrTerminal(enlace); err == nil {
			fmt.Fprintf(w, "\n%s", q)
		}
	}
	if imagen != "" {
		fmt.Fprintln(w, "\n  Envía el enlace o esta imagen (se borra al terminar):")
		fmt.Fprintf(w, "  %s\n", imagen)
	}
	fmt.Fprintln(w, "\n  Deja esta ventana abierta: el archivo sale de tu equipo.")
	fmt.Fprintln(w, "  El tráfico pasa por Cloudflare. Ctrl+C cancela el enlace.")
}

// formatoDuracion escribe la caducidad en horas o minutos.
func formatoDuracion(d time.Duration) string {
	if d%time.Hour == 0 {
		return fmt.Sprintf("%d h", int(d/time.Hour))
	}
	return fmt.Sprintf("%d min", int(d/time.Minute))
}
