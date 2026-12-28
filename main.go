// Comando onedrop: servidor y cliente de envío de archivos de un solo uso.
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/bioodev/onedrop/internal/cli"
)

var version = "0.1.0-dev"

func main() {
	if len(os.Args) < 2 {
		uso()
		os.Exit(2)
	}

	var err error
	switch os.Args[1] {
	case "share":
		err = cli.Share(version, os.Args[2:])
	case "serve":
		err = cli.Serve(version, os.Args[2:])
	case "send":
		err = cli.Send(os.Args[2:])
	case "get":
		err = cli.Get(os.Args[2:])
	case "version", "-v", "--version":
		fmt.Println("onedrop", version)
	case "help", "-h", "--help":
		uso()
	default:
		fmt.Fprintf(os.Stderr, "comando desconocido: %s\n\n", os.Args[1])
		uso()
		os.Exit(2)
	}

	if errors.Is(err, cli.ErrCancelado) {
		os.Exit(130)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func uso() {
	const txt = `onedrop - envía archivos que se borran al descargarlos

Uso:
  onedrop share <archivo>            comparte un archivo con un enlace de un solo uso
  onedrop serve                      arranca el servidor
  onedrop send <archivo>             crea un envío e imprime la URL
  onedrop get <url-o-enlace> [-o .]  descarga y destruye el envío
  onedrop version

Ejemplos:
  onedrop share informe.pdf --expires 2h --qr enviar.png
  ONEDROP_TOKEN=secreto onedrop serve
  ONEDROP_SERVER=https://drop.midominio ONEDROP_TOKEN=secreto \
    onedrop send informe.zip --expires 6h
  onedrop get https://drop.midominio/s/AbC123xyz -o ~/Descargas

El servidor se configura por variables de entorno; ejecuta "onedrop serve -h"
para verlas todas.`
	fmt.Println(txt)
}
