#!/usr/bin/env node
// Graba las peticiones de cada paso del tutorial.
//
// Para cada paso de site/tutorial (o los que se pasan como argumento),
// compila cmd/server (o cmd/mcp si requests.json indica command: mcp),
// arranca el binario con PORT en un puerto libre, ejecuta en orden
// las peticiones de su requests.json y escribe lo que respondió en
// site/src/data/recordings/<paso>.json, que lee el componente
// RequestPlayground.
//
//   node scripts/record.mjs                 # todos los pasos
//   node scripts/record.mjs 05-validacion   # solo uno (o varios)
//   node scripts/record.mjs --check         # no escribe: falla si alguna grabación no está al día
//
// Sin dependencias: Node 22 o superior y Go en el PATH.

import { spawn } from 'node:child_process';
import { mkdtemp, readdir, readFile, rm, writeFile, mkdir } from 'node:fs/promises';
import { existsSync } from 'node:fs';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const siteDir = resolve(here, '..');
const tutorialDir = join(siteDir, 'tutorial');
const recordingsDir = join(siteDir, 'src', 'data', 'recordings');

// Cabeceras de respuesta que cambian en cada corrida o son de la conexión
// (dependen del tamaño de la respuesta y del cliente), no de la app.
const droppedHeaders = new Set(['date', 'x-request-id', 'content-length', 'transfer-encoding', 'connection', 'keep-alive']);
const methods = new Set(['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS']);
const goEnv = { ...process.env, GOWORK: 'off', GOFLAGS: '' };

async function main() {
  const args = process.argv.slice(2);
  const check = args.includes('--check');
  const unknown = args.filter((a) => a.startsWith('-') && a !== '--check');
  if (unknown.length > 0) {
    fail(`opción desconocida: ${unknown.join(' ')}\nuso: node scripts/record.mjs [--check] [paso...]`);
  }
  const all = await steps();
  let wanted = args.filter((a) => !a.startsWith('-'));
  for (const s of wanted) {
    if (!all.includes(s)) fail(`no hay un paso ${s} con requests.json en ${tutorialDir}`);
  }
  if (wanted.length === 0) wanted = all;

  const stale = [];
  for (const step of wanted) {
    const text = render(await record(step));
    const file = join(recordingsDir, `${step}.json`);
    const old = existsSync(file) ? await readFile(file, 'utf8') : null;
    if (check) {
      if (old !== text) {
        stale.push(step);
        console.error(`${step}: la grabación no está al día${old === null ? ' (falta el archivo)' : ''}`);
        if (old !== null) printDiff(old, text);
      } else {
        console.error(`${step}: al día`);
      }
      continue;
    }
    if (old === text) {
      console.error(`${step}: sin cambios`);
    } else {
      await mkdir(recordingsDir, { recursive: true });
      await writeFile(file, text);
      console.error(`${step}: escrito ${file}`);
    }
  }
  if (stale.length > 0) {
    fail(`grabaciones desactualizadas: ${stale.join(', ')}\nvuelve a grabarlas con: node site/scripts/record.mjs ${stale.join(' ')}`);
  }
}

// steps devuelve los pasos con requests.json, en orden.
async function steps() {
  const entries = await readdir(tutorialDir, { withFileTypes: true });
  return entries
    .filter((e) => e.isDirectory() && /^\d\d-/.test(e.name) && existsSync(join(tutorialDir, e.name, 'requests.json')))
    .map((e) => e.name)
    .sort();
}

// record compila y arranca la app del paso, y ejecuta sus peticiones.
async function record(step) {
  const dir = join(tutorialDir, step);
  const spec = JSON.parse(await readFile(join(dir, 'requests.json'), 'utf8'));
  const requests = validate(step, spec);

  const tmp = await mkdtemp(join(tmpdir(), 'netman-record-'));
  const bin = join(tmp, process.platform === 'win32' ? 'app.exe' : 'app');
  let app;
  try {
    console.error(`${step}: compilando`);
    await run('go', ['build', '-o', bin, spec.command === 'mcp' ? './cmd/mcp' : './cmd/server'], { cwd: dir, env: goEnv });
    const port = await freePort();
    app = start(bin, dir, port, spec.env ?? {});
    const base = `http://127.0.0.1:${port}`;
    await ready(base, app);
    const out = [];
    for (const req of requests) {
      out.push(await send(base, req));
    }
    return { step, requests: out };
  } finally {
    if (app) await stop(app);
    await rm(tmp, { recursive: true, force: true });
  }
}

