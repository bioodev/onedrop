// Paquete api expone el HTTP del servidor onedrop.
package api

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/bioodev/onedrop/internal/blob"
	"github.com/bioodev/onedrop/internal/config"
	"github.com/bioodev/onedrop/internal/store"
)

//go:embed templates/*.html
var templateFS embed.FS

// Server agrupa las dependencias de la capa HTTP.
type Server struct {
	cfg   config.Server
	store *store.Store
	blob  blob.Blob
	tmpl  *template.Template
	log   *slog.Logger
	now   func() time.Time

	// AlDescargar avisa tras cada intento de descarga, con las que quedan y si
	// el archivo salió completo. Lo usa el modo share; nil no hace nada.
	AlDescargar func(restantes int, completa bool)
}

// New construye el servidor HTTP.
func New(cfg config.Server, st *store.Store, bl blob.Blob, log *slog.Logger) (*Server, error) {
	tmpl, err := template.New("").Funcs(template.FuncMap{"human": HumanSize}).
		ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return &Server{cfg: cfg, store: st, blob: bl, tmpl: tmpl, log: log, now: time.Now}, nil
}

// Handler devuelve el router con todos los middlewares.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", s.handleHealth)

	mux.HandleFunc("POST /api/shipments", s.auth(s.handleCreate))
	mux.HandleFunc("PUT /api/shipments/{id}/parts/{n}", s.auth(s.handlePart))
	mux.HandleFunc("POST /api/shipments/{id}/complete", s.auth(s.handleComplete))
	mux.HandleFunc("DELETE /api/shipments/{id}", s.auth(s.handleDelete))

	mux.HandleFunc("GET /s/{token}", s.handlePage)
	mux.HandleFunc("POST /d/{token}", s.handleDownload)
	mux.HandleFunc("GET /qr", s.handleQR)
	mux.HandleFunc("GET /{$}", s.handleIndex)

	return s.recoverer(s.logger(mux))
}

// ---- middlewares ----

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	want := []byte(s.cfg.Token)
	return func(w http.ResponseWriter, r *http.Request) {
		// X-Api-Token permite convivir con el basic auth de Traefik, que usa
		// la cabecera Authorization.
		got := []byte(r.Header.Get("X-Api-Token"))
		if len(got) == 0 {
			got = []byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		}
		if subtle.ConstantTimeCompare(got, want) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="onedrop"`)
			s.fail(w, http.StatusUnauthorized, "token inválido")
			return
		}
		next(w, r)
	}
}

func (s *Server) logger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.log.Info("http",
			"method", r.Method,
			"path", redactPath(r.URL.Path),
			"status", rec.status,
			"dur", time.Since(start).Round(time.Millisecond).String(),
			"bytes", rec.bytes,
		)
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				s.log.Error("panic", "path", redactPath(r.URL.Path), "err", fmt.Sprint(v))
				s.fail(w, http.StatusInternalServerError, "error interno")
			}
		}()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	n, err := r.ResponseWriter.Write(b)
	r.bytes += int64(n)
	return n, err
}

// Flush permite que el streaming de descarga no se bufferee.
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// ---- helpers ----

func (s *Server) fail(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func redactPath(p string) string {
	parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
	if len(parts) >= 2 && (parts[0] == "s" || parts[0] == "d") {
		return "/" + parts[0] + "/***"
	}
	return p
}

// HumanSize formatea bytes en unidades binarias.
func HumanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for n/div >= unit && exp < 5 {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func isNotFound(err error) bool {
	return errors.Is(err, store.ErrNotFound)
}
