# Marca de onedrop

Colores, tipografía y reglas de uso: [`docs/design.md`](../design.md).

| Archivo | Uso |
|---|---|
| `logo.svg` | Símbolo 64×64 en `currentColor`; el «1» es un hueco. |
| `banner.svg` | Cabecera de 1280×320 para el README, con las letras en trazos. |
| `../assets/` | Logo con nombre (claro y oscuro) y símbolo en color. |
| `../tema-trama.json` | Colores y símbolo para generar el diagrama con [Trama](https://github.com/bioodev/trama). |

La imagen del diagrama se regenera desde la carpeta de Trama:

```bash
node cli/trama-render.mjs --trama <repo>/docs/arquitectura.trama --view arquitectura --format png \
  --theme-file <repo>/docs/tema-trama.json
```