// validate revisa requests.json y devuelve sus peticiones.
function validate(step, spec) {
  const where = `${step}/requests.json`;
  if (!spec || !Array.isArray(spec.requests)) fail(`${where}: falta el arreglo requests`);
  if (spec.env !== undefined && (typeof spec.env !== 'object' || Array.isArray(spec.env))) {
    fail(`${where}: env tiene que ser un objeto`);
  }
  if (spec.command !== undefined && spec.command !== 'mcp') {
    fail(`${where}: command tiene que ser mcp si se especifica`);
  }
  const ids = new Set();
  for (const [i, r] of spec.requests.entries()) {
    const at = `${where}: petición ${i + 1}`;
    if (typeof r.id !== 'string' || !/^[a-z0-9]+(-[a-z0-9]+)*$/.test(r.id)) fail(`${at}: id tiene que ser kebab-case`);
    if (ids.has(r.id)) fail(`${at}: id ${r.id} repetido`);
    ids.add(r.id);
    if (typeof r.label !== 'string' || r.label === '') fail(`${at} (${r.id}): falta label`);
    if (!methods.has(r.method)) fail(`${at} (${r.id}): método ${r.method} desconocido`);
    if (typeof r.path !== 'string' || !r.path.startsWith('/')) fail(`${at} (${r.id}): path tiene que empezar con /`);
    if (r.body !== undefined && typeof r.body !== 'string') fail(`${at} (${r.id}): body es el texto exacto que se manda`);
  }
  return spec.requests;
}

// send ejecuta una petición y la devuelve con su respuesta, en el formato
// de las grabaciones.
async function send(base, req) {
  const headers = req.headers ?? {};
  // El cuerpo va como bytes para que fetch no agregue un Content-Type: se
  // mandan exactamente las cabeceras de requests.json.
  const body = req.body === undefined ? undefined : new TextEncoder().encode(req.body);
  const res = await fetch(base + req.path, { method: req.method, headers, body, redirect: 'manual' });
  const resHeaders = {};
  for (const name of [...res.headers.keys()].sort()) {
    if (!droppedHeaders.has(name)) resHeaders[name] = res.headers.get(name);
  }
  const text = await res.text();
  const out = { id: req.id, label: req.label };
  if (req.description !== undefined) out.description = req.description;
  Object.assign(out, { method: req.method, path: req.path, headers });
  if (req.body !== undefined) out.body = req.body;
  out.response = { status: res.status, statusText: res.statusText, headers: resHeaders, body: text };
  return out;
}

function render(recording) {
  return JSON.stringify(recording, null, 2) + '\n';
}

// start arranca la app y guarda lo que escribe, para mostrarlo si falla.
function start(bin, dir, port, env) {
  const child = spawn(bin, [], {
    cwd: dir,
    env: { ...process.env, ...env, PORT: String(port) },
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  child.log = '';
  child.exited = new Promise((res) => child.on('exit', (code, signal) => res({ code, signal })));
  const keep = (b) => {
    child.log += b.toString();
  };
  child.stdout.on('data', keep);
  child.stderr.on('data', keep);
  return child;
}

// ready espera a que la app responda cualquier cosa.
async function ready(base, app) {
  const deadline = Date.now() + 60_000;
  let exited = null;
  app.exited.then((e) => (exited = e));
  while (Date.now() < deadline) {
    if (exited) fail(`la app terminó antes de responder (${exited.code ?? exited.signal}):\n${app.log}`);
    try {
      const res = await fetch(base + '/', { signal: AbortSignal.timeout(2000) });
      await res.arrayBuffer();
      return;
    } catch {
      await new Promise((r) => setTimeout(r, 100));
    }
  }
  fail(`la app no respondió en 60 s:\n${app.log}`);
}

async function stop(app) {
  if (app.exitCode !== null || app.signalCode !== null) return;
  app.kill('SIGTERM');
  const timer = setTimeout(() => app.kill('SIGKILL'), 15_000);
  await app.exited;
  clearTimeout(timer);
}

function freePort() {
  return new Promise((res, rej) => {
    const srv = createServer();
    srv.unref();
    srv.on('error', rej);
    srv.listen(0, '127.0.0.1', () => {
      const { port } = srv.address();
      srv.close(() => res(port));
    });
  });
}

function run(cmd, args, opts) {
  return new Promise((res, rej) => {
    const child = spawn(cmd, args, { ...opts, stdio: ['ignore', 'inherit', 'pipe'] });
    let err = '';
    child.stderr.on('data', (b) => (err += b.toString()));
    child.on('error', (e) => rej(new Error(`${cmd}: ${e.message}`)));
    child.on('exit', (code) => {
      if (code === 0) res();
      else rej(new Error(`${cmd} ${args.join(' ')} terminó con ${code} en ${opts.cwd}:\n${err}`));
    });
  });
}

// printDiff muestra las primeras líneas que difieren.
function printDiff(old, now) {
  const a = old.split('\n');
  const b = now.split('\n');
  let shown = 0;
  for (let i = 0; i < Math.max(a.length, b.length) && shown < 10; i++) {
    if (a[i] !== b[i]) {
      console.error(`  línea ${i + 1}:\n    -${a[i] ?? ''}\n    +${b[i] ?? ''}`);
      shown++;
    }
  }
}

function fail(msg) {
  const err = new Error(msg);
  err.userFacing = true;
  throw err;
}

main().catch((err) => {
  console.error(err.userFacing ? `record: ${err.message}` : err);
  process.exit(1);
});
