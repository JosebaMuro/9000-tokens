// Deja en node_modules solo lo que el servidor de FreeLLMAPI necesita para
// funcionar: el cierre de las dependencias de producción de los paquetes
// pedidos (server y shared). El resto (typescript, vite, esbuild, vitest,
// tipos…) son herramientas de desarrollo que npm deja por los workspaces.
// Uso: node prune-deps.cjs <carpeta de freellmapi> server shared
const fs = require('fs'), path = require('path');
const [rootArg, ...ws] = process.argv.slice(2);
// path.resolve: en Windows llega «C:/…» y path.join da «C:\…»; sin esto no
// se reconocía la carpeta y se borraban dependencias necesarias (dotenv).
const root = path.resolve(rootArg);
const nm = path.join(root, 'node_modules');
const read = p => { try { return JSON.parse(fs.readFileSync(p, 'utf8')); } catch { return null; } };
const keep = new Set();
// Busca un paquete como lo haría require(): subiendo por node_modules.
function resolve(name, from) {
  let dir = from;
  for (;;) {
    const c = path.join(dir, 'node_modules', name);
    if (fs.existsSync(path.join(c, 'package.json'))) return c;
    const up = path.dirname(dir);
    if (up === dir || path.relative(root, up).startsWith('..')) return null;
    dir = up;
  }
}
function visit(pkgDir) {
  const real = fs.realpathSync(pkgDir);
  if (keep.has(real)) return;
  keep.add(real);
  const pj = read(path.join(pkgDir, 'package.json')) || {};
  const deps = { ...pj.dependencies, ...pj.optionalDependencies, ...pj.peerDependencies };
  for (const d of Object.keys(deps)) {
    const r = resolve(d, pkgDir);
    if (r) visit(r);
  }
}
for (const w of ws) visit(path.join(root, w));
// Paquetes de los workspaces enlazados (@freellmapi/*) cuentan como suyos.
let freed = 0;
const size = p => { let s = 0; try { const st = fs.lstatSync(p); if (st.isDirectory()) for (const f of fs.readdirSync(p)) s += size(path.join(p, f)); else s = st.size; } catch {} return s; };
function sweep(dir) {
  let ents; try { ents = fs.readdirSync(dir, { withFileTypes: true }); } catch { return; }
  for (const e of ents) {
    if (e.name === '.bin' || e.name === '.package-lock.json') continue;
    const p = path.join(dir, e.name);
    if (e.name.startsWith('@')) { sweep(p); try { if (!fs.readdirSync(p).length) fs.rmdirSync(p); } catch {} continue; }
    let real; try { real = fs.realpathSync(p); } catch { continue; }
    if (keep.has(real)) { sweep(path.join(p, 'node_modules')); continue; }
    if (!fs.existsSync(path.join(p, 'package.json'))) continue;
    freed += size(p);
    fs.rmSync(p, { recursive: true, force: true });
  }
}
sweep(nm);
for (const w of ws) sweep(path.join(root, w, 'node_modules'));
fs.rmSync(path.join(nm, '.bin'), { recursive: true, force: true });
console.log(`prune-deps: ${keep.size} paquetes necesarios, ${(freed / 1048576).toFixed(1)} MB fuera`);

// Además, lo que no se usa al ejecutar: fuentes TypeScript, mapas de código,
// tipos, documentación, pruebas y el código fuente de SQLite (ya compilado).
let extra = 0;
const junkFile = /(\.map|\.d\.[cm]?ts|\.tsbuildinfo|\.md|\.markdown)$/i;
const junkDir = new Set(['test', 'tests', '__tests__', 'docs', 'example', 'examples', '.github', 'benchmark', 'benchmarks']);
function clean(dir, inModules) {
  let ents; try { ents = fs.readdirSync(dir, { withFileTypes: true }); } catch { return; }
  for (const e of ents) {
    const p = path.join(dir, e.name);
    if (e.isSymbolicLink()) continue;
    if (e.isDirectory()) {
      if (inModules && junkDir.has(e.name)) { extra += size(p); fs.rmSync(p, { recursive: true, force: true }); continue; }
      clean(p, inModules || e.name === 'node_modules');
    } else if (junkFile.test(e.name) && !/^licen[cs]e/i.test(e.name)) {
      extra += size(p); fs.rmSync(p, { force: true });
    }
  }
}
for (const p of [path.join(nm, 'better-sqlite3', 'deps'), path.join(nm, 'better-sqlite3', 'src'),
                 ...ws.map(w => path.join(root, w, 'src'))]) {
  if (fs.existsSync(path.join(path.dirname(p), 'package.json')) || fs.existsSync(p)) { extra += size(p); fs.rmSync(p, { recursive: true, force: true }); }
}
clean(root, false);
console.log(`prune-deps: ${(extra / 1048576).toFixed(1)} MB más de fuentes, tipos y documentación`);
