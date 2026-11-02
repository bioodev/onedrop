# onedrop

Servicio interno de **envío de archivos de un solo uso**. Subes un archivo, obtienes
un enlace, y el archivo **se borra al descargarlo**. Sin cuentas, sin nube ajena,
sin límite práctico de tamaño.

No es un gestor de secretos: si necesitas cifrado de extremo a extremo, usa
[ots](https://github.com/Luzifer/ots). onedrop es para archivos grandes
(informes, backups, vídeos) donde lo que quieres es que el enlace muera.

## Estado

v0 funcional: servidor, CLI, interfaz web de subida con progreso y QR,
caducidad, borrado al primer uso y barrido de restos. Almacenamiento local o
compatible con S3 (Garage, MinIO, R2), elegible por entorno.

## Cómo funciona

```
enviar:  CLI o web --PUT por trozos--> servidor --> ./data/blobs/objects/<id>
                                        |
recibir: navegador --POST /d/token--> servidor --stream--> y borra
```

- La portada (`/`) es la interfaz de subida: arrastras el archivo, pegas el
  token de API una vez (queda en `localStorage`), ves el progreso y obtienes el
  enlace con QR para pasarlo al móvil.

- La subida va **por trozos** (32 MiB por defecto) para atravesar proxies con
  límite de tamaño de petición, como Cloudflare (100 MB por request).
- La página del enlace (`/s/<token>`) **no consume** el envío; el botón hace un
  `POST /d/<token>`. Así los previews de enlaces y los crawlers no lo destruyen.
- El token de 128 bits se guarda **hasheado** (SHA-256) en SQLite.
- Al descargar, el envío se consume de forma atómica y el archivo se borra. Si
  el borrado falla, el barrido periódico lo reintenta.

## Compilar

```bash
go build -trimpath -ldflags "-s -w" -o bin/onedrop .
# o
make build
```

## Servidor

```bash
export ONEDROP_TOKEN="algo-largo-y-aleatorio"
export ONEDROP_BASE_URL="https://drop.midominio"
./bin/onedrop serve
```

| Variable | Defecto | Qué hace |
| --- | --- | --- |
| `ONEDROP_TOKEN` | — | **Obligatorio.** Token para crear envíos |
| `ONEDROP_ADDR` | `:8080` | Dirección de escucha |
| `ONEDROP_BASE_URL` | `http://localhost:8080` | URL pública de los enlaces |
| `ONEDROP_DATA` | `data` | Directorio de datos (SQLite + blobs) |
| `ONEDROP_DB` | `$ONEDROP_DATA/onedrop.db` | Ruta de SQLite |
| `ONEDROP_PART_SIZE` | `32MiB` | Tamaño de trozo |
| `ONEDROP_MAX_SIZE` | `10GiB` | Tamaño máximo por archivo |
| `ONEDROP_TTL` | `24h` | Caducidad por defecto |
| `ONEDROP_MAX_TTL` | `168h` | Caducidad máxima aceptada |
| `ONEDROP_STORAGE` | `local` | `local` o `s3` |
| `ONEDROP_S3_ENDPOINT` | — | ej: `http://garage:3900` |
| `ONEDROP_S3_BUCKET` | — | bucket donde se guardan los objetos |
| `ONEDROP_S3_ACCESS_KEY` | — | access key |
| `ONEDROP_S3_SECRET_KEY` | — | secret key |
| `ONEDROP_S3_REGION` | `garage` | región (Garage ignora el valor) |
| `ONEDROP_S3_PATH_STYLE` | `true` | path-style; necesario en Garage/MinIO |

## Almacenamiento en Garage

Con `ONEDROP_STORAGE=s3` los archivos van al bucket y el volumen de Docker solo
guarda SQLite (unos KB). En un Garage de la misma red de Docker:

```bash
garage bucket create onedrop
garage key create onedrop-app
garage bucket allow --read --write onedrop --key <id-de-la-key>
```

Y en el entorno:

```env
ONEDROP_STORAGE=s3
ONEDROP_S3_ENDPOINT=http://garage:3900
ONEDROP_S3_BUCKET=onedrop
ONEDROP_S3_ACCESS_KEY=...
ONEDROP_S3_SECRET_KEY=...
```

Cada subida usa multipart real: los trozos son partes de S3 y el
`CompleteMultipartUpload` se hace con los ETag que devuelve `ListParts`. Si el
proceso se reinicia a mitad, la subida se recupera listando los multipart en
curso. El barrido aborta los multipart huérfanos al borrar un envío caducado.

## Cliente

```bash
export ONEDROP_SERVER="https://drop.midominio"
export ONEDROP_TOKEN="el-mismo-token"

onedrop send informe.zip                 # → imprime la URL
onedrop send backup.tar.zst --expires 6h
onedrop send video.mp4 --expires 2h --max-downloads 3

onedrop get https://drop.midominio/s/AbC123 -o ~/Descargas
```

El progreso va a `stderr` y la URL/ruta del archivo a `stdout`, así que se puede
usar en scripts:

```bash
URL=$(onedrop send backup.tar.zst --expires 1h) && echo "$URL" | xclip
```

## API

```
POST   /api/shipments                    {filename,size,expires_in,max_downloads}
PUT    /api/shipments/{id}/parts/{n}     bytes crudos del trozo
POST   /api/shipments/{id}/complete
DELETE /api/shipments/{id}               cancelar
GET    /s/{token}                        página de descarga
POST   /d/{token}                        descarga y destruye
GET    /healthz
```

Todas las rutas `/api/*` aceptan el token en `Authorization: Bearer <token>` o
en `X-Api-Token: <token>`. La segunda existe para convivir con el basic auth de
un proxy: el navegador reserva `Authorization` para sus propias credenciales.

`GET /qr?d=<url>` devuelve el PNG del código QR de un enlace.

## Basic auth del proxy (opcional)

El `docker-compose.yml` trae el middleware declarado, pero **no aplicado**:

```yaml
- traefik.http.middlewares.onedrop-auth.basicauth.users=${ONEDROP_BASIC_AUTH:-}
```

Para activarlo:

```bash
htpasswd -nbB usuario 'clave'        # usuario:$2y$05$...
```

1. En Dokploy, variable `ONEDROP_BASIC_AUTH` con el resultado **entre comillas
   simples** (`ONEDROP_BASIC_AUTH='usuario:$2y$05$...'`). Sin las comillas,
   Compose interpreta `$2y$05` como interpolación y te deja el hash truncado.
2. En el dominio, campo *Middlewares*: `onedrop-auth@docker`.
3. Redeploy.

Si el CLI tiene que atravesar ese basic auth, exporta
`ONEDROP_BASIC_AUTH="usuario:clave"` (en claro, no el hash).

Ojo: el middleware protege **todo el host**, incluidos `/s/` y `/d/`. Quien
reciba un enlace también necesitará esas credenciales. Si quieres compartir
fuera del equipo, no lo actives o habrá que separar los routers.

## Despliegue

Con Docker:

```bash
cp .env.example .env   # define ONEDROP_TOKEN y ONEDROP_BASE_URL
docker compose up -d --build
```

En Dokploy: crea la aplicación desde el repositorio, monta un volumen en `/data`,
define `ONEDROP_TOKEN` y `ONEDROP_BASE_URL`, y publica el puerto 8080. No
necesita nada más: un contenedor, un volumen y un dominio.

> Si el dominio pasa por Cloudflare, cada petición está limitada a 100 MB (plan
> Free/Pro). Por eso la subida va por trozos: no hay que desactivar el proxy ni
> exponer nada extra.

## Diseño (por qué así)

- **Sin cifrado en cliente.** El servidor ve los archivos. Para secretos está
  ots; aquí se gana simplicidad y streaming sin cargar nada en memoria.
- **Multipart desde el día uno.** Es lo que hace que el límite de Cloudflare sea
  irrelevante y lo que permitirá reanudar y paralelizar más adelante.
- **Descarga a través de la app, no por URL prefirmada.** Es la única forma de
  contar y borrar de manera atómica. Cuando Garage entre, el modo directo será
  una opción de configuración.
- **Contraseña de un solo uso ≠ cifrado.** Destruir el enlace es la garantía;
  no hay promesa de que el receptor no pueda volver a subirlo.

## Siguiente

1. Reanudación de subidas (`GET /api/shipments/{id}` con trozos recibidos).
2. `onedrop ls` / `onedrop rm` para gestionar envíos propios.
3. Modo `direct` con URLs prefirmadas para no pasar los bytes por la app.
4. Cuotas por usuario y limpieza automática de envíos viejos en el bucket.

## Licencia

MIT.
