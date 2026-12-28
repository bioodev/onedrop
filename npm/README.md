# onedrop

Envía un archivo con un enlace de un solo uso: se borra al descargarlo.

```sh
npx onedrop share informe.pdf
```

La primera vez, `npx` descarga el binario de la versión del paquete, comprueba su
SHA-256 contra `checksums.json` y solo entonces lo ejecuta. Se guarda en
`~/.cache/onedrop/<versión>/` (en Windows, `%LOCALAPPDATA%\onedrop\<versión>\`).

Para usar otra fuente de binarios, define `ONEDROP_DESCARGAS` con la URL base
(debe terminar en `/`).

Verás el enlace, un código QR y la ruta de una imagen del QR para enviarla por chat.
La imagen se borra al terminar.

Mientras `share` esté activo, el equipo debe seguir encendido: el archivo sale de
tu máquina y el tráfico pasa por Cloudflare. Ctrl+C cancela el enlace.

Más información en el repositorio: https://github.com/bioodev/onedrop
