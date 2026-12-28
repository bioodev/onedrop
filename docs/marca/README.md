# Marca de onedrop

**Idea:** *one* + *drop*. Una gota con un «1» recortado: el enlace se destruye al descargarlo, y la gota cae y se desvanece cuando eso pasa.

## Archivos

| Archivo | Uso |
|---|---|
| `logo.svg` | Logo cuadrado 64×64. El «1» es transparente (máscara) y el color es `currentColor`. |
| `banner.svg` | Cabecera de 1280×320 para el README. Sin fuentes externas: usa la pila del sistema. |

## Paleta

| Token | Claro | Oscuro | Uso |
|---|---|---|---|
| Fondo | `#e9f0f1` | `#06171d` | Página |
| Panel | `#ffffff` | `#0b242d` | Tarjetas |
| Texto | `#0b2530` | `#e4f0f1` | Texto principal |
| Agua | `#0b7285` | `#5ad1cf` | Acento único: botones, logo, foco |
| Aviso | `#b23c17` | `#ff9d76` | Solo advertencias |

Las plantillas web (`internal/api/templates/`) usan estos mismos valores como variables CSS y siguen `prefers-color-scheme`.

## Tipografía

Títulos y marca: `ui-rounded`, `SF Pro Rounded`, `system-ui`. Sin fuentes ni recursos externos: el servicio es autoalojado.
