<div align="center">

<h1><img src="docs/marca/banner.svg" alt="onedrop: Un enlace. Una descarga. Nada más." width="100%"></h1>

<p><b>Envío de archivos autoalojado con enlaces que se destruyen al descargarlos.</b></p>

<p>
  <img src="https://img.shields.io/badge/Go-1.27-0B7285?logo=go&logoColor=white" alt="Go 1.27">
  <img src="https://img.shields.io/badge/SQLite-embebido-0B7285?logo=sqlite&logoColor=white" alt="SQLite embebido">
  <img src="https://img.shields.io/badge/Docker-compose-0B7285?logo=docker&logoColor=white" alt="Docker compose">
  <a href="LICENSE"><img src="https://img.shields.io/badge/licencia-AGPL--3.0-0B2530" alt="Licencia AGPL-3.0"></a>
</p>

<p>
  <a href="#-pruébalo-en-un-minuto">Pruébalo</a> ·
  <a href="#-instalación">Instalación</a> ·
  <a href="#-uso">Uso</a> ·
  <a href="#-referencias">Documentación</a>
</p>

</div>

Subes un archivo, obtienes un enlace y el archivo **se borra al descargarlo**. Sin cuentas, sin nube ajena y sin el límite de los servicios que incrustan el contenido en la URL. Es para archivos grandes (informes, respaldos, videos) donde lo que quieres es que el enlace muera.

| Subir | Descargar |
|---|---|
| ![Formulario de subida con el enlace y su código QR](docs/img/enviar.png) | ![Página de descarga](docs/img/descargar.png) |

## ✨ Qué incluye

- **Un solo binario** con el servidor, el cliente de terminal y la interfaz web.
- **`share`**: comparte un archivo desde tu equipo, sin servidor ni cuenta, con un enlace temporal.
- **Enlaces de un solo uso**, o de varias descargas con `--max-downloads` (hasta 100).
- **Caducidad** configurable y barrido periódico de restos.
- **Almacenamiento local o compatible con S3** (Garage, MinIO, R2), elegible por entorno.
- **Progreso y código QR** al subir.

## 🔄 Cómo funciona

```
enviar:  CLI o web ──PUT por trozos──▶ servidor ──▶ blob (disco o S3)
                                          │
recibir: navegador ──POST /d/<token>──▶ servidor ──▶ descarga y, si era la última, borra
```

![Arquitectura de onedrop: CLI y navegador, un servidor y el almacenamiento](docs/img/arquitectura.png)

- La subida va **por trozos** (32 MiB por defecto). Así atraviesa proxies con límite de tamaño de petición, como Cloudflare (100 MB).
- La página del enlace (`/s/<token>`) **no consume** el envío. El botón hace un `POST /d/<token>`, para que las vistas previas de enlaces y los rastreadores no lo destruyan.
- El token de 128 bits se guarda **como hash** (SHA-256) en SQLite.
- La descarga se descuenta de forma atómica. Si el borrado del archivo falla, el barrido periódico lo reintenta.

---

## ⚡ Pruébalo en un minuto

Sin servidor propio: `share` abre un túnel temporal desde tu equipo y te da un enlace.

```bash
npx onedrop share informe.pdf     # imprime el enlace
```

Con Node 18 o superior no hay nada que instalar. Sin Node, descarga el binario:

```bash
# Linux de 64 bits; los demás sistemas están en la página de versiones
curl -fLo onedrop https://github.com/bioodev/onedrop/releases/latest/download/onedrop_linux_amd64
chmod +x onedrop
./onedrop share informe.pdf
```

```
onedrop share <archivo> [--expires 1h] [--max-downloads 1] [--qr imagen.png] [--yes]
```

