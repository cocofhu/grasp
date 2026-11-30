import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { mkdtemp, rm, writeFile } from 'node:fs/promises'
import { createServer } from 'node:http'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { createInterface } from 'node:readline'

// Both the MCP and Chromium use the sandbox's filesystem.
const browserURL = process.argv[2] ?? 'http://127.0.0.1:9222'
const fileName = 'grasp-upload.txt'
const fileBytes = Buffer.from('Grasp upload fixture\n验证文件内容\n')
const uploaded = []
const fixtures = new Map([
  ['/input', 'Upload fixture'],
  ['/chooser', 'Choose fixture'],
])

async function serveFixture(req, res) {
  if (!fixtures.has(req.url)) {
    res.writeHead(404).end()
    return
  }
  res.setHeader('Content-Type', 'text/html; charset=utf-8')
  if (req.method === 'POST') {
    const chunks = []
    for await (const chunk of req) chunks.push(chunk)
    const response = new Response(Buffer.concat(chunks), {headers: req.headers})
    const file = (await response.formData()).get('upload')
    if (!(file instanceof File) || file.name !== fileName ||
      !Buffer.from(await file.arrayBuffer()).equals(fileBytes)) {
      res.writeHead(400).end('Unexpected upload')
      return
    }
    uploaded.push(req.url)
    res.end(`<h1>Uploaded ${fileName}</h1>`)
    return
  }

  const chooser = req.url === '/chooser'
  res.end(`<!doctype html><title>Grasp upload fixture</title>
<form method="post" enctype="multipart/form-data">
  ${chooser ? '<button type="button" id="pick">Choose fixture</button>' : ''}
  <input type="file" id="file" name="upload" aria-label="Upload fixture" ${chooser ? 'hidden' : ''}>
  <button type="submit" id="submit" disabled>Submit fixture</button>
  <p role="status" id="selection">No file selected</p>
</form>
<script>
  const file = document.getElementById('file')
  const submit = document.getElementById('submit')
  const selection = document.getElementById('selection')
  document.getElementById('pick')?.addEventListener('click', () => file.click())
  file.addEventListener('change', async () => {
    submit.disabled = true
    const chosen = file.files[0]
    if (!chosen) {
      selection.textContent = 'No file selected'
      return
    }
    try {
      await chosen.arrayBuffer()
      selection.textContent = 'Selected: ' + chosen.name
      submit.disabled = false
    } catch {
      selection.textContent = 'File unavailable'
    }
  })
</script>`)
}

function elementId(snapshot, label) {
  const line = snapshot.split('\n').find((row) => row.includes(`"${label}"`))
  const uid = line?.match(/\buid=(\S+)/)?.[1]
  assert.ok(uid, `Missing ${label} in snapshot: ${snapshot}`)
  return uid
}

async function verifyBrowserUpload(origin, filePath) {
  const mcp = spawn('chrome-devtools-mcp', [
    `--browser-url=${browserURL}`,
    '--no-usage-statistics',
  ], {stdio: ['pipe', 'pipe', 'inherit']})
  let processError
  mcp.on('error', (error) => { processError ??= error })
  mcp.stdin.on('error', (error) => { processError ??= error })
  const closed = new Promise((resolve) => mcp.once('close', resolve))
  const timeout = setTimeout(() => mcp.kill('SIGKILL'), 45_000)
  const lines = createInterface({input: mcp.stdout})
  const replies = lines[Symbol.asyncIterator]()
  let nextId = 0

  const send = (message) => mcp.stdin.write(JSON.stringify({jsonrpc: '2.0', ...message}) + '\n')
  async function rpc(method, params = {}) {
    const id = ++nextId
    send({id, method, params})
    for (;;) {
      const {value, done} = await replies.next()
      if (done) throw new Error(`Chrome DevTools MCP closed while handling ${method}`, {cause: processError})
      const reply = JSON.parse(value)
      if (reply.id !== id) continue
      assert.ok(!reply.error, JSON.stringify(reply.error))
      return reply.result
    }
  }

  async function tool(name, args) {
    const result = await rpc('tools/call', {name, arguments: args})
    const text = result.content.filter((part) => part.type === 'text').map((part) => part.text).join('\n')
    return {text, isError: result.isError === true}
  }

  async function call(name, args) {
    const {text, isError} = await tool(name, args)
    assert.ok(!isError, `${name}: ${text}`)
    return text
  }

  try {
    const {serverInfo} = await rpc('initialize', {
      protocolVersion: '2025-06-18',
      capabilities: {},
      clientInfo: {name: 'grasp-browser-upload-e2e', version: '1'},
    })
    send({method: 'notifications/initialized'})
    const {tools} = await rpc('tools/list')
    assert.ok(tools.some((entry) => entry.name === 'upload_file'), 'upload_file is missing from Chrome DevTools MCP')
    console.log(`[browser-upload] Chrome DevTools MCP ${serverInfo.version}`)

    const pages = await call('new_page', {url: origin + '/input'})
    const pageLine = pages.split('\n').find((line) => line.includes(origin + '/input'))
    const pageId = Number(pageLine?.match(/^(\d+):/)?.[1])
    assert.ok(Number.isInteger(pageId), `Fixture tab is missing: ${pages}`)

    for (const [route, label] of fixtures) {
      await call('navigate_page', {pageId, type: 'url', url: origin + route})
      const snapshot = await call('take_snapshot', {pageId})
      const uid = elementId(snapshot, label)
      await call('upload_file', {pageId, uid, filePaths: [filePath]})
      await call('wait_for', {pageId, text: ['Selected: ' + fileName]})
      const selected = await call('take_snapshot', {pageId})
      assert.ok(selected.includes('Selected: ' + fileName), selected)
      await call('click', {pageId, uid: elementId(selected, 'Submit fixture')})
      await call('wait_for', {pageId, text: ['Uploaded ' + fileName]})
      console.log(`[browser-upload] ${route} selected the file and submitted through the page`)
    }

    await call('navigate_page', {pageId, type: 'url', url: origin + '/input'})
    const uid = elementId(await call('take_snapshot', {pageId}), 'Upload fixture')
    const missing = await tool('upload_file', {pageId, uid, filePaths: [filePath + '.missing']})
    // The attached browser owns the filesystem. A successful MCP response
    // can still point to a file that the page cannot read.
    const unavailable = missing.isError ? 'No file selected' : 'File unavailable'
    await call('wait_for', {pageId, text: [unavailable]})
    assert.match(await call('take_snapshot', {pageId}), /button "Submit fixture"[^\n]*\bdisabled\b/)
    assert.deepEqual(uploaded, [...fixtures.keys()])
    console.log('[browser-upload] missing file could not be submitted')
    await call('close_page', {pageId})
  } finally {
    lines.close()
    mcp.stdin.end()
    mcp.kill()
    await closed
    clearTimeout(timeout)
  }
}

const dir = await mkdtemp(join(tmpdir(), 'grasp-browser-upload-'))
const server = createServer((req, res) => {
  serveFixture(req, res).catch((error) => {
    console.error('[browser-upload] fixture request failed:', error.message)
    res.writeHead(500).end('Upload failed')
  })
})
try {
  const path = join(dir, fileName)
  await writeFile(path, fileBytes)
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  await verifyBrowserUpload(`http://127.0.0.1:${server.address().port}`, path)
} finally {
  server.closeAllConnections()
  await new Promise((resolve) => server.close(resolve))
  await rm(dir, {recursive: true, force: true})
}
