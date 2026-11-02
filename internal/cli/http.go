package cli

import (
	"net/http"
	"strings"
)

// doer añade las cabeceras de autenticación a todas las peticiones del CLI.
// El token de la API va en X-Api-Token (no en Authorization) para poder
// convivir con el basic auth que ponga Traefik delante.
type doer struct {
	client *http.Client
	token  string
	basic  string
}

func newDoer(token, basic string) *doer {
	return &doer{client: &http.Client{}, token: token, basic: basic}
}

func (d *doer) do(req *http.Request) (*http.Response, error) {
	if d.token != "" {
		req.Header.Set("X-Api-Token", d.token)
	}
	if d.basic != "" {
		if user, pass, ok := strings.Cut(d.basic, ":"); ok {
			req.SetBasicAuth(user, pass)
		}
	}
	return d.client.Do(req)
}
