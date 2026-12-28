package cli

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// tunelFalso sustituye a cloudflared: el "túnel" es el propio servidor local.
func tunelFalso(ctx context.Context, _ string, puerto int) (string, <-chan struct{}, func(), error) {
	return fmt.Sprintf("http://127.0.0.1:%d", puerto), nil, func() {}, nil
}

// ejecucion es un compartir en curso dentro de una prueba.
type ejecucion struct {
	salida *bufio.Reader
	stderr *bytes.Buffer
	err    chan error
	cancel context.CancelFunc
}

// conOpciones permite ajustar lo que lanzar no cubre (terminal, imagen del QR).
type conOpciones func(*opcionesShare)

func lanzar(t *testing.T, ruta string, tam int64, ttl time.Duration, max int,
	abrir func(context.Context, string, int) (string, <-chan struct{}, func(), error), ajustes ...conOpciones) *ejecucion {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	pr, pw := io.Pipe()
	e := &ejecucion{salida: bufio.NewReader(pr), stderr: &bytes.Buffer{}, err: make(chan error, 1), cancel: cancel}
	go func() {
		o := opcionesShare{
			ruta:         ruta,
			nombre:       filepath.Base(ruta),
			tamano:       tam,
			ttl:          ttl,
			maxDescargas: max,
			binario:      "falso",
			abrirTunel:   abrir,
			stdout:       pw,
			stderr:       e.stderr,
		}
		for _, a := range ajustes {
			a(&o)
		}
		err := compartir(ctx, o)
		pw.Close()
		e.err <- err
	}()
	return e
}

// enlace lee la única línea de stdout y separa la base y el token.
func (e *ejecucion) enlace(t *testing.T) (base, token string) {
	t.Helper()
	linea, err := e.salida.ReadString('\n')
	if err != nil {
		t.Fatalf("leyendo enlace: %v", err)
	}
	url := strings.TrimSpace(linea)
	i := strings.LastIndex(url, "/s/")
	if i < 0 {
		t.Fatalf("enlace sin /s/: %q", url)
	}
	return url[:i], url[i+len("/s/"):]
}

func tmpVacio(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir) // compartir crea su temporal con os.MkdirTemp
	return dir
}

func TestCompartirEntregaCompleta(t *testing.T) {
	tmp := tmpVacio(t)
	ruta := filepath.Join(t.TempDir(), "informe.txt")
	os.WriteFile(ruta, []byte("hola mundo"), 0o600)

	e := lanzar(t, ruta, 10, time.Hour, 1, tunelFalso)
	base, token := e.enlace(t)

	resp, err := http.Post(base+"/d/"+token, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(got) != "hola mundo" {
		t.Fatalf("descarga: %s %q", resp.Status, got)
	}

	if err := <-e.err; err != nil {
		t.Fatalf("esperaba éxito: %v", err)
	}
	if !strings.Contains(e.stderr.String(), "Entregado") {
		t.Errorf("falta el mensaje de entrega: %q", e.stderr.String())
	}
	if rest, _ := io.ReadAll(e.salida); len(rest) != 0 {
		t.Errorf("stdout debe tener solo la URL, sobra: %q", rest)
	}
	if b, err := os.ReadFile(ruta); err != nil || string(b) != "hola mundo" {
		t.Errorf("el original cambió o desapareció: %v", err)
	}
	if entradas, _ := os.ReadDir(tmp); len(entradas) != 0 {
		t.Errorf("quedaron temporales: %d", len(entradas))
	}
}

func TestCompartirDosDescargas(t *testing.T) {
	tmpVacio(t)
	ruta := filepath.Join(t.TempDir(), "a.txt")
	os.WriteFile(ruta, []byte("dos"), 0o600)

	e := lanzar(t, ruta, 3, time.Hour, 2, tunelFalso)
	base, token := e.enlace(t)

	for i := 1; i <= 2; i++ {
		resp, err := http.Post(base+"/d/"+token, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("descarga %d: %s", i, resp.Status)
		}
	}
	if err := <-e.err; err != nil {
		t.Fatalf("esperaba éxito tras dos descargas: %v", err)
	}
}

func TestCompartirCaducidad(t *testing.T) {
	tmp := tmpVacio(t)
	ruta := filepath.Join(t.TempDir(), "a.txt")
	os.WriteFile(ruta, []byte("x"), 0o600)

	e := lanzar(t, ruta, 1, 300*time.Millisecond, 1, tunelFalso)
	e.enlace(t)

	err := <-e.err
	if err == nil || !strings.Contains(err.Error(), "caduc") {
		t.Fatalf("esperaba error de caducidad, obtuve %v", err)
	}
	if entradas, _ := os.ReadDir(tmp); len(entradas) != 0 {
		t.Errorf("quedaron temporales: %d", len(entradas))
	}
}

func TestCompartirCancelacion(t *testing.T) {
	tmp := tmpVacio(t)
	ruta := filepath.Join(t.TempDir(), "a.txt")
	os.WriteFile(ruta, []byte("x"), 0o600)

	e := lanzar(t, ruta, 1, time.Hour, 1, tunelFalso)
	e.enlace(t)
	e.cancel()

	if err := <-e.err; !errors.Is(err, ErrCancelado) {
		t.Fatalf("esperaba ErrCancelado, obtuve %v", err)
	}
	if !strings.Contains(e.stderr.String(), "Cancelado") {
		t.Errorf("falta el mensaje de cancelación")
	}
	if entradas, _ := os.ReadDir(tmp); len(entradas) != 0 {
		t.Errorf("quedaron temporales: %d", len(entradas))
	}
}

func TestCompartirTunelFalla(t *testing.T) {
	tmp := tmpVacio(t)
	ruta := filepath.Join(t.TempDir(), "a.txt")
	os.WriteFile(ruta, []byte("x"), 0o600)

	fallo := func(context.Context, string, int) (string, <-chan struct{}, func(), error) {
		return "", nil, nil, errors.New("boom")
	}
	e := lanzar(t, ruta, 1, time.Hour, 1, fallo)

	if err := <-e.err; err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("esperaba el error del túnel, obtuve %v", err)
	}
	if entradas, _ := os.ReadDir(tmp); len(entradas) != 0 {
		t.Errorf("quedaron temporales: %d", len(entradas))
	}
}

