# Operación

## Día a día

```bash
# ver el estado
docker compose ps
docker logs -f --tail 100 <contenedor>

# salud
curl -s https://drop.example.com/healthz
```

Los envíos se borran solos. No hay tareas programadas del sistema operativo: el
barrido corre dentro del proceso cada cinco minutos.

## Respaldos

Solo hay dos cosas que respaldar, y una suele ser prescindible:

| Qué | Dónde | ¿Hace falta? |
| --- | --- | --- |
| Metadatos | `onedrop.db` en el volumen `/data` | Sí, aunque solo guarda envíos vivos |
| Objetos | volumen local o bucket S3 | No: son efímeros por diseño |

Con SQLite en WAL, copiar el archivo en caliente puede dejarlo inconsistente. Lo
correcto:

```bash
sqlite3 /data/onedrop.db ".backup '/tmp/onedrop-$(date +%F).db'"
```

O detener el contenedor, copiar y arrancar.

En S3 no hay nada que respaldar: el bucket solo contiene archivos que caducan.

## Rotar el token de API

El token es el único control para crear envíos.

```bash
NEW=$(openssl rand -base64 32)
# actualizar ONEDROP_TOKEN en el entorno del servicio y redesplegar
# actualizar también el cliente:
sed -i "s/^export ONEDROP_TOKEN=.*/export ONEDROP_TOKEN=$NEW/" ~/.config/onedrop/env
```

Los enlaces ya emitidos siguen funcionando: el token de descarga es distinto.

## Rotar el basic auth

```bash
htpasswd -nbB usuario 'nueva-clave'
```

Actualiza `ONEDROP_BASIC_AUTH` (con comillas simples y `$` simples) y la
referencia del middleware en el dominio, si no estaba ya. Después actualiza
`ONEDROP_BASIC_AUTH="usuario:clave"` en el cliente.

## Capacidad

- `ONEDROP_MAX_SIZE` limita por archivo, no el total. Con un volumen de 20 GB y
  archivos de 4 GB, dos envíos simultáneos lo llenan.
- El barrido libera caducados cada cinco minutos; aun así, un envío grande que
  nadie descarga ocupa disco hasta su TTL.
- Con Garage, el límite es el clúster, no el VPS.
- Señales de que se llenó: `500` al guardar un trozo, o `no space left on device`
  en los logs.

## Actualizar

1. `git push` al repositorio.
2. Deploy desde Dokploy (o `docker compose up -d --build`).
3. El volumen se conserva; los envíos en curso que estuvieran subiéndose se
   pierden (no hay reanudación todavía).

## Publicar una versión

1. Partir de `main` limpio y con las pruebas en verde.
2. `make release VERSION=X.Y.Z`: compila en `dist/` y actualiza `npm/` (versión y
   sumas). Confirmar esos cambios en `main`.
3. Etiquetar `vX.Y.Z` y subir la etiqueta.
4. Crear la versión en GitHub con los archivos de `dist/`, incluido `SHA256SUMS`.
   **Antes que npm:** el paquete descarga de ahí.
5. `npm publish ./npm --access public`, con confirmación en dos pasos. Un número de
   versión no se puede reutilizar.
6. Esperar unos minutos y probar `npx onedrop@latest version` desde otra carpeta.

Si se vuelve a compilar después de publicar, las sumas deben salir iguales. Si
cambian, no sustituir los binarios: publicar una versión nueva.

## Diagnóstico

```bash
# ¿está escuchando?
curl -s localhost:8080/healthz

# ¿qué almacenamiento usa?
docker logs <contenedor> | head -3
# msg=almacenamiento tipo=s3 ; msg="s3 conectado" endpoint=... bucket=...

# ¿queda basura?
docker exec <contenedor> sh -c 'ls -la /data/blobs/objects | head'
```

En S3, comprobar objetos y espacio:

```bash
garage stats | grep -iE "objects|size"
```

### Un enlace no funciona

- `404`: el token no existe (o la fila ya se purgó).
- `410`: ya se descargó, caducó o se agotaron las descargas. Es el comportamiento
  correcto.
- `500` al descargar: el objeto no está en el almacén. Revisa los logs del
  servidor y, en S3, que el bucket tenga el objeto.

### El envío se sube pero no aparece

Suele ser `complete` sin todos los trozos: el servidor responde `409` con
«faltan trozos». El cliente lo muestra y no publica el enlace.

### Problemas con `share`

- «El túnel no abrió»: la red bloquea a Cloudflare o el servicio no está
  disponible. Reintentar o probar desde otra red.
- «Se interrumpieron…»: la descarga se cortó y el enlace quedó usado. Hay que
  compartir de nuevo.
- «--qr: … ya existe»: no se sobrescriben archivos. Elegir otro nombre.
- Queda un `onedrop-qr.png`: el proceso terminó a la fuerza. Se puede borrar.

## Registro

Cada petición deja una línea con método, ruta, estado, duración y bytes. Las
rutas con token se enmascaran (`/s/***`), así que los enlaces no acaban en los
logs. Aun así, si el proxy delante registra la URL completa, revisa su
configuración.
