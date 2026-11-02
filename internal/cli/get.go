package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/bioodev/onedrop/internal/config"
)

// Get descarga (y destruye) un envío.
func Get(args []string) error {
	cfg := config.LoadClient()

	fs := flag.NewFlagSet("get", flag.ExitOnError)
	dest := fs.String("o", ".", "directorio de destino")
	server := fs.String("server", cfg.Server, "servidor (o ONEDROP_SERVER) si pasas solo el token")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "uso: onedrop get <url> [-o directorio]\n\nOpciones:")
		fs.PrintDefaults()
	}
	pos := parseArgs(fs, args)
	if len(pos) != 1 {
		return errors.New("uso: onedrop get <url> [-o directorio]")
	}

	link, err := downloadURL(pos[0], *server)
	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPost, link, nil)
	if err != nil {
		return err
	}
	resp, err := newDoer(cfg.Token, cfg.Basic).do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}

	if err := os.MkdirAll(*dest, 0o755); err != nil {
		return err
	}
	name := filenameFrom(resp, link)
	target := uniquePath(filepath.Join(*dest, name))
	tmp := target + ".part"

	f, err := os.Create(tmp)
	if err != nil {
		return err
	}

	prog := newProgress("descargando", resp.ContentLength)
	prog.startTicker()
	_, copyErr := io.Copy(io.MultiWriter(f, prog), resp.Body)
	prog.finish()

	closeErr := f.Close()
	if copyErr != nil {
		os.Remove(tmp)
		return copyErr
	}
	if closeErr != nil {
		os.Remove(tmp)
		return closeErr
	}
	if err := os.Rename(tmp, target); err != nil {
		os.Remove(tmp)
		return err
	}

	fmt.Println(target)
	return nil
}

// downloadURL acepta el enlace de la página (/s/TOKEN), el de descarga
// (/d/TOKEN) o un token suelto.
func downloadURL(arg, server string) (string, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return "", errors.New("falta el enlace")
	}

	if strings.HasPrefix(arg, "http://") || strings.HasPrefix(arg, "https://") {
		u, err := url.Parse(arg)
		if err != nil {
			return "", err
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) >= 2 && (parts[0] == "s" || parts[0] == "d") {
			return u.Scheme + "://" + u.Host + "/d/" + parts[1], nil
		}
		return arg, nil
	}

	if server == "" {
		return "", errors.New("para un token suelto necesitas --server o ONEDROP_SERVER")
	}
	return strings.TrimRight(server, "/") + "/d/" + arg, nil
}

func filenameFrom(resp *http.Response, link string) string {
	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		if _, params, err := mime.ParseMediaType(cd); err == nil {
			if n := params["filename"]; n != "" {
				return filepath.Base(n)
			}
		}
	}
	if u, err := url.Parse(link); err == nil {
		if base := filepath.Base(u.Path); base != "" && base != "/" && base != "." {
			return base
		}
	}
	return "descarga"
}

func uniquePath(path string) string {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return path
	}
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 1; i < 1000; i++ {
		candidate := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
	}
	return path
}