- Muestra el enlace, un código QR y la ruta de una **imagen del QR** (`onedrop-qr.png`, en la carpeta actual). Envía el enlace o la imagen: llevan al mismo sitio. La imagen se borra al terminar, porque el enlace ya no sirve. Con `--qr` eliges dónde guardarla.
- La primera vez pide permiso para descargar `cloudflared`, el programa que abre el túnel. Con `--yes` no pregunta.
- El enlace caduca en 1 hora por defecto (máximo 24 horas) y admite una descarga por defecto.
- **Tu equipo tiene que seguir encendido** y la ventana abierta: el archivo sale de tu equipo y no se copia a ningún sitio.
- **El tráfico pasa por Cloudflare**, que puede ver el contenido. No hay cifrado extremo a extremo.
- Los túneles rápidos de Cloudflare **no tienen garantía de disponibilidad**.
- El archivo original **nunca se borra**. Ctrl+C cancela el enlace.

Hay binarios para Linux, macOS y Windows en la [página de versiones](https://github.com/bioodev/onedrop/releases), con sus sumas en `SHA256SUMS`. `npx` descarga ese mismo binario y comprueba su suma antes de ejecutarlo.

---

## 📥 Instalación

Descarga un binario de la [página de versiones](https://github.com/bioodev/onedrop/releases) o compílalo:

```bash
git clone https://github.com/bioodev/onedrop.git
cd onedrop
make build        # binario en bin/onedrop
```

## 🚀 Uso

```bash
# servidor, con almacenamiento local
export ONEDROP_TOKEN=$(openssl rand -base64 32)
export ONEDROP_BASE_URL=http://localhost:8080
./bin/onedrop serve

# en otra terminal
export ONEDROP_SERVER=http://localhost:8080 ONEDROP_TOKEN=<el-mismo>
./bin/onedrop send informe.zip --expires 6h         # imprime el enlace
./bin/onedrop send video.mp4 --max-downloads 3
./bin/onedrop get <enlace> -o ~/Descargas
```

El progreso va a `stderr` y el enlace (o la ruta del archivo) a `stdout`, así que se puede usar en scripts.

En el navegador, abre `http://localhost:8080`, pega el token (queda en `localStorage`) y arrastra el archivo.

## 🔧 Configuración

### Servidor

| Variable | Defecto | Qué hace |
|---|---|---|
| `ONEDROP_TOKEN` | — | **Obligatorio.** Token para crear envíos |
| `ONEDROP_ADDR` | `:8080` | Dirección de escucha |
| `ONEDROP_BASE_URL` | `http://localhost:8080` | URL pública de los enlaces |
| `ONEDROP_DATA` | `data` | Directorio de datos (SQLite y archivos locales) |
| `ONEDROP_DB` | `$ONEDROP_DATA/onedrop.db` | Ruta de SQLite |
| `ONEDROP_PART_SIZE` | `32MiB` | Tamaño de trozo |
| `ONEDROP_MAX_SIZE` | `10GiB` | Tamaño máximo por archivo (`2GiB` en el `docker-compose.yml`) |
| `ONEDROP_TTL` | `24h` | Caducidad por defecto |
| `ONEDROP_MAX_TTL` | `168h` | Caducidad máxima aceptada |

### Almacenamiento

| Variable | Defecto | Qué hace |
|---|---|---|
| `ONEDROP_STORAGE` | `local` | `local` o `s3` |
| `ONEDROP_S3_ENDPOINT` | — | Por ejemplo, `http://garage:3900` |
| `ONEDROP_S3_BUCKET` | — | Bucket de los objetos |
| `ONEDROP_S3_ACCESS_KEY` | — | Clave de acceso |
| `ONEDROP_S3_SECRET_KEY` | — | Clave secreta |
| `ONEDROP_S3_REGION` | `garage` | Región (Garage ignora el valor) |
| `ONEDROP_S3_PATH_STYLE` | `true` | Necesario en Garage y MinIO |

### Cliente

| Variable | Qué hace |
|---|---|
| `ONEDROP_SERVER` | URL del servidor |
| `ONEDROP_TOKEN` | Token de API |
| `ONEDROP_BASIC_AUTH` | `usuario:clave`, si el proxy pide autenticación básica |

## 🔌 Endpoints

| Método y ruta | Qué hace |
|---|---|
| `POST /api/shipments` | Crea un envío (`filename`, `size`, `expires_in`, `max_downloads`) |
| `PUT /api/shipments/{id}/parts/{n}` | Sube un trozo |
| `POST /api/shipments/{id}/complete` | Publica el envío |
| `DELETE /api/shipments/{id}` | Cancela y borra |
| `GET /s/{token}` | Página de descarga, sin consumir |
| `POST /d/{token}` | Descarga y descuenta |
| `GET /qr?d=<url>` | Imagen PNG con el código QR |
| `GET /healthz` | Estado del servicio |

Las rutas `/api/*` piden el token. El resto es público por diseño: el enlace es la credencial.

## 📦 Despliegue

```bash
cp .env.example .env      # define ONEDROP_TOKEN y ONEDROP_BASE_URL
docker compose up -d --build
```

El `docker-compose.yml` no publica puertos: asume un proxy delante que termine HTTPS. Hay más detalle en [despliegue](docs/DESPLIEGUE.md), con Dokploy y Garage.

## 🧪 Pruebas

```bash
make test         # unitarias y de integración
make smoke        # flujo completo contra un servidor temporal
make vet
```

## ⚠️ Limitaciones

- **`share` necesita tu equipo encendido** y depende de un túnel de Cloudflare. Si se corta la conexión, el enlace deja de funcionar.
- **No es un gestor de secretos.** No hay cifrado en el cliente: el servidor ve los archivos.
- **Una descarga cortada igual cuenta.** Si era la última, el archivo se borra y hay que volver a enviarlo.
- **Sin reanudación:** si se corta una subida, se envía de nuevo.
- **Un archivo por envío.**
- **Un solo token compartido**, sin usuarios, cuotas ni límite de peticiones.
- **`/qr` es público** y genera el código de cualquier texto de hasta 512 caracteres.
- **El almacenamiento S3 no tiene pruebas automáticas**, y admite 10.000 trozos como máximo (unos 320 GiB con trozos de 32 MiB).

## 🗂️ Estructura

```
📄 main.go              ← subcomandos serve, send, get, share y version
📁 internal/api         ← HTTP y plantillas web (templates/: base, envío y descarga)
📁 internal/blob        ← almacenamiento local, S3 y el archivo original de share
📁 internal/cli         ← servidor, cliente, share, túnel y progreso
📁 internal/config      ← variables de entorno
📁 internal/store       ← SQLite: consumo atómico y barrido
📁 npm                  ← paquete npm, para usarlo con npx
📁 docs                 ← arquitectura, despliegue y operación
📁 docs/marca           ← símbolo y banner
📁 docs/assets          ← logo claro, oscuro y símbolo
```

---

## 🔐 Seguridad

- **Token de API** para crear envíos. Sin él, `/api/*` responde 401. Se acepta en `Authorization: Bearer` o en `X-Api-Token`, para convivir con la autenticación básica de un proxy.
- **Enlaces de descarga** sin autenticación, protegidos por un token aleatorio de 128 bits.
- **Las rutas con token se enmascaran** en los registros del servidor.
- El archivo `.env` no se sube al repositorio.

Nada de esto sustituye a TLS.

## 📚 Referencias

| Documento | Contenido |
|---|---|
| [Arquitectura](docs/ARQUITECTURA.md) | Decisiones de diseño y modelo de datos |
| [Despliegue](docs/DESPLIEGUE.md) | Docker Compose, Dokploy y Garage |
| [Operación](docs/OPERACION.md) | Respaldos y problemas frecuentes |
| [Identidad](docs/design.md) | Logo, colores y tipografía |
| [Licencia](LICENSE) | AGPL-3.0-or-later ([licencia comercial](COMMERCIAL.md)) |

## 👤 Autoría y licencia

Enrique Fernández Mora ([@bioodev](https://github.com/bioodev)), construido con agentes de IA.

Licencia [AGPL-3.0-or-later](LICENSE): puedes usarlo, modificarlo y autoalojarlo libremente; si lo ofreces a terceros por red debes publicar el código de tu versión. Para usos cerrados hay licencia comercial: ver [COMMERCIAL.md](COMMERCIAL.md). Contribuciones: [CONTRIBUTING.md](CONTRIBUTING.md). Las versiones anteriores al 2026-12-31 (incluidas las publicadas en npm) siguen bajo MIT.
