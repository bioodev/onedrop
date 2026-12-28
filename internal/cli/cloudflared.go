package cli

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// descarga describe el binario de cloudflared de una plataforma.
type descarga struct {
	archivo string // nombre del archivo en la release de GitHub
	sha256  string // suma esperada del archivo descargado
	tgz     bool   // el archivo es un .tgz que contiene "cloudflared"
}

// versionCloudflared está fijada: la suma de cada archivo depende de ella.
const versionCloudflared = "2026.12.2"

// urlCloudflared y tablaCloudflared son variables para poder probar la
// descarga contra un servidor local.
var (
	urlCloudflared   = "https://github.com/cloudflare/cloudflared/releases/download/" + versionCloudflared + "/"
	tablaCloudflared = map[string]descarga{
		"linux/amd64": {archivo: "cloudflared-linux-amd64",
			sha256: "758796d8fdea3c095a6899865e50a7a80b99d12d63a6e0e881ac14dcb1da51c2"},
		"linux/arm64": {archivo: "cloudflared-linux-arm64",
			sha256: "4dcab96c353485a9b7f3919c2762f2875560553469460c821a696b6f16e2d947"},
		"darwin/amd64": {archivo: "cloudflared-darwin-amd64.tgz", tgz: true,
			sha256: "f64432dc7b116f78f70853900cc2bb2fd8bc2d9b38acd704b23dcdce2cacfa97"},
		"darwin/arm64": {archivo: "cloudflared-darwin-arm64.tgz", tgz: true,
			sha256: "9a01239dc2fbdb1af4b7ea7230db612069ae2e6a2ca4466ee70e18b04b7156e3"},
		"windows/amd64": {archivo: "cloudflared-windows-amd64.exe",
			sha256: "6957105acaf646bd45a85f651057bde93738a7124dc41d6324f8abfe530a7264"},
	}
)

// buscarCloudflared devuelve la ruta de cloudflared: el del PATH, el de la
// caché o uno descargado tras pedir permiso (o con aceptar).
func buscarCloudflared(ctx context.Context, aceptar bool, entrada io.Reader, tty bool) (string, error) {
	if ruta, err := exec.LookPath("cloudflared"); err == nil {
		return ruta, nil
	}

	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "onedrop")
	nombre := "cloudflared-" + versionCloudflared
	if runtime.GOOS == "windows" {
		nombre += ".exe"
	}
	ruta := filepath.Join(dir, nombre)
	if info, err := os.Stat(ruta); err == nil && info.Mode().IsRegular() {
		return ruta, nil
	}

	clave := runtime.GOOS + "/" + runtime.GOARCH
	d, ok := tablaCloudflared[clave]
	if !ok {
		return "", fmt.Errorf("no hay cloudflared para %s: instálalo a mano (https://github.com/cloudflare/cloudflared/releases)", clave)
	}

	if err := confirmarDescarga(aceptar, entrada, tty); err != nil {
		return "", err
	}
	fmt.Fprintf(os.Stderr, "Descargando cloudflared %s…\n", versionCloudflared)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := descargarCloudflared(ctx, urlCloudflared+d.archivo, d, dir, ruta); err != nil {
		return "", err
	}
	return ruta, nil
}

// confirmarDescarga pide permiso antes de bajar el binario de Cloudflare.
func confirmarDescarga(aceptar bool, entrada io.Reader, tty bool) error {
	if aceptar {
		return nil
	}
	if !tty {
		return errors.New("falta cloudflared y no hay terminal para confirmar su descarga: usa --yes")
	}

	fmt.Fprint(os.Stderr, "Falta cloudflared, el programa de Cloudflare que abre el túnel. ¿Descargarlo ahora? [S/n] ")
	resp, _ := bufio.NewReader(entrada).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(resp)) {
	case "", "s", "si", "sí", "y", "yes":
		return nil
	}
	return errors.New("descarga de cloudflared cancelada")
}

// descargarCloudflared baja el archivo a un temporal de dir, verifica su suma
// y solo entonces lo extrae (si es un .tgz), da permiso de ejecución y lo
// renombra a ruta.
func descargarCloudflared(ctx context.Context, url string, d descarga, dir, ruta string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("descargando cloudflared: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("descargando cloudflared: %s", resp.Status)
	}

	tmp, err := os.CreateTemp(dir, "descarga-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())

	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(tmp, h), resp.Body)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("descargando cloudflared: %w", err)
	}
	if hex.EncodeToString(h.Sum(nil)) != d.sha256 {
		return errors.New("la suma SHA-256 de cloudflared no coincide: descarga corrupta o alterada")
	}

	if d.tgz {
		return extraerCloudflared(tmp.Name(), dir, ruta)
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), ruta)
}

// extraerCloudflared saca del .tgz verificado solo la entrada "cloudflared".
func extraerCloudflared(archivo, dir, ruta string) error {
	f, err := os.Open(archivo)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return errors.New("el archivo de cloudflared no contiene el binario")
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg || path.Clean(h.Name) != "cloudflared" {
			continue
		}

		out, err := os.CreateTemp(dir, "cloudflared-*.tmp")
		if err != nil {
			return err
		}
		defer os.Remove(out.Name())
		if _, err := io.Copy(out, tr); err != nil {
			out.Close()
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
		if err := os.Chmod(out.Name(), 0o755); err != nil {
			return err
		}
		return os.Rename(out.Name(), ruta)
	}
}
