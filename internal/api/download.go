package api

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/bioodev/onedrop/internal/store"
)

type pageData struct {
	Filename string
	Size     string
	Expires  string
	Token    string
	Gone     bool
	Message  string
	MaxDown  int
}

// handlePage muestra la página de descarga sin consumir el envío. Se separa
// del POST /d/{token} para que los previews de enlaces no quemen el archivo.
func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	sum := sha256.Sum256([]byte(token))

	sh, err := s.store.ByToken(r.Context(), sum[:])
	if err != nil || sh.State != store.StateReady || s.now().After(sh.ExpiresAt) {
		s.renderPage(w, http.StatusGone, pageData{
			Gone:    true,
			Message: "Este enlace ya no existe: se descargó o caducó.",
		})
		return
	}

	s.renderPage(w, http.StatusOK, pageData{
		Filename: sh.Filename,
		Size:     HumanSize(sh.Size),
		Expires:  expiresIn(sh.ExpiresAt, s.now()),
		Token:    token,
		MaxDown:  sh.MaxDownloads,
	})
}

func (s *Server) renderPage(w http.ResponseWriter, status int, data pageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := s.tmpl.ExecuteTemplate(w, "download.html", data); err != nil {
		s.log.Error("renderizando página", "err", err)
	}
}

// handleDownload quema el envío y sirve el archivo. Es POST a propósito: un
// GET accidental (crawler, preview) destruiría el archivo.
func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	sum := sha256.Sum256([]byte(token))

	sh, err := s.store.Consume(r.Context(), sum[:], s.now())
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			http.Error(w, "enlace no encontrado", http.StatusNotFound)
		case errors.Is(err, store.ErrNotAvailable):
			http.Error(w, "este enlace ya se usó o caducó", http.StatusGone)
		default:
			s.log.Error("consumiendo envío", "err", err)
			http.Error(w, "error interno", http.StatusInternalServerError)
		}
		return
	}

	rc, err := s.blob.Open(r.Context(), sh.StorageKey)
	if err != nil {
		s.log.Error("abriendo blob", "id", sh.ID, "err", err)
		http.Error(w, "no se pudo abrir el archivo", http.StatusInternalServerError)
		s.cleanup(r, sh)
		return
	}
	defer rc.Close()

	w.Header().Set("Content-Type", sh.ContentType)
	w.Header().Set("Content-Length", strconv.FormatInt(sh.Size, 10))
	w.Header().Set("Content-Disposition",
		mime.FormatMediaType("attachment", map[string]string{"filename": sh.Filename}))
	w.Header().Set("Cache-Control", "no-store")

	if _, err := io.Copy(w, rc); err != nil {
		s.log.Warn("descarga interrumpida", "id", sh.ID, "err", err)
	}

	s.cleanup(r, sh)
}

// cleanup borra el archivo y deja una lápida. Si algo falla, el barrido
// periódico vuelve a intentarlo al ver el estado consumed.
func (s *Server) cleanup(r *http.Request, sh store.Shipment) {
	// El contexto de la petición ya está cancelado cuando el cliente termina
	// de leer; el borrado debe completarse igualmente.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
	defer cancel()

	if err := s.blob.Delete(ctx, sh.StorageKey); err != nil {
		s.log.Error("borrando blob", "id", sh.ID, "err", err)
		return
	}
	if err := s.store.MarkDeleted(ctx, sh.ID); err != nil {
		s.log.Error("marcando borrado", "id", sh.ID, "err", err)
	}
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, indexHTML)
}

func expiresIn(t, now time.Time) string {
	d := t.Sub(now).Round(time.Minute)
	switch {
	case d <= 0:
		return "ya"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	default:
		return fmt.Sprintf("%d días", int(d.Hours()/24))
	}
}

const indexHTML = `<!doctype html>
<html lang="es">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="referrer" content="no-referrer">
<title>onedrop</title>
<style>
  html{color-scheme:light dark}
  body{margin:0;min-height:100vh;display:grid;place-items:center;
       font:16px/1.5 system-ui,-apple-system,"Segoe UI",sans-serif;
       background:#0d0f12;color:#e8eaed}
  main{max-width:34rem;padding:2rem}
  h1{font-size:1.4rem;letter-spacing:-.01em;margin:0 0 .25rem}
  p{color:#a7adb8;margin:.5rem 0}
  code{background:#1a1e24;padding:.15rem .4rem;border-radius:.3rem;color:#cfe3ff}
</style>
</head>
<body>
<main>
  <h1>onedrop</h1>
  <p>Servicio interno de envío de archivos de un solo uso.</p>
  <p>Para enviar: <code>onedrop send archivo.zip</code></p>
</main>
</body>
</html>`
