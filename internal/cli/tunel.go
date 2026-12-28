package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

var reURLTunel = regexp.MustCompile(`https://[a-z0-9-]+\.trycloudflare\.com`)

const (
	tiempoRegistro = 45 * time.Second
	tiempoCierre   = 35 * time.Second
	maxErrores     = 5
)

// analizarLinea extrae la URL pública del túnel y detecta la conexión lista.
func analizarLinea(linea string) (url string, registrado bool) {
	return reURLTunel.FindString(linea), strings.Contains(linea, "Registered tunnel connection")
}

// esLineaError indica si cloudflared registró la línea con nivel ERR.
func esLineaError(linea string) bool {
	for _, campo := range strings.Fields(linea) {
		if campo == "ERR" {
			return true
		}
	}
	return false
}

// abrirTunel arranca cloudflared hacia 127.0.0.1:puerto y espera a que el
// túnel esté registrado. Devuelve su URL, un canal que se cierra si
// cloudflared termina y la función que lo cierra.
func abrirTunel(ctx context.Context, binario string, puerto int) (string, <-chan struct{}, func(), error) {
	// Un config vacío evita que un config.yml del usuario rompa el túnel rápido.
	cfgFile, err := os.CreateTemp("", "onedrop-tunel-*.yml")
	if err != nil {
		return "", nil, nil, err
	}
	cfgFile.Close()
	borrarCfg := func() { os.Remove(cfgFile.Name()) }

	cmd := exec.Command(binario, "tunnel", "--config", cfgFile.Name(), "--no-autoupdate",
		"--url", fmt.Sprintf("http://127.0.0.1:%d", puerto))
	stderr, err := cmd.StderrPipe()
	if err != nil {
		borrarCfg()
		return "", nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		borrarCfg()
		return "", nil, nil, err
	}

	lineas := make(chan string)
	termino := make(chan struct{}) // stderr cerrado: el proceso terminó
	fin := make(chan struct{})     // abrirTunel ya devolvió: solo drenar
	go func() {
		defer close(termino)
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			select {
			case lineas <- sc.Text():
			case <-fin:
			}
		}
		// Si el escáner se detuvo por una línea enorme, seguimos drenando.
		io.Copy(io.Discard, stderr)
	}()

	salido := make(chan struct{}) // cmd.Wait devuelto
	go func() {
		<-termino
		cmd.Wait()
		close(salido)
	}()

	// parar mata el proceso y espera a que salga.
	parar := func() {
		cmd.Process.Kill()
		<-salido
		borrarCfg()
	}

	var url string
	registrado := false
	var errs []string
	limite := time.NewTimer(tiempoRegistro)
	defer limite.Stop()

	for {
		select {
		case linea := <-lineas:
			if esLineaError(linea) {
				errs = append(errs, linea)
				if len(errs) > maxErrores {
					errs = errs[1:]
				}
			}
			u, reg := analizarLinea(linea)
			if u != "" {
				url = u
			}
			registrado = registrado || reg
			if url != "" && registrado {
				close(fin)
				cerrado := make(chan struct{})
				var cerrarOnce sync.Once
				cerrar := func() {
					cerrarOnce.Do(func() {
						close(cerrado)
						apagar(cmd, salido)
						borrarCfg()
					})
				}
				// Si el contexto se cancela, el túnel también se cierra.
				go func() {
					select {
					case <-ctx.Done():
						cerrar()
					case <-cerrado:
					}
				}()
				return url, salido, cerrar, nil
			}
		case <-termino:
			close(fin)
			<-salido
			borrarCfg()
			return "", nil, nil, errorTunel("cloudflared terminó antes de abrir el túnel", errs)
		case <-limite.C:
			close(fin)
			parar()
			return "", nil, nil, errorTunel(fmt.Sprintf("el túnel no abrió en %s", tiempoRegistro), errs)
		case <-ctx.Done():
			close(fin)
			parar()
			return "", nil, nil, ctx.Err()
		}
	}
}

// apagar pide a cloudflared que termine, dejando acabar las peticiones en
// curso, y lo mata si no sale a tiempo.
func apagar(cmd *exec.Cmd, salido <-chan struct{}) {
	espera := tiempoCierre
	if runtime.GOOS == "windows" {
		// Windows no admite os.Interrupt sobre un proceso hijo.
		espera = 5 * time.Second
	} else {
		cmd.Process.Signal(os.Interrupt)
	}

	t := time.NewTimer(espera)
	defer t.Stop()
	select {
	case <-salido:
		return
	case <-t.C:
	}
	cmd.Process.Kill()
	<-salido
}

// errorTunel añade al mensaje las últimas líneas de error de cloudflared.
func errorTunel(msg string, errs []string) error {
	if len(errs) == 0 {
		return errors.New(msg)
	}
	return fmt.Errorf("%s:\n  %s", msg, strings.Join(errs, "\n  "))
}
