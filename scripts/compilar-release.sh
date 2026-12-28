#!/usr/bin/env bash
# Compila los binarios de una versión, escribe las sumas SHA-256 y actualiza el
# paquete npm. No publica, no etiqueta y no sube nada.
#
# La compilación es reproducible: con la misma versión de Go, cualquiera obtiene
# las mismas sumas (-trimpath y sin datos de git).
set -euo pipefail

VERSION="${1:-}"
if [[ ! "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "uso: scripts/compilar-release.sh X.Y.Z" >&2
  exit 2
fi

cd "$(dirname "$0")/.."
DIST=dist
rm -rf "$DIST"
mkdir -p "$DIST"

# plataforma GOOS/GOARCH y nombre del binario que espera el paquete npm
OBJETIVOS=(
  "linux amd64 onedrop_linux_amd64"
  "linux arm64 onedrop_linux_arm64"
  "darwin amd64 onedrop_darwin_amd64"
  "darwin arm64 onedrop_darwin_arm64"
  "windows amd64 onedrop_windows_amd64.exe"
)

for objetivo in "${OBJETIVOS[@]}"; do
  read -r goos goarch nombre <<<"$objetivo"
  echo "compilando $nombre"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath -buildvcs=false \
    -ldflags "-s -w -X main.version=$VERSION" -o "$DIST/$nombre" .
done

if command -v sha256sum >/dev/null 2>&1; then
  SHA=(sha256sum)
else
  SHA=(shasum -a 256)
fi

(
  cd "$DIST"
  "${SHA[@]}" onedrop_* > SHA256SUMS
)

# checksums.json: nombre de binario -> SHA-256, lo lee npm/bin/onedrop.js
{
  echo "{"
  primero=1
  while read -r suma nombre; do
    [[ $primero -eq 1 ]] || echo ","
    printf '  "%s": "%s"' "$nombre" "$suma"
    primero=0
  done < "$DIST/SHA256SUMS"
  echo
  echo "}"
} > npm/checksums.json

node -e '
  const fs = require("fs");
  const f = "npm/package.json";
  const p = JSON.parse(fs.readFileSync(f, "utf8"));
  p.version = process.argv[1];
  fs.writeFileSync(f, JSON.stringify(p, null, 2) + "\n");
' "$VERSION"

echo "listo: $DIST/ con $VERSION (sin publicar ni etiquetar)"
