package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/bioodev/onedrop/internal/store"
)

// Publicar registra un envío ya listo para descargar, sin subida por trozos.
// Lo usa el modo share, donde el archivo sigue en disco del usuario.
func (s *Server) Publicar(ctx context.Context, nombre string, tamano int64, ttl time.Duration, max int) (string, error) {
	name := sanitizeName(nombre)
	switch {
	case name == "":
		return "", errors.New("nombre de archivo inválido")
	case tamano <= 0:
		return "", errors.New("tamaño inválido")
	case ttl <= 0:
		return "", errors.New("caducidad inválida")
	case max < 1 || max > 100:
		return "", errors.New("max_downloads debe estar entre 1 y 100")
	}

	id, err := randomID()
	if err != nil {
		return "", err
	}
	token, tokenHash, err := newToken()
	if err != nil {
		return "", err
	}

	now := s.now()
	sh := store.Shipment{
		ID:           id,
		StorageKey:   "objects/" + id,
		Filename:     name,
		ContentType:  contentTypeFor(name),
		Size:         tamano,
		PartSize:     s.cfg.PartSize,
		CreatedAt:    now,
		ExpiresAt:    now.Add(ttl),
		MaxDownloads: max,
	}
	if err := s.store.Create(ctx, sh, tokenHash); err != nil {
		return "", err
	}
	if err := s.store.Ready(ctx, id); err != nil {
		return "", err
	}
	return token, nil
}

// HandlerCompartir expone solo lo necesario para descargar: la página, la
// descarga y el healthz. Sin API de subida, sin QR y sin portada.
func (s *Server) HandlerCompartir() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /s/{token}", s.handlePage)
	mux.HandleFunc("POST /d/{token}", s.handleDownload)

	return s.recoverer(s.logger(mux))
}
