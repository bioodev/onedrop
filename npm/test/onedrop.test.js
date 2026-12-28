'use strict';

const { test } = require('node:test');
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');

const cli = require('../bin/onedrop.js');

const NOMBRE = 'onedrop_linux_amd64';

// servidor local que sirve contenido bajo el nombre del binario y cuenta peticiones.
function servidor(contenido) {
  let hits = 0;
  const s = http.createServer((req, res) => {
    hits++;
    if (req.url !== '/' + NOMBRE) {
      res.statusCode = 404;
      return res.end();
    }
    res.end(contenido);
  });
  return new Promise((resolver) => {
    s.listen(0, '127.0.0.1', () => {
      resolver({
        base: `http://127.0.0.1:${s.address().port}/`,
        hits: () => hits,
        cerrar: () => new Promise((r) => {
          s.closeAllConnections();
          s.close(r);
        }),
      });
    });
  });
}

function sha(contenido) {
  return crypto.createHash('sha256').update(contenido).digest('hex');
}

function dirTemporal() {
  return fs.mkdtempSync(path.join(os.tmpdir(), 'onedrop-npm-'));
}

const SCRIPT = '#!/bin/sh\nexit 0\n';

test('descarga, verifica y ejecuta el binario', { skip: process.platform === 'win32' }, async () => {
  const srv = await servidor(SCRIPT);
  const cache = dirTemporal();
  try {
    const ruta = await cli.asegurarBinario({
      nombre: NOMBRE, base: srv.base, sums: { [NOMBRE]: sha(SCRIPT) }, dirCache: cache,
    });
    assert.equal(srv.hits(), 1);
    assert.equal(fs.readFileSync(ruta, 'utf8'), SCRIPT);
    assert.equal(await cli.ejecutar(ruta, []), 0);
  } finally {
    await srv.cerrar();
    fs.rmSync(cache, { recursive: true, force: true });
  }
});

test('una suma incorrecta no deja ningún binario', async () => {
  const srv = await servidor(SCRIPT);
  const cache = dirTemporal();
  try {
    await assert.rejects(
      cli.asegurarBinario({
        nombre: NOMBRE, base: srv.base, sums: { [NOMBRE]: '0'.repeat(64) }, dirCache: cache,
      }),
      /SHA-256/,
    );
    assert.deepEqual(fs.readdirSync(cache), []);
  } finally {
    await srv.cerrar();
    fs.rmSync(cache, { recursive: true, force: true });
  }
});

test('la segunda ejecución usa la caché sin red', { skip: process.platform === 'win32' }, async () => {
  const srv = await servidor(SCRIPT);
  const cache = dirTemporal();
  const opciones = { nombre: NOMBRE, base: srv.base, sums: { [NOMBRE]: sha(SCRIPT) }, dirCache: cache };
  try {
    await cli.asegurarBinario(opciones);
    await srv.cerrar();
    // Sin servidor no puede haber descarga: debe resolver desde la caché.
    const ruta = await cli.asegurarBinario(opciones);
    assert.equal(await cli.ejecutar(ruta, []), 0);
  } finally {
    fs.rmSync(cache, { recursive: true, force: true });
  }
});

test('un binario en caché alterado se vuelve a descargar', { skip: process.platform === 'win32' }, async () => {
  const srv = await servidor(SCRIPT);
  const cache = dirTemporal();
  try {
    fs.writeFileSync(path.join(cache, NOMBRE), 'alterado');
    const ruta = await cli.asegurarBinario({
      nombre: NOMBRE, base: srv.base, sums: { [NOMBRE]: sha(SCRIPT) }, dirCache: cache,
    });
    assert.equal(srv.hits(), 1);
    assert.equal(fs.readFileSync(ruta, 'utf8'), SCRIPT);
  } finally {
    await srv.cerrar();
    fs.rmSync(cache, { recursive: true, force: true });
  }
});

test('propaga el código de salida del binario', { skip: process.platform === 'win32' }, async () => {
  const script = '#!/bin/sh\nexit 7\n';
  const srv = await servidor(script);
  const cache = dirTemporal();
  try {
    const ruta = await cli.asegurarBinario({
      nombre: NOMBRE, base: srv.base, sums: { [NOMBRE]: sha(script) }, dirCache: cache,
    });
    assert.equal(await cli.ejecutar(ruta, []), 7);
  } finally {
    await srv.cerrar();
    fs.rmSync(cache, { recursive: true, force: true });
  }
});

test('sin suma para la plataforma falla con un mensaje claro', async () => {
  const cache = dirTemporal();
  try {
    await assert.rejects(
      cli.asegurarBinario({ nombre: NOMBRE, base: 'http://127.0.0.1:1/', sums: {}, dirCache: cache }),
      /no hay suma/,
    );
  } finally {
    fs.rmSync(cache, { recursive: true, force: true });
  }
});

test('destinoPlataforma traduce sistema y arquitectura', () => {
  assert.deepEqual(cli.destinoPlataforma('linux', 'x64'), { nombre: 'onedrop_linux_amd64', exe: false });
  assert.deepEqual(cli.destinoPlataforma('darwin', 'arm64'), { nombre: 'onedrop_darwin_arm64', exe: false });
  assert.deepEqual(cli.destinoPlataforma('win32', 'x64'), { nombre: 'onedrop_windows_amd64.exe', exe: true });
  assert.throws(() => cli.destinoPlataforma('freebsd', 'x64'), /no soportad/);
});