func TestFormatoDuracionShare(t *testing.T) {
	// Comprueba el formato del tiempo que se muestra al usuario.
	if got := formatoDuracion(time.Hour); got != "1 h" {
		t.Errorf("1h: %q", got)
	}
	if got := formatoDuracion(30 * time.Minute); got != "30 min" {
		t.Errorf("30m: %q", got)
	}
}

// archivoGrande crea un archivo que no cabe en los búferes de red, para poder
// dejar una descarga a medias.
func archivoGrande(t *testing.T) (string, int64) {
	t.Helper()
	const tam = 32 << 20
	ruta := filepath.Join(t.TempDir(), "grande.bin")
	if err := os.WriteFile(ruta, make([]byte, tam), 0o600); err != nil {
		t.Fatal(err)
	}
	return ruta, tam
}

func empezarDescarga(t *testing.T, base, token string) io.ReadCloser {
	t.Helper()
	resp, err := http.Post(base+"/d/"+token, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("descarga: %s", resp.Status)
	}
	return resp.Body
}

func TestCompartirEsperaDescargasSimultaneas(t *testing.T) {
	tmpVacio(t)
	ruta, tam := archivoGrande(t)
	e := lanzar(t, ruta, tam, time.Hour, 2, tunelFalso)
	base, token := e.enlace(t)

	lenta := empezarDescarga(t, base, token)
	defer lenta.Close()
	rapida := empezarDescarga(t, base, token)
	io.Copy(io.Discard, rapida)
	rapida.Close()

	time.Sleep(200 * time.Millisecond)
	if resp, err := http.Get(base + "/healthz"); err != nil {
		t.Fatalf("cerró con una descarga en curso: %v", err)
	} else {
		resp.Body.Close()
	}
	if n, err := io.Copy(io.Discard, lenta); err != nil || n != tam {
		t.Fatalf("la descarga lenta quedó cortada: %d bytes, %v", n, err)
	}
	if err := <-e.err; err != nil {
		t.Fatalf("esperaba éxito: %v", err)
	}
}

func TestCompartirCaducarNoCortaLaDescarga(t *testing.T) {
	tmpVacio(t)
	ruta, tam := archivoGrande(t)
	e := lanzar(t, ruta, tam, 2*time.Second, 1, tunelFalso) // la base guarda segundos enteros
	base, token := e.enlace(t)

	cuerpo := empezarDescarga(t, base, token)
	defer cuerpo.Close()
	time.Sleep(2300 * time.Millisecond)
	if n, err := io.Copy(io.Discard, cuerpo); err != nil || n != tam {
		t.Fatalf("caducar cortó la descarga: %d bytes, %v", n, err)
	}
	if err := <-e.err; err != nil {
		t.Fatalf("esperaba éxito: %v", err)
	}
}

