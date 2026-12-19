import { mkdir, readFile, readdir, rm, writeFile } from 'node:fs/promises';
import { parseYaml } from '@redocly/openapi-core';
import openapiTS, { astToString, COMMENT_HEADER } from 'openapi-typescript';
import ts from 'typescript';

const extension = 'x-oai-additionalOperations';
const methods = ['get', 'put', 'post', 'delete', 'options', 'head', 'patch', 'trace'];
const sources = new URL('../../server/openapi/', import.meta.url);
const generated = new URL('../src/lib/api/generated/', import.meta.url);
const modulesDir = new URL('openapi/', generated);
const [flag, ...rest] = process.argv.slice(2);
if (rest.length || (flag !== undefined && flag !== '--check')) {
  throw new Error('Usage: node scripts/gen-openapi.mjs [--check]');
}

const indent = (text) => text.replace(/\n+$/, '').split('\n').map((line) => (line ? `  ${line}` : line)).join('\n') + '\n';

/** The bundled document: server/openapi/document.yaml, every paths/<module>.yaml and components.yaml. */
export async function bundle(dir = sources) {
  const pathFiles = (await readdir(new URL('paths/', dir))).filter((name) => name.endsWith('.yaml')).sort();
  let text = await readFile(new URL('document.yaml', dir), 'utf8');
  text += 'paths:\n';
  for (const name of pathFiles) text += indent(await readFile(new URL(`paths/${name}`, dir), 'utf8'));
  text += 'components:\n' + indent(await readFile(new URL('components.yaml', dir), 'utf8'));
  return text;
}

function owner(item, path) {
  const operations = [...methods.map((method) => item[method]), ...Object.values(item[extension] ?? {})].filter(Boolean);
  const tags = new Set(operations.flatMap((operation) => operation.tags ?? []));
  if (tags.size !== 1) throw new Error(`Expected one module tag for ${path}, got ${[...tags].join(', ') || 'none'}`);
  return [...tags][0];
}

function declarations(ast, names) {
  return ast.filter((node) => (ts.isInterfaceDeclaration(node) || ts.isTypeAliasDeclaration(node)) && names.includes(node.name.text));
}

async function connectDeclarations(spec) {
  const paths = {};
  const operations = new Set();
  const lines = [];
  for (const [path, item] of Object.entries(spec.paths)) {
    const extra = item[extension];
    if (extra === undefined) continue;
    if (!extra || Object.keys(extra).length !== 1 || !extra.CONNECT?.operationId) {
      throw new Error(`Expected one named CONNECT operation at ${path}`);
    }
    const { CONNECT: operation } = extra;
    const { operationId } = operation;
    if (operations.has(operationId)) throw new Error(`Repeated CONNECT operation ID ${operationId}`);
    operations.add(operationId);
    // Use a fixed method only in the temporary input to the type generator.
    paths[path] = { servers: item.servers, parameters: item.parameters, post: operation };
    lines.push(`    ${JSON.stringify(path)}: { CONNECT: connectOperations[${JSON.stringify(operationId)}] };`);
  }
  if (operations.size === 0) return '';

  const ast = await openapiTS({ ...spec, paths });
  const found = ast.find((node) => ts.isInterfaceDeclaration(node) && node.name.text === 'operations');
  const names = new Set(found?.members.map((member) => member.name.text));
  if (!found || names.size !== operations.size || [...operations].some((name) => !names.has(name))) {
    throw new Error('Generated CONNECT operation IDs differ from the OpenAPI document');
  }
  const connectOperations = ts.factory.updateInterfaceDeclaration(
    found,
    found.modifiers,
    ts.factory.createIdentifier('connectOperations'),
    found.typeParameters,
    found.heritageClauses,
    found.members,
  );
  return [
    '\n/** Additional operations declared for HTTP clients. */',
    'export interface additionalPaths {',
    ...lines,
    '}',
    astToString([connectOperations]),
  ].join('\n');
}

async function generate() {
  const spec = parseYaml(await bundle());
  const byModule = new Map();
  for (const [path, item] of Object.entries(spec.paths)) {
    const name = owner(item, path);
    if (!/^[a-z][a-z0-9-]*$/.test(name)) throw new Error(`Invalid module tag ${name} for ${path}`);
    byModule.set(name, { ...byModule.get(name), [path]: item });
  }
  const modules = [...byModule.keys()].sort();
  const header = COMMENT_HEADER;
  const files = new Map();
  files.set('openapi/components.d.ts', header + astToString(declarations(await openapiTS({ ...spec, paths: {} }), ['webhooks', 'components', '$defs'])));
  for (const name of modules) {
    const ast = await openapiTS({ ...spec, paths: byModule.get(name) });
    files.set(`openapi/${name}.d.ts`, header + "import type { components } from './components';\n\n" + astToString(declarations(ast, ['paths', 'operations'])));
  }
  const alias = (name) => name.replace(/-/g, '_');
  const additional = await connectDeclarations(spec);
  const index = [
    header.trimEnd(),
    ...(additional.includes('components[') ? ["import type { components } from './openapi/components';"] : []),
    ...modules.map((name) => `import type { paths as ${alias(name)}Paths, operations as ${alias(name)}Operations } from './openapi/${name}';`),
    '',
    "export type { components, webhooks, $defs } from './openapi/components';",
    '/** Every path of the API; each module declares its own in ./openapi/<module>.d.ts. */',
    `export interface paths extends ${modules.map((name) => `${alias(name)}Paths`).join(', ')} {}`,
    `export interface operations extends ${modules.map((name) => `${alias(name)}Operations`).join(', ')} {}`,
  ].join('\n') + '\n' + additional;
  files.set('openapi.d.ts', index);
  return files;
}

const files = await generate();
const stale = (await readdir(modulesDir).catch(() => [])).map((name) => `openapi/${name}`).filter((name) => !files.has(name));
if (flag === '--check') {
  const problems = [...stale.map((name) => `${name} is no longer generated`)];
  for (const [name, content] of files) {
    if ((await readFile(new URL(name, generated), 'utf8').catch(() => null)) !== content) problems.push(`${name} is stale`);
  }
  if (problems.length) throw new Error(`Generated OpenAPI types are stale (${problems.join('; ')}). Run npm run gen:openapi.`);
} else {
  await mkdir(modulesDir, { recursive: true });
  for (const name of stale) await rm(new URL(name, generated));
  for (const [name, content] of files) await writeFile(new URL(name, generated), content);
}
