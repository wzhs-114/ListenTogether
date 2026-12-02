// Offline fallback when Vite cannot start its esbuild child process.
// Compile the real views and styles, and compare the frontend inventory to Go.
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { parse, compileScript, compileTemplate } from 'vue/compiler-sfc';
import postcss from 'postcss';
import tailwindcss from 'tailwindcss';
import autoprefixer from 'autoprefixer';

process.chdir(fileURLToPath(new URL('..', import.meta.url)));
const read = file => readFileSync(file, 'utf8');
const views = ['src/App.vue', ...readdirSync('src/components').filter(f => f.endsWith('.vue')).map(f => 'src/components/' + f)];
let appStatements;
for (const filename of views) {
  const { descriptor, errors } = parse(read(filename), { filename });
  assert.deepEqual(errors, [], filename);
  const id = filename.replace(/\W/g, '-');
  const script = descriptor.scriptSetup && compileScript(descriptor, { id });
  if (filename === 'src/App.vue') appStatements = script.scriptSetupAst;
  const result = compileTemplate({
    source: descriptor.template.content, filename, id,
    compilerOptions: { bindingMetadata: script?.bindings },
  });
  assert.deepEqual(result.errors, [], filename);
}
await postcss([tailwindcss('./tailwind.config.js'), autoprefixer()])
  .process(read('src/assets/css/style.css'), { from: 'src/assets/css/style.css' });

const app = read('src/App.vue');
const bindings = [...read('src/wailsjs/go/main/App.js').matchAll(/export function (\w+)\(/g)].map(m => m[1]);
for (const name of bindings) assert.match(app, new RegExp('\\b' + name + '\\('), name);

const configStruct = read('../pkg/config/config.go').match(/type AppConfig struct\s*\{([^}]+)\}/)[1];
const keys = [...configStruct.matchAll(/json:"(\w+)"/g)].map(m => m[1]);
const defaults = appStatements.flatMap(node => node.declarations || []).find(decl => decl.id.name === 'config');
assert.deepEqual(defaults.init.arguments[0].properties.map(prop => prop.key.name || prop.key.value).sort(), keys.sort());
const controls = app.slice(app.indexOf('<template>')) + read('src/components/AdvancedSettings.vue');
for (const key of keys) {
  // Bilibili's credential is write-only and must never be echoed into its field.
  if (key === 'biliCookie') assert.ok(controls.includes('v-model="biliDraft"'));
  else assert.ok(controls.includes('config.' + key) || controls.includes("'" + key + "'"), 'Missing control: ' + key);
}
console.log(`Compiled ${views.length} Vue views and Tailwind; checked ${bindings.length} bound calls and ${keys.length} config fields.`);
