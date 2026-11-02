#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
export PATH="$HOME/.local/go/bin:$PATH"

WORK=/tmp/opencode/onedrop-smoke
rm -rf "$WORK"; mkdir -p "$WORK"

export ONEDROP_TOKEN=test-token
export ONEDROP_ADDR=:18080
export ONEDROP_BASE_URL=http://localhost:18080
export ONEDROP_DATA="$WORK/data"
export ONEDROP_PART_SIZE=1MiB

./bin/onedrop serve > "$WORK/serve.log" 2>&1 &
PID=$!
trap 'kill $PID 2>/dev/null || true' EXIT

for _ in $(seq 1 40); do
  curl -fsS http://localhost:18080/healthz >/dev/null 2>&1 && break
  sleep 0.1
done

head -c 3500000 /dev/urandom > "$WORK/prueba.bin"
BEFORE=$(sha256sum "$WORK/prueba.bin" | cut -d' ' -f1)

echo "--- send ---"
URL=$(ONEDROP_SERVER=http://localhost:18080 ./bin/onedrop send "$WORK/prueba.bin" --expires 1h)
echo "url: $URL"

echo "--- pagina ---"
curl -s -o "$WORK/page.html" -w "http=%{http_code}\n" "$URL"
grep -o '<h1>[^<]*</h1>' "$WORK/page.html" | head -1
grep -c 'Descargar y borrar' "$WORK/page.html"

echo "--- blobs antes ---"
find "$WORK/data/blobs" -type f -printf '%f %s\n'

echo "--- get ---"
OUT=$(ONEDROP_SERVER=http://localhost:18080 ./bin/onedrop get "$URL" -o "$WORK/out")
echo "guardado: $OUT"
AFTER=$(sha256sum "$OUT" | cut -d' ' -f1)
[ "$BEFORE" = "$AFTER" ] && echo "sha256 ok" || { echo "SHA DISTINTO"; exit 1; }

echo "--- segundo get (debe fallar) ---"
if ONEDROP_SERVER=http://localhost:18080 ./bin/onedrop get "$URL" -o "$WORK/out2"; then
  echo "ERROR: se descargo dos veces"; exit 1
else
  echo "ok: ya no disponible"
fi

echo "--- pagina tras consumo ---"
curl -s -o /dev/null -w "http=%{http_code}\n" "$URL"

echo "--- blobs despues ---"
find "$WORK/data/blobs" -type f -printf '%f %s\n' | wc -l

echo "--- token invalido ---"
curl -s -o /dev/null -w "http=%{http_code}\n" -X POST http://localhost:18080/api/shipments -d '{"filename":"a","size":10}'

echo "--- log ---"
tail -5 "$WORK/serve.log"
