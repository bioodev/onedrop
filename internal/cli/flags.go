package cli

import (
	"flag"
	"fmt"
	"strings"

	"github.com/bioodev/onedrop/internal/config"
)

// applyServeFlags permite sobrescribir lo esencial sin tocar el entorno.
func applyServeFlags(cfg *config.Server, args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	fs.SetOutput(flag.CommandLine.Output())

	fs.StringVar(&cfg.Addr, "addr", cfg.Addr, "dirección de escucha (ej: :8080)")
	fs.StringVar(&cfg.BaseURL, "base-url", cfg.BaseURL, "URL pública usada en los enlaces")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), `onedrop serve - servidor

Variables de entorno:
  ONEDROP_TOKEN       token compartido para crear envíos (obligatorio)
  ONEDROP_ADDR        dirección de escucha           (def: :8080)
  ONEDROP_BASE_URL    URL pública                    (def: http://localhost:8080)
  ONEDROP_DATA        directorio de datos            (def: data)
  ONEDROP_DB          ruta de SQLite                 (def: $ONEDROP_DATA/onedrop.db)
  ONEDROP_PART_SIZE   tamaño de trozo                (def: 32MiB)
  ONEDROP_MAX_SIZE    tamaño máximo por archivo      (def: 10GiB)
  ONEDROP_TTL         caducidad por defecto          (def: 24h)
  ONEDROP_MAX_TTL     caducidad máxima aceptada      (def: 168h)

Opciones:`)
		fs.PrintDefaults()
	}
	_ = fs.Parse(args)

	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
}

// parseArgs permite poner las opciones después del argumento posicional
// ("send archivo.tar --expires 6h"), que es lo natural al escribir.
func parseArgs(fs *flag.FlagSet, args []string) []string {
	var flags, pos []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			pos = append(pos, args[i+1:]...)
			return pos
		case len(a) > 1 && a[0] == '-':
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if strings.Contains(name, "=") {
				continue
			}
			f := fs.Lookup(name)
			if f == nil {
				continue
			}
			if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
				continue
			}
			if i+1 < len(args) {
				flags = append(flags, args[i+1])
				i++
			}
		default:
			pos = append(pos, a)
		}
	}

	_ = fs.Parse(flags)
	return pos
}
