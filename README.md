# onedrop

Servicio interno de **envío de archivos de un solo uso**. Subes un archivo,
obtienes un enlace y el archivo **se borra al descargarlo**. Sin cuentas, sin
nube ajena y sin el límite de los servicios que incrustan el contenido en la
URL.

No es un gestor de secretos. Si lo que envías es sensible, usa algo con cifrado
de extremo a extremo. onedrop es para archivos grandes —informes, backups,
vídeos— donde lo que quieres es que el enlace muera.

```
$ onedrop send backup.tar.zst --expires 6h
https://drop.example.com/s/AbC123xyz...
```

## Estado

v0.1: servidor, CLI, interfaz web con progreso y QR, caducidad, borrado al
primer uso y barrido de restos. Almacenamiento local o compatible con S3
(Garage, MinIO, R2), elegible por entorno.

## Cómo funciona

```
enviar:  CLI o web --PUT por trozos--> servidor --> blob (disco o S3)
                                        |
recibir: navegador --POST /d/<token>--> servidor --stream--> y borra
```

- La subida va **por trozos** (32 MiB por defecto). Eso permite atravesar
  proxies con límite de tamaño de petición, como Cloudflare (100 MB), y es la
  base para reanudar y paralelizar más adelante.
- La página del enlace (`/s/<token>`) **no consume** el envío. El botón hace un
  `POST /d/<token>`: así los previews de enlaces y los crawlers no lo destruyen.
- El token de 128 bits se guarda **hasheado** (SHA-256) en SQLite.
- Al descargar, el envío se consume de forma atómica y el blob se borra. Si el
  borrado falla, el barrido periódico lo reintenta.

## Inicio rápido

```bash
# servidor, almacenamiento local
export ONEDROP_TOKEN=$(openssl rand -base64 32)
export ONEDROP_BASE_URL=http://localhost:8080
go run . serve

# en otra terminal
export ONEDROP_SERVER=http://localhost:8080 ONEDROP_TOKEN=<el-mismo>
go run . send ~/Documents/informe.zip --expires 6h
go run . get <la-url> -o ~/Descargas
```

La portada en `http://localhost:8080` permite subir desde el navegador.

## Uso

### Web

Abre `/`, pega el token de API una vez (queda en `localStorage`), arrastra el
archivo y obtén el enlace con QR. La barra muestra progreso y velocidad.

### CLI

```bash
onedrop send informe.zip                        # imprime la URL
onedrop send video.mp4 --expires 2h --max-downloads 3
onedrop get https://drop.example.com/s/AbC123 -o ~/Descargas
```

El progreso va a `stderr` y la URL (o la ruta del archivo) a `stdout`, así que
se puede usar en scripts:

```bash
URL=$(onedrop send backup.tar.zst --expires 1h) && echo "$URL" | xclip
```

## Configuración

### Servidor

| Variable | Defecto | Qué hace |
| --- | --- | --- |
| `ONEDROP_TOKEN` | — | **Obligatorio.** Token para crear envíos |
| `ONEDROP_ADDR` | `:8080` | Dirección de escucha |
| `ONEDROP_BASE_URL` | `http://localhost:8080` | URL pública usada en los enlaces |
| `ONEDROP_DATA` | `data` | Directorio de datos (SQLite y blobs locales) |
| `ONEDROP_DB` | `$ONEDROP_DATA/onedrop.db` | Ruta de SQLite |
| `ONEDROP_PART_SIZE` | `32MiB` | Tamaño de trozo |
| `ONEDROP_MAX_SIZE` | `10GiB` | Tamaño máximo por archivo |
| `ONEDROP_TTL` | `24h` | Caducidad por defecto |
| `ONEDROP_MAX_TTL` | `168h` | Caducidad máxima aceptada |

### Almacenamiento

| Variable | Defecto | Qué hace |
| --- | --- | --- |
| `ONEDROP_STORAGE` | `local` | `local` o `s3` |
| `ONEDROP_S3_ENDPOINT` | — | ej. `http://garage:3900` |
| `ONEDROP_S3_BUCKET` | — | bucket de los objetos |
| `ONEDROP_S3_ACCESS_KEY` | — | access key |
| `ONEDROP_S3_SECRET_KEY` | — | secret key |
| `ONEDROP_S3_REGION` | `garage` | región (Garage ignora el valor) |
| `ONEDROP_S3_PATH_STYLE` | `true` | path-style: necesario en Garage y MinIO |

Con `s3`, el volumen solo guarda SQLite; los archivos no lo tocan.

### Cliente

| Variable | Qué hace |
| --- | --- |
| `ONEDROP_SERVER` | URL del servidor |
| `ONEDROP_TOKEN` | token de API |
| `ONEDROP_BASIC_AUTH` | `usuario:clave` si el proxy pide basic auth |

## Seguridad

- **Token de API** para crear envíos. Sin él, `/api/*` responde 401.
- **Enlaces de descarga** sin autenticación, protegidos por un token aleatorio de
  128 bits que solo existe en el enlace.
- **Basic auth opcional** del proxy, declarado en el `docker-compose.yml` y
  activable por dominio. Protege todo el host, incluidos los enlaces.
- El token de API se acepta en `Authorization: Bearer` o en `X-Api-Token`. La
  segunda existe para convivir con el basic auth del proxy: el navegador reserva
  `Authorization` para sus propias credenciales.

Nada de esto sustituye a TLS. El servicio está pensado para ir detrás de un
proxy que termine HTTPS.

## Despliegue

Con Docker:

```bash
cp .env.example .env      # define ONEDROP_TOKEN y ONEDROP_BASE_URL
docker compose up -d --build
```

En Dokploy (Compose) y con Garage como almacenamiento:
ver **[docs/DESPLIEGUE.md](docs/DESPLIEGUE.md)**.

Operación, respaldos y problemas frecuentes:
**[docs/OPERACION.md](docs/OPERACION.md)**.

Decisiones de diseño y modelo de datos:
**[docs/ARQUITECTURA.md](docs/ARQUITECTURA.md)**.

## API

```
POST   /api/shipments                    {filename,size,expires_in,max_downloads}
PUT    /api/shipments/{id}/parts/{n}     bytes crudos del trozo
POST   /api/shipments/{id}/complete
DELETE /api/shipments/{id}               cancelar
GET    /s/{token}                        página de descarga
POST   /d/{token}                        descarga y destruye
GET    /qr?d=<url>                       PNG del código QR
GET    /healthz
```

`/api/*` pide el token. El resto es público por diseño (los enlaces son la
credencial).

## Desarrollo

```bash
make build        # binario en bin/onedrop
make test         # tests unitarios y de integración
make smoke        # flujo completo contra un servidor temporal
make vet
```

Estructura:

```
main.go                 subcomandos serve | send | get | version
internal/api            HTTP, plantillas y plantilla de subida
internal/blob           interfaz Storage + backends local y S3
internal/cli            servidor, cliente, progreso y flags
internal/config         entorno y parser de tamaños
internal/store          SQLite: consumo atómico, lápidas, barrido
```

## Licencia

MIT. Ver [LICENSE](LICENSE).
