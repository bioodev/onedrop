package api

import (
	"net/http"

	"rsc.io/qr"
)

// handleQR devuelve el código QR de un enlace, para compartirlo desde el móvil.
func (s *Server) handleQR(w http.ResponseWriter, r *http.Request) {
	text := r.URL.Query().Get("d")
	if text == "" || len(text) > 512 {
		http.Error(w, "enlace inválido", http.StatusBadRequest)
		return
	}

	code, err := qr.Encode(text, qr.M)
	if err != nil {
		s.log.Error("generando QR", "err", err)
		http.Error(w, "no se pudo generar el QR", http.StatusInternalServerError)
		return
	}
	code.Scale = 6

	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(code.PNG())
}
