package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/bioodev/onedrop/internal/config"
)

type createRequest struct {
	Filename     string `json:"filename"`
	Size         int64  `json:"size"`
	ExpiresIn    string `json:"expires_in,omitempty"`
	MaxDownloads int    `json:"max_downloads,omitempty"`
}

type createResponse struct {
	ID       string `json:"id"`
	Token    string `json:"token"`
	URL      string `json:"url"`
	PartSize int64  `json:"part_size"`
	Parts    int    `json:"parts"`
}

// Send sube un archivo y deja la URL en stdout.
func Send(args []string) error {
	cfg := config.LoadClient()

	fs := flag.NewFlagSet("send", flag.ExitOnError)
	server := fs.String("server", cfg.Server, "URL del servidor (o ONEDROP_SERVER)")
	token := fs.String("token", cfg.Token, "token de API (o ONEDROP_TOKEN)")
	expires := fs.Duration("expires", 24*time.Hour, "vida del envío (ej: 30m, 6h, 48h)")
	maxDownloads := fs.Int("max-downloads", 1, "descargas permitidas")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "uso: onedrop send <archivo> [opciones]\n\nOpciones:")
		fs.PrintDefaults()
	}
	pos := parseArgs(fs, args)
	if len(pos) != 1 {
		return errors.New("uso: onedrop send <archivo>")
	}
	path := pos[0]

	if *server == "" {
		return errors.New("falta el servidor: usa --server o ONEDROP_SERVER")
	}
	if *token == "" {
		return errors.New("falta el token: usa --token o ONEDROP_TOKEN")
	}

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

	base := strings.TrimRight(*server, "/")
	client := &http.Client{}

	// 1) crear el envío
	body, _ := json.Marshal(createRequest{
		Filename:     info.Name(),
		Size:         info.Size(),
		ExpiresIn:    expires.String(),
		MaxDownloads: *maxDownloads,
	})
	var created createResponse
	if err := doJSON(client, http.MethodPost, base+"/api/shipments", *token, body, &created); err != nil {
		return fmt.Errorf("creando envío: %w", err)
	}

	// 2) subir los trozos
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	prog := newProgress("subiendo", info.Size())
	prog.startTicker()

	for n := 1; n <= created.Parts; n++ {
		offset := int64(n-1) * created.PartSize
		size := created.PartSize
		if n == created.Parts {
			size = info.Size() - offset
		}
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			prog.finish()
			return err
		}

		url := fmt.Sprintf("%s/api/shipments/%s/parts/%d", base, created.ID, n)
		req, err := http.NewRequest(http.MethodPut, url,
			io.NopCloser(io.TeeReader(io.LimitReader(f, size), prog)))
		if err != nil {
			prog.finish()
			return err
		}
		req.ContentLength = size
		req.Header.Set("Authorization", "Bearer "+*token)
		req.Header.Set("Content-Type", "application/octet-stream")

		resp, err := client.Do(req)
		if err != nil {
			prog.finish()
			return fmt.Errorf("subiendo trozo %d/%d: %w", n, created.Parts, err)
		}
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			prog.finish()
			return fmt.Errorf("subiendo trozo %d/%d: %s: %s", n, created.Parts, resp.Status, strings.TrimSpace(string(msg)))
		}
	}
	prog.finish()

	// 3) cerrar el envío
	if err := doJSON(client, http.MethodPost, base+"/api/shipments/"+created.ID+"/complete",
		*token, []byte("{}"), nil); err != nil {
		return fmt.Errorf("cerrando envío: %w", err)
	}

	fmt.Println(created.URL)
	return nil
}

// doJSON hace una petición con token y decodifica la respuesta si hace falta.
func doJSON(client *http.Client, method, url, token string, body []byte, out any) error {
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}