func TestCompartirDescargaInterrumpida(t *testing.T) {
	tmpVacio(t)
	ruta, tam := archivoGrande(t)
	e := lanzar(t, ruta, tam, time.Hour, 1, tunelFalso)
	base, token := e.enlace(t)
	empezarDescarga(t, base, token).Close()

	if err := <-e.err; err == nil || !strings.Contains(err.Error(), "interrumpieron") {
		t.Fatalf("esperaba el aviso de interrupción, obtuve %v", err)
	}
}

func TestCompartirCancelarCortaEnseguida(t *testing.T) {
	tmpVacio(t)
	ruta, tam := archivoGrande(t)
	e := lanzar(t, ruta, tam, time.Hour, 1, tunelFalso)
	base, token := e.enlace(t)
	defer empezarDescarga(t, base, token).Close()

	e.cancel()
	select {
	case err := <-e.err:
		if !errors.Is(err, ErrCancelado) {
			t.Fatalf("esperaba ErrCancelado, obtuve %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelar no puede esperar a la descarga en curso")
	}
}

func TestCompartirTunelCaido(t *testing.T) {
	tmpVacio(t)
	ruta := filepath.Join(t.TempDir(), "a.txt")
	os.WriteFile(ruta, []byte("x"), 0o600)
	caido := make(chan struct{})
	e := lanzar(t, ruta, 1, time.Hour, 1, func(_ context.Context, _ string, puerto int) (string, <-chan struct{}, func(), error) {
		return fmt.Sprintf("http://127.0.0.1:%d", puerto), caido, func() {}, nil
	})
	e.enlace(t)
	close(caido)
	if err := <-e.err; err == nil || !strings.Contains(err.Error(), "túnel") {
		t.Fatalf("esperaba el aviso del túnel, obtuve %v", err)
	}
}

func TestCompartirGuardaYBorraLaImagen(t *testing.T) {
	tmpVacio(t)
	t.Chdir(t.TempDir())
	os.WriteFile("onedrop-qr.png", []byte("ajeno"), 0o600)
	ruta := filepath.Join(t.TempDir(), "a.txt")
	os.WriteFile(ruta, []byte("x"), 0o600)

	e := lanzar(t, ruta, 1, time.Hour, 1, tunelFalso, func(o *opcionesShare) { o.tty = true })
	base, token := e.enlace(t)

	f, err := os.Open("onedrop-qr-2.png")
	if err != nil {
		t.Fatalf("falta la imagen: %v", err)
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil || img.Bounds().Dx() < 500 {
		t.Fatalf("imagen inválida o pequeña: %v", err)
	}

	empezarDescarga(t, base, token).Close()
	if err := <-e.err; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(e.stderr.String(), "onedrop-qr-2.png") {
		t.Error("la pantalla debe decir dónde está la imagen")
	}
	if _, err := os.Stat("onedrop-qr-2.png"); !os.IsNotExist(err) {
		t.Error("la imagen debe borrarse al terminar")
	}
	if b, _ := os.ReadFile("onedrop-qr.png"); string(b) != "ajeno" {
		t.Error("no se puede pisar un archivo existente")
	}
}

func TestCompartirSinTerminalNoDejaImagen(t *testing.T) {
	tmpVacio(t)
	t.Chdir(t.TempDir())
	ruta := filepath.Join(t.TempDir(), "a.txt")
	os.WriteFile(ruta, []byte("x"), 0o600)
	e := lanzar(t, ruta, 1, time.Hour, 1, tunelFalso)
	e.enlace(t)
	if entradas, _ := os.ReadDir("."); len(entradas) != 0 {
		t.Error("sin terminal ni --qr no se crea ninguna imagen")
	}
}

func TestReservarImagen(t *testing.T) {
	dir := t.TempDir()
	pedida := filepath.Join(dir, "mi.png")
	if ruta, err := reservarImagen(pedida, ""); err != nil || ruta != pedida {
		t.Fatalf("ruta pedida: %q %v", ruta, err)
	}
	if _, err := reservarImagen(pedida, ""); err == nil || !strings.Contains(err.Error(), "ya existe") {
		t.Errorf("--qr no puede pisar un archivo: %v", err)
	}
	if os.Getuid() == 0 {
		t.Skip("root escribe en carpetas de solo lectura")
	}
	soloLectura := t.TempDir()
	os.Chmod(soloLectura, 0o500)
	t.Chdir(soloLectura)
	if ruta, err := reservarImagen("", dir); err != nil || filepath.Dir(ruta) != dir {
		t.Errorf("debe usar la carpeta de respaldo: %q %v", ruta, err)
	}
}
