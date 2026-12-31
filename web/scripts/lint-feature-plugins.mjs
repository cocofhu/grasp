import { ESLint } from 'eslint'
import { fileURLToPath } from 'node:url'

const eslint = new ESLint({
  cwd: fileURLToPath(new URL('../..', import.meta.url)),
  overrideConfigFile: fileURLToPath(new URL('../eslint.config.mjs', import.meta.url)),
})
const results = await eslint.lintFiles(['plugins/*/web/**/*.{ts,tsx,vue}'])
const formatter = await eslint.loadFormatter('stylish')
process.stdout.write(await formatter.format(results))
if (results.some((result) => result.errorCount)) process.exitCode = 1
