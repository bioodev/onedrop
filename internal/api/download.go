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
	Left     int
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
		Left:     sh.MaxDownloads - sh.Downloads,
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
		s.avisarDescarga(sh, false)
		return
	}
	defer rc.Close()

	w.Header().Set("Content-Type", sh.ContentType)
	w.Header().Set("Content-Length", strconv.FormatInt(sh.Size, 10))
	w.Header().Set("Content-Disposition",
		mime.FormatMediaType("attachment", map[string]string{"filename": sh.Filename}))
	w.Header().Set("Cache-Control", "no-store")

	n, err := io.Copy(w, rc)
	if err != nil {
		s.log.Warn("descarga interrumpida", "id", sh.ID, "err", err)
	}

	s.cleanup(r, sh)
	s.avisarDescarga(sh, err == nil && n == sh.Size)
}

// avisarDescarga llama a AlDescargar con las descargas que quedan.
func (s *Server) avisarDescarga(sh store.Shipment, completa bool) {
	if s.AlDescargar != nil {
		s.AlDescargar(sh.MaxDownloads-sh.Downloads, completa)
	}
}

// cleanup borra el archivo y deja una lápida. Si algo falla, el barrido
// periódico vuelve a intentarlo al ver el estado consumed.
func (s *Server) cleanup(r *http.Request, sh store.Shipment) {
	// Con descargas pendientes el archivo se conserva.
	if sh.State != store.StateConsumed {
		return
	}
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
	w.Header().Set("Cache-Control", "no-store")
	err := s.tmpl.ExecuteTemplate(w, "index.html", map[string]any{
		"MaxSize":  HumanSize(s.cfg.MaxSize),
		"MaxBytes": s.cfg.MaxSize,
	})
	if err != nil {
		s.log.Error("renderizando portada", "err", err)
	}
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
