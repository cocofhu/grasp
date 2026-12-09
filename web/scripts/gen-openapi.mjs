import { readFile, writeFile } from 'node:fs/promises';
import { parseYaml } from '@redocly/openapi-core';
import openapiTS, { astToString, COMMENT_HEADER } from 'openapi-typescript';
import ts from 'typescript';

const extension = 'x-oai-additionalOperations';
const source = new URL('../../server/openapi.yaml', import.meta.url);
const output = new URL('../src/lib/api/generated/openapi.d.ts', import.meta.url);
const [flag, ...rest] = process.argv.slice(2);
if (rest.length || (flag !== undefined && flag !== '--check')) {
  throw new Error('Usage: node scripts/gen-openapi.mjs [--check]');
}

async function connectDeclarations(spec) {
  const paths = {};
  const operations = new Set();
  const declarations = [];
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
    declarations.push(`    ${JSON.stringify(path)}: { CONNECT: connectOperations[${JSON.stringify(operationId)}] };`);
  }
  if (operations.size === 0) return '';

  const ast = await openapiTS({ ...spec, paths });
  const generated = ast.find((node) => ts.isInterfaceDeclaration(node) && node.name.text === 'operations');
  const names = new Set(generated?.members.map((member) => member.name.text));
  if (!generated || names.size !== operations.size || [...operations].some((name) => !names.has(name))) {
    throw new Error('Generated CONNECT operation IDs differ from the OpenAPI document');
  }
  const connectOperations = ts.factory.updateInterfaceDeclaration(
    generated,
    generated.modifiers,
    ts.factory.createIdentifier('connectOperations'),
    generated.typeParameters,
    generated.heritageClauses,
    generated.members,
  );
  return [
    '\n/** Additional operations declared for HTTP clients. */',
    'export interface additionalPaths {',
    ...declarations,
    '}',
    astToString([connectOperations]),
  ].join('\n');
}

const spec = parseYaml(await readFile(source, 'utf8'));
const standard = COMMENT_HEADER + astToString(await openapiTS(spec));
const result = standard + await connectDeclarations(spec);
if (flag === '--check') {
  if (await readFile(output, 'utf8') !== result) {
    throw new Error('Generated OpenAPI types are stale. Run npm run gen:openapi.');
  }
} else {
  await writeFile(output, result);
}
