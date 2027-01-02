---
name: onedrop
description: Envío de archivos autoalojado con enlaces que se destruyen al descargarlos.
colors:
  primary: "#0B2530"
  secondary: "#4A636C"
  tertiary: "#0B7285"
  neutral: "#E9F0F1"
  surface: "#FFFFFF"
  line: "#C9D8DB"
  warning: "#B23C17"
  primary-on-dark: "#E4F0F1"
  secondary-on-dark: "#93ADB4"
  tertiary-on-dark: "#5AD1CF"
  neutral-dark: "#06171D"
  surface-dark: "#0B242D"
  line-dark: "#1C3D48"
  warning-on-dark: "#FF9D76"
typography:
  wordmark:
    fontFamily: URW Gothic
    fontSize: 40px
    fontWeight: 600
  h1:
    fontFamily: ui-rounded, SF Pro Rounded, system-ui
    fontSize: 22px
    fontWeight: 700
  body:
    fontFamily: system-ui
    fontSize: 16px
    fontWeight: 400
    lineHeight: 1.55
  code:
    fontFamily: ui-monospace, SFMono-Regular, Menlo, monospace
    fontSize: 14px
    fontWeight: 400
rounded:
  sm: 10px
  md: 12px
  lg: 20px
components:
  page:
    backgroundColor: "{colors.neutral}"
    textColor: "{colors.primary}"
  panel:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.secondary}"
    rounded: "{rounded.lg}"
  button-primary:
    backgroundColor: "{colors.tertiary}"
    textColor: "{colors.surface}"
    rounded: "{rounded.md}"
  input:
    backgroundColor: "{colors.neutral}"
    textColor: "{colors.primary}"
    rounded: "{rounded.sm}"
  divider:
    backgroundColor: "{colors.line}"
  warning:
    textColor: "{colors.warning}"
  page-dark:
    backgroundColor: "{colors.neutral-dark}"
    textColor: "{colors.primary-on-dark}"
  panel-dark:
    backgroundColor: "{colors.surface-dark}"
    textColor: "{colors.secondary-on-dark}"
  button-primary-dark:
    backgroundColor: "{colors.tertiary-on-dark}"
    textColor: "{colors.neutral-dark}"
  divider-dark:
    backgroundColor: "{colors.line-dark}"
  warning-dark:
    textColor: "{colors.warning-on-dark}"
---

# Identidad de onedrop

## Overview

*one* + *drop*: una gota con un «1». El enlace sirve una vez y desaparece, como una gota al caer.

- **Eslogan:** Un enlace. Una descarga. Nada más.
- **Para quién:** quien autoaloja y quiere mandar un archivo grande sin dejarlo publicado.
- **Tono:** corto, directo y en español. Dice lo que pasa, también lo que no protege.

## Colors

Un solo acento, el agua (`tertiary`). El naranja (`warning`) es solo para advertencias, nunca decoración.
Claro y oscuro siguen `prefers-color-scheme`; las plantillas web (`internal/api/templates/`) usan estos
valores como variables CSS.

## Typography

- **Marca:** URW Gothic Demi, geométrica y redonda como la gota. En los SVG va convertida a trazos, así
  que no hay que instalarla ni distribuirla. El eslogan del banner usa URW Gothic Book.
- **Interfaz:** fuentes del sistema (`ui-rounded` en títulos). El servicio es autoalojado y no carga
  fuentes ni recursos externos.

## Layout

Una sola columna centrada, de 30rem como máximo, con un panel.

## Shapes

Esquinas redondeadas (10, 12 y 20 px) que acompañan la curva de la gota.

## Components

Iconos: no se usa ninguna librería en la interfaz. Si hiciera falta, [Phosphor](https://phosphoricons.com) (MIT).

## Logo

| Archivo | Uso |
|---|---|
| `assets/logo.svg` | Símbolo y nombre sobre fondo claro |
| `assets/logo-dark.svg` | Símbolo y nombre sobre fondo oscuro |
| `assets/logo-mark.svg` | Símbolo solo, en color |
| `marca/logo.svg` | Símbolo en `currentColor`, para incrustar |
| `marca/banner.svg` | Cabecera del README, con fondo propio |

El «1» es un hueco (`fill-rule="evenodd"`): toma el color del fondo. La onda del banner es un adorno de
esa pieza; no forma parte del logo.

## Do's and Don'ts

- Deja alrededor del símbolo al menos un cuarto de su ancho.
- No lo rotes, no lo rellenes con degradados ni pongas el «1» en otro color.
- No uses el emoji 💧 en lugar del logo donde se pueda usar el SVG.
