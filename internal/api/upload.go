package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/bioodev/onedrop/internal/store"
)

const maxJSONBody = 1 << 20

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

// handleCreate registra un envío y devuelve cuántos trozos hay que subir.
func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, maxJSONBody)).Decode(&req); err != nil {
		s.fail(w, http.StatusBadRequest, "JSON inválido")
		return
	}

	name := sanitizeName(req.Filename)
	if name == "" {
		s.fail(w, http.StatusBadRequest, "nombre de archivo inválido")
		return
	}
	if req.Size <= 0 {
		s.fail(w, http.StatusBadRequest, "tamaño inválido")
		return
	}
	if req.Size > s.cfg.MaxSize {
		s.fail(w, http.StatusRequestEntityTooLarge,
			fmt.Sprintf("el archivo supera el máximo permitido (%s)", HumanSize(s.cfg.MaxSize)))
		return
	}

	ttl := s.cfg.DefaultTTL
	if req.ExpiresIn != "" {
		d, err := time.ParseDuration(req.ExpiresIn)
		if err != nil || d <= 0 {
			s.fail(w, http.StatusBadRequest, "expires_in inválido (ej: 30m, 6h, 48h)")
			return
		}
		if d > s.cfg.MaxTTL {
			s.fail(w, http.StatusBadRequest,
				fmt.Sprintf("expires_in supera el máximo (%s)", s.cfg.MaxTTL))
			return
		}
		ttl = d
	}

	maxDownloads := req.MaxDownloads
	switch {
	case maxDownloads == 0:
		maxDownloads = 1
	case maxDownloads < 1 || maxDownloads > 100:
		s.fail(w, http.StatusBadRequest, "max_downloads debe estar entre 1 y 100")
		return
	}

	id, err := randomID()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "no se pudo generar el id")
		return
	}
	token, tokenHash, err := newToken()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "no se pudo generar el token")
		return
	}

	now := s.now()
	sh := store.Shipment{
		ID:           id,
		StorageKey:   "objects/" + id,
		Filename:     name,
		ContentType:  contentTypeFor(name),
		Size:         req.Size,
		PartSize:     s.cfg.PartSize,
		CreatedAt:    now,
		ExpiresAt:    now.Add(ttl),
		MaxDownloads: maxDownloads,
	}

	if err := s.store.Create(r.Context(), sh, tokenHash); err != nil {
		s.log.Error("creando envío", "err", err)
		s.fail(w, http.StatusInternalServerError, "no se pudo crear el envío")
		return
	}

	writeJSON(w, http.StatusCreated, createResponse{
		ID:       id,
		Token:    token,
		URL:      s.urlFor(token),
		PartSize: s.cfg.PartSize,
		Parts:    partsFor(req.Size, s.cfg.PartSize),
	})
}

// handlePart recibe un trozo y lo escribe en el almacenamiento.
func (s *Server) handlePart(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 1 {
		s.fail(w, http.StatusBadRequest, "número de trozo inválido")
		return
	}

	sh, err := s.store.Get(r.Context(), id)
	if err != nil {
		s.fail(w, http.StatusNotFound, "envío no encontrado")
		return
	}
	if sh.State != store.StatePending || s.now().After(sh.ExpiresAt) {
		s.fail(w, http.StatusConflict, "el envío ya no acepta trozos")
		return
	}

	total := partsFor(sh.Size, sh.PartSize)
	if n > total {
		s.fail(w, http.StatusBadRequest, "número de trozo fuera de rango")
		return
	}

	offset := int64(n-1) * sh.PartSize
	expected := sh.PartSize
	if n == total {
		expected = sh.Size - offset
	}
	if r.ContentLength > expected {
		s.fail(w, http.StatusRequestEntityTooLarge, "el trozo supera el tamaño esperado")
		return
	}

	body := http.MaxBytesReader(w, r.Body, expected)
	if err := s.blob.PutPart(r.Context(), sh.StorageKey, n, offset, expected, body); err != nil {
		s.log.Error("guardando trozo", "id", id, "part", n, "err", err)
		s.fail(w, http.StatusBadRequest, "no se pudo guardar el trozo (¿tamaño incorrecto?)")
		return
	}
	if err := s.store.AddPart(r.Context(), id, n, expected); err != nil {
		s.log.Error("registrando trozo", "id", id, "part", n, "err", err)
		s.fail(w, http.StatusInternalServerError, "no se pudo registrar el trozo")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// handleComplete verifica que están todos los trozos y publica el envío.
func (s *Server) handleComplete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	sh, err := s.store.Get(r.Context(), id)
	if err != nil {
		s.fail(w, http.StatusNotFound, "envío no encontrado")
		return
	}
	if sh.State != store.StatePending {
		s.fail(w, http.StatusConflict, "el envío ya estaba completado")
		return
	}

	total := partsFor(sh.Size, sh.PartSize)
	got, err := s.store.PartCount(r.Context(), id)
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "no se pudo verificar el envío")
		return
	}
	if got != total {
		s.fail(w, http.StatusConflict,
			fmt.Sprintf("faltan trozos: %d de %d", got, total))
		return
	}

	if err := s.blob.Complete(r.Context(), sh.StorageKey, sh.Size); err != nil {
		s.log.Error("cerrando objeto", "id", id, "err", err)
		s.fail(w, http.StatusInternalServerError, "no se pudo cerrar el archivo")
		return
	}
	if err := s.store.Ready(r.Context(), id); err != nil {
		s.fail(w, http.StatusInternalServerError, "no se pudo publicar el envío")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"id": id, "status": "ready"})
}

// handleDelete cancela un envío y borra su contenido.
func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sh, err := s.store.Get(r.Context(), id)
	if err != nil {
		s.fail(w, http.StatusNotFound, "envío no encontrado")
		return
	}
	if err := s.blob.Delete(r.Context(), sh.StorageKey); err != nil {
		s.log.Error("borrando blob", "id", id, "err", err)
		s.fail(w, http.StatusInternalServerError, "no se pudo borrar el archivo")
		return
	}
	if err := s.store.Purge(r.Context(), id); err != nil {
		s.fail(w, http.StatusInternalServerError, "no se pudo borrar el registro")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- utilidades ----

func (s *Server) urlFor(token string) string {
	return s.cfg.BaseURL + "/s/" + token
}

// newToken genera un token de 128 bits y su hash para la base de datos.
func newToken() (token string, hash []byte, err error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(token))
	return token, sum[:], nil
}

func randomID() (string, error) {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func partsFor(size, partSize int64) int {
	return int((size + partSize - 1) / partSize)
}

func contentTypeFor(name string) string {
	if ct := mime.TypeByExtension(filepath.Ext(name)); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

func sanitizeName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base(strings.TrimSpace(name))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if name == "." || name == ".." || name == "/" {
		return ""
	}
	if len(name) > 200 {
		name = name[len(name)-200:]
	}
	return name
}
