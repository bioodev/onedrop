# Arquitectura

## Componentes

```
                        ┌──────────────────────────────┐
   navegador / CLI ────►│  onedrop (binario Go)        │
                        │  · HTTP + UI embebida        │
                        │  · SQLite (metadatos)        │
                        │  · cliente S3 (opcional)     │
                        └───────┬──────────────┬───────┘
                                │              │
                     metadatos  │              │  objetos
                                ▼              ▼
                         onedrop.db      disco local o bucket S3
```

Es el modo servidor (`serve`). El modo `share` se describe más abajo.

Un solo proceso. No hay worker, ni cola, ni caché externa: el barrido corre
dentro del mismo binario cada cinco minutos.

## Modelo de datos

```sql
shipments(
  id            TEXT PRIMARY KEY,   -- hex aleatorio
  token_hash    BLOB NOT NULL,      -- sha256 del token del enlace
  storage_key   TEXT NOT NULL,      -- objects/<id>
  filename      TEXT NOT NULL,
  content_type  TEXT NOT NULL,
  size_bytes    INTEGER NOT NULL,
  part_size     INTEGER NOT NULL,
  created_at    INTEGER NOT NULL,
  expires_at    INTEGER NOT NULL,
  max_downloads INTEGER NOT NULL,
  downloads     INTEGER NOT NULL,
  state         TEXT NOT NULL,      -- pending | ready | consumed | deleted
  consumed_at   INTEGER
)

parts(shipment_id, n, bytes, PRIMARY KEY (shipment_id, n))
```

- El **token no se guarda**: solo su SHA-256. Una copia de la base de datos no
  entrega enlaces utilizables.
- `parts` permite verificar que están todos los trozos antes de publicar.
- `state` distingue un envío en construcción (`pending`), listo (`ready`), en
  proceso de borrado (`consumed`) y ya borrado (`deleted`).

## Flujos

### Subida

1. `POST /api/shipments` valida tamaño, caducidad y nombre; crea la fila en
   `pending` y responde `id`, `token`, `part_size` y número de trozos.
2. El cliente parte el archivo y hace `PUT` de cada trozo. El servidor lo
   escribe en el offset correspondiente (local) o como `UploadPart` (S3).
3. `POST /api/shipments/{id}/complete` comprueba que están todos los trozos,
   cierra el objeto y pasa la fila a `ready`.

### Descarga

1. `GET /s/{token}` muestra la página. No consume nada.
2. `POST /d/{token}` ejecuta un `UPDATE ... RETURNING` que incrementa
   `downloads` **solo si** el envío está listo, no ha caducado y quedan
   descargas; con la última pasa a `consumed`. Si no afecta filas, 410.
3. Se hace streaming del objeto. Si era la última descarga permitida, al
   terminar se borra el blob y se deja la fila en `deleted` (lápida) para
   responder 410 en reintentos.
4. El barrido purga las lápidas al día siguiente.

### Barrido

Cada cinco minutos, y una vez al arrancar:

- borra blobs de envíos `consumed` (descargas interrumpidas),
- borra envíos caducados en `pending` o `ready`,
- purga lápidas antiguas,
- en S3, aborta los multipart huérfanos al borrar la clave.

### `share`: enviar sin servidor

```
quien recibe ──HTTPS──▶ Cloudflare ──túnel──▶ cloudflared ──▶ onedrop (127.0.0.1) ──▶ tu archivo
```

1. Crea una base SQLite temporal y registra el envío ya listo, sin subida por
   trozos.
2. Escucha en un puerto libre de `127.0.0.1` y arranca `cloudflared` con un túnel
   rápido. Usa una configuración vacía propia para no chocar con la del usuario.
3. Espera a que el nombre del túnel exista y recién entonces muestra el enlace, el
   QR y la imagen del QR.
4. Termina al agotarse las descargas, al caducar, si cae el túnel o al cancelar.
   Cierra el túnel y borra los temporales y la imagen.

`cloudflared` se busca en el `PATH` y en la caché del usuario. Si falta, se
descarga con permiso, en una versión fija y con su SHA-256 verificado antes de
ejecutarlo.

## Decisiones

**`share` no copia ni borra el original.** Un almacén de solo lectura
(`internal/blob/original.go`) sirve el archivo desde donde está. Lo que muere es el
enlace.

**Por el túnel solo salen la página y la descarga.** `HandlerCompartir` no
registra la API, la portada ni `/qr`.

**El enlace se muestra cuando ya resuelve.** Se pregunta a los servidores de
nombres autoritativos y no al DNS del sistema, que guardaría el «no existe» y haría
fallar el enlace durante un minuto.

**Las descargas en curso no se cortan.** Al caducar no entran nuevas, pero las
empezadas terminan. Solo cancelar las interrumpe.

**`npx` no compila nada.** El paquete npm descarga el binario de la versión y
comprueba su suma, que viaja dentro del paquete. La compilación es reproducible.

**Multipart desde el primer día.** El archivo no atraviesa la aplicación como un
único cuerpo: se sube por trozos. Eso hace irrelevante el límite de 100 MB por
petición de Cloudflare, permite subir archivos de varios GB por un túnel y deja
la puerta abierta a reanudar y paralelizar.

**Descarga a través de la app.** Una URL prefirmada de S3 no se puede consumir
una sola vez: es un bearer válido hasta que caduca. Para garantizar el borrado
al primer uso, la app sirve los bytes y borra después. El coste es ancho de
banda del servidor.

**`POST /d/<token>` y no `GET`.** Los clientes de mensajería y los crawlers
hacen `GET` de los enlaces para generar previews. Si la descarga fuera `GET`, el
primer preview destruiría el archivo.

**Sin cifrado en cliente.** El servidor ve los archivos. Se gana simplicidad,
streaming sin cargar nada en memoria y compatibilidad con el troceado. Para
contenido sensible hay herramientas específicas.

**Token en `X-Api-Token`.** El basic auth de un proxy consume la cabecera
`Authorization`; un `Bearer` propio en la misma cabecera es incompatible. Por eso
la API acepta el token en una cabecera aparte.

**SQLite en vez de PostgreSQL.** El servicio es de un solo nodo y de baja
concurrencia. Una conexión, WAL y listo.

## Límites conocidos

- Un archivo por envío.
- `share` depende de los túneles rápidos de Cloudflare, sin garantía de
  disponibilidad, y de que el equipo siga encendido. Cloudflare puede ver el tráfico.
- `share` se ha probado en Linux; en macOS y Windows solo se comprobó que compila.
- 10.000 trozos como máximo (S3). Con 32 MiB son ~320 GiB.
- Sin reanudación: si se corta una subida, se vuelve a enviar.
- Sin cuotas por usuario: el único control es el token compartido.
- El borrado en S3 es lógico hasta que el recolector de basura del almacén
  libera los bloques. Para destrucción garantizada haría falta cifrado propio.

## Lo que vendría después

1. Reanudación (`GET /api/shipments/{id}` con los trozos recibidos).
2. `onedrop ls` / `onedrop rm` para gestionar envíos propios.
3. Modo directo con URLs prefirmadas para no pasar los bytes por la app.
4. Cuotas y expiración automática en el bucket.
