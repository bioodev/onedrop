# Despliegue

Tres escenarios: local, Docker Compose en un servidor y Dokploy. El servicio es
un contenedor que escucha en `8080` y necesita un volumen para SQLite.

## Requisitos

- Un dominio con HTTPS terminado por un proxy (Traefik, Caddy, nginx o
  Cloudflare).
- Almacenamiento: un volumen local o un bucket compatible con S3.
- `ONEDROP_TOKEN` y `ONEDROP_BASE_URL` como mínimo.

## Local

```bash
export ONEDROP_TOKEN=$(openssl rand -base64 32)
export ONEDROP_BASE_URL=http://localhost:8080
go run . serve
```

## Docker Compose

```bash
cp .env.example .env
# edita ONEDROP_TOKEN y ONEDROP_BASE_URL
docker compose up -d --build
```

El `docker-compose.yml` no publica puertos: asume un proxy delante que entra por
la red de Docker. Si quieres exponerlo directamente, añade:

```yaml
    ports:
      - "8080:8080"
```

## Dokploy (Compose)

1. **Crear servicio** → tipo *Compose*.
2. **Repositorio**: el repo de onedrop, rama `main`, *Compose Path*
   `docker-compose.yml`.
3. **Environment**:

   ```env
   ONEDROP_TOKEN=<openssl rand -base64 32>
   ONEDROP_BASE_URL=https://drop.example.com
   ONEDROP_TTL=24h
   ONEDROP_MAX_SIZE=4GiB
   ONEDROP_PART_SIZE=32MiB
   ```

4. **Dominio**: host `drop.example.com`, *Service Name* `onedrop` (debe coincidir
   con la clave del compose), puerto `8080`, HTTPS **desactivado** si Cloudflare
   termina el TLS.
5. **Deploy**.

Dokploy inyecta los labels de Traefik y conecta el servicio a `dokploy-network`
al añadir el dominio. No hay que tocar el compose para eso.

### Volumen

El compose ya declara `onedrop-data:/data`. Con almacenamiento S3 el volumen solo
guarda SQLite (unos KB), pero sigue siendo obligatorio: sin él, cada redeploy
borra la base de datos.

## Cloudflare

Si el dominio pasa por Cloudflare:

- El **límite de 100 MB por petición** (plan Free/Pro) no afecta porque la subida
  va en trozos de 32 MiB. No hay que desactivar el proxy.
- Si el origen es un **túnel** (`cloudflared`), no hay forma de saltarse el proxy:
  no lo intentes, el diseño no lo necesita.
- El **timeout de 125 s** aplica a la espera de respuesta, no a la descarga
  completa. Como se sirve en streaming desde el primer byte, no estorba.
- El certificado lo pone Cloudflare: en Dokploy deja HTTPS desactivado y Traefik
  escuchando en el entrypoint `web`.

## Garage como almacenamiento

Con Garage en la misma red de Docker:

```bash
garage bucket create onedrop
garage key create onedrop-app
garage bucket allow --read --write onedrop --key <id-de-la-key>
```

> `garage key info` **redacta el secreto** en las versiones recientes. Copia el
> secret en el momento de crear la clave o tendrás que recrearla.

Y en el entorno de la aplicación:

```env
ONEDROP_STORAGE=s3
ONEDROP_S3_ENDPOINT=http://garage:3900
ONEDROP_S3_BUCKET=onedrop
ONEDROP_S3_ACCESS_KEY=...
ONEDROP_S3_SECRET_KEY=...
ONEDROP_S3_REGION=garage
ONEDROP_S3_PATH_STYLE=true
```

`garage` es el alias del servicio dentro de `dokploy-network`; no hace falta
pasar por Cloudflare para hablar con el bucket.

Al arrancar, la aplicación hace `HeadBucket`: si el endpoint, las credenciales o
el bucket no sirven, falla en el acto con un mensaje claro en lugar de aceptar
subidas que luego no se pueden completar.

## Verificación

```bash
curl -s https://drop.example.com/healthz
# {"status":"ok"}
```

Y un envío real:

```bash
export ONEDROP_SERVER=https://drop.example.com ONEDROP_TOKEN=<token>
onedrop send README.md --expires 1h
onedrop get <url> -o /tmp
```

## Basic auth del proxy

La instalación de referencia **usa el basic auth de Traefik** delante de
onedrop: protege todo el sitio, incluidos los enlaces de descarga, así que quien
recibe un enlace también necesita el usuario y la clave.

El compose declara el middleware, pero **no lo aplica**:

```yaml
- traefik.http.middlewares.onedrop-auth.basicauth.users=${ONEDROP_BASIC_AUTH:-}
```

Para activarlo hacen falta **las dos cosas**:

1. `ONEDROP_BASIC_AUTH` con el hash. Este comando pide la clave sin mostrarla ni
   dejarla en el historial, y escribe la línea completa:

   ```bash
   read -rsp 'Clave: ' P; echo
   printf "ONEDROP_BASIC_AUTH='%s'\n" "$(printf %s "$P" | docker run --rm -i httpd:2-alpine htpasswd -niB USUARIO | tr -d '\r\n')"
   unset P
   ```

   La línea va **completa, entre comillas simples y con un solo `$`**. El `$$` es
   el escape del YAML; en una variable de entorno no se colapsa. En Dokploy,
   pulsa **Save** antes de **Deploy**.

2. En el dominio de Dokploy, campo *Middlewares*: `onedrop-auth@docker`.

Para comprobar qué recibe Traefik sin mostrar el hash, en el servidor:

```bash
docker inspect -f '{{index .Config.Labels "traefik.http.middlewares.onedrop-auth.basicauth.users"}}' $(docker ps -qf name=onedrop) \
| awk -F: '{print "largo_hash="length($2), "signos_dolar="gsub(/\$/,"$",$2)}'
```

Con bcrypt debe dar `largo_hash=60` y `signos_dolar=3`. Otro largo indica que se
copió incompleto o con caracteres de más.

Declarar el middleware sin engancharlo al router es el fallo más común: el
servicio responde 200 sin credenciales y parece que «no funciona el basic auth».

Si el CLI tiene que atravesarlo, exporta la clave en claro:
`ONEDROP_BASIC_AUTH="usuario:clave"`.

## Problemas frecuentes

| Síntoma | Causa probable |
| --- | --- |
| 404 con el dominio correcto | El *Service Name* del dominio no coincide con el servicio del compose, o el router aún no recargó |
| 200 sin pedir credenciales | El middleware está declarado pero no enganchado al router |
| 401 siempre, aunque la clave sea correcta | Hash con `$$`, incompleto o con comillas dentro del valor; o falta **Save** antes de **Deploy** |
| 413 al subir | `ONEDROP_PART_SIZE` por encima del límite del proxy |
| 524 al subir | Trozo demasiado grande para el ancho de banda; baja `ONEDROP_PART_SIZE` |
| Los datos desaparecen tras un deploy | Falta el volumen en `/data` |
| `bucket no accesible` al arrancar | Endpoint, credenciales o bucket incorrectos; revisa también el nombre del servicio de Garage |
