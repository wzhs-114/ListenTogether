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
assert.match(read('index.html'), /<title>ListenTogether · 一起听<\/title>/);
assert.match(app, /<b>ListenTogether<\/b>/);
for (const filename of views) {
  assert.doesNotMatch(read(filename), /music\s*party|listen together|pluviiter/i, filename);
}
for (const cls of ['topbar','workspace','statusbar']) {
  const shell = app.match(new RegExp('<(?:header|main|footer) class="' + cls + '"[^>]+>'))?.[0];
  assert.ok(shell?.includes(`:inert="(activeTab || qrVisible || logoutConfirm) ? '' : undefined"`) &&
    shell.includes(`:aria-hidden="(activeTab || qrVisible || logoutConfirm) ? 'true' : undefined"`), 'Modal background: ' + cls);
}
const bindings = [...read('src/wailsjs/go/main/App.js').matchAll(/export function (\w+)\(/g)].map(m => m[1]);
for (const name of bindings) assert.match(app, new RegExp('\\b' + name + '\\('), name);
const declarations = read('src/wailsjs/go/main/App.d.ts'), models = read('src/wailsjs/go/models.ts');
const vault = read('../vault.go');
for (const [name, type] of [['GetVaultStatus', 'VaultStatus'], ['ImportLegacyCredentials', 'VaultImportResult']]) {
  assert.ok(bindings.includes(name) && declarations.includes(`function ${name}():Promise<main.${type}>`));
  assert.ok(app.includes(`typeof window.go?.main?.App?.${name}`), 'Optional binding: ' + name);
  const fields = [...vault.match(new RegExp('type ' + type + ' struct\\s*\\{([^}]+)\\}'))[1].matchAll(/json:"(\w+)"/g)].map(m => m[1]);
  const model = models.split('class ' + type + ' {')[1].split('static createFrom')[0];
  assert.deepEqual([...model.matchAll(/(\w+): (?:string|boolean);/g)].map(m => m[1]).sort(), fields.sort(), type);
}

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
