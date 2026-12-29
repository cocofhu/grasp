import test from 'node:test'
import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { createServer } from 'node:http'
import { fileURLToPath } from 'node:url'
import { once } from 'node:events'

async function render(port, entry) {
  const child = spawn(process.execPath, [fileURLToPath(new URL('./main.mjs', import.meta.url))])
  let output = ''
  child.stdout.on('data', chunk => { output += chunk })
  child.stdin.end(JSON.stringify({ port, entry }))
  const [code] = await once(child, 'close')
  return { code, output }
}

test('a fresh browser captures the registered route at three widths', async t => {
  const paths = []
  const server = createServer((req, res) => {
    paths.push(req.url)
    res.setHeader('Content-Type', 'text/html')
    res.end('<h1>Project</h1>')
  })
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  t.after(() => server.close())
  const { port } = server.address()
  const { code, output } = await render(port, '/one?view=detail')
  assert.equal(code, 0)
  assert.equal(paths[0], '/one?view=detail')
  const sizes = JSON.parse(output).map(str => {
    const bytes = Buffer.from(str, 'base64')
    assert.equal(bytes.toString('ascii', 8, 12), 'WEBP')
    if (bytes.toString('ascii', 12, 16) === 'VP8X') return [bytes.readUIntLE(24, 3) + 1, bytes.readUIntLE(27, 3) + 1]
    return [bytes.readUInt16LE(26), bytes.readUInt16LE(28)]
  })
  assert.deepEqual(sizes, [[640, 360], [1280, 720], [2560, 1440]])
  assert.equal((await render(port, '//example.invalid/')).code, 1)
})
