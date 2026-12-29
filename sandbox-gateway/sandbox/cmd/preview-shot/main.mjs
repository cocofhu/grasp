// Standalone Runtime helper. The input is a server-validated registration, never a browser URL.
import { spawn } from 'node:child_process'
import { mkdtempSync, readdirSync, rmSync, existsSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { once } from 'node:events'
import { setTimeout as delay } from 'node:timers/promises'

async function capture({ port, entry }) {
  if (!Number.isInteger(port) || port < 1 || port > 65535 || typeof entry !== 'string' ||
      !entry.startsWith('/') || entry.startsWith('//') || /[\\\r\n]/.test(entry)) throw Error('invalid target')
  const origin = 'http://127.0.0.1:' + port
  const url = new URL(entry, origin)
  if (url.origin !== new URL(origin).origin) throw Error('invalid origin')
  const binary = readdirSync('/ms-playwright').filter(name => /^chromium-\d+$/.test(name))
    .flatMap(name => ['chrome-linux64', 'chrome-linux'].map(dir => join('/ms-playwright', name, dir, 'chrome')))
    .find(path => existsSync(path))
  if (!binary) throw Error('unsupported')
  const home = mkdtempSync(join(tmpdir(), 'preview-shot-'))
  const child = spawn(binary, [
    '--headless=new', '--remote-debugging-pipe', '--disable-dev-shm-usage', '--disable-extensions',
    '--no-first-run', '--no-default-browser-check', '--disable-background-networking',
    '--disable-sync', '--disable-breakpad', '--disable-component-update', '--disable-quic',
    '--force-webrtc-ip-handling-policy=disable_non_proxied_udp', '--no-pings',
    '--user-data-dir=' + home, '--proxy-server=http://127.0.0.1:0',
    '--proxy-bypass-list=<-loopback>;127.0.0.1:' + port,
    ...(process.getuid() === 0 ? ['--no-sandbox'] : []), 'about:blank',
  ], { env: { HOME: home, PATH: '/usr/bin:/bin', LANG: 'C.UTF-8' }, stdio: ['ignore', 'ignore', 'ignore', 'pipe', 'pipe'], detached: true })
  const stop = () => { if (child.pid) { try { process.kill(-child.pid, 'SIGKILL') } catch { /* already exited */ } } }
  const timer = setTimeout(stop, 17000)
  process.once('SIGTERM', stop)
  process.once('SIGHUP', stop)
  let next = 0
  const pending = new Map()
  let sessionId
  const command = (method, params = {}, session = sessionId) => new Promise((resolve, reject) => {
    if (child.exitCode !== null || child.signalCode) return reject(Error('browser exited'))
    const id = ++next
    pending.set(id, { resolve, reject })
    child.stdio[3].write(JSON.stringify({ id, sessionId: session, method, params }) + '\0')
  })
  const exited = once(child, 'exit').catch(() => {}).then(() => {
    for (const req of pending.values()) req.reject(Error('browser closed'))
  })
  let buffer = ''
  let blocked = false
  child.stdio[3].on('error', stop)
  child.stdio[4].setEncoding('utf8').on('data', part => {
    buffer += part
    if (buffer.length > 12 * 1024 * 1024) return stop()
    let end
    while ((end = buffer.indexOf('\0')) !== -1) {
      const msg = JSON.parse(buffer.slice(0, end))
      buffer = buffer.slice(end + 1)
      const req = pending.get(msg.id)
      if (req) {
        pending.delete(msg.id)
        if (msg.error) req.reject(Error('browser command failed'))
        else req.resolve(msg.result)
      } else if (msg.method === 'Fetch.requestPaused') {
        const { requestId, request, resourceType } = msg.params
        const allowed = request.url.startsWith(url.origin + '/') && ['GET', 'HEAD'].includes(request.method)
        if (!allowed && resourceType === 'Document') blocked = true
        void (allowed ? command('Fetch.continueRequest', { requestId })
          : command('Fetch.failRequest', { requestId, errorReason: 'BlockedByClient' })).catch(stop)
      } else if (msg.method === 'Network.responseReceived' && msg.params.type === 'Document' &&
          msg.params.response.status >= 400) blocked = true
    }
  })
  try {
    const { targetId } = await command('Target.createTarget', { url: 'about:blank' })
    sessionId = (await command('Target.attachToTarget', { targetId, flatten: true })).sessionId
    await command('Browser.setDownloadBehavior', { behavior: 'deny' })
    await command('Network.enable')
    await command('Network.setBypassServiceWorker', { bypass: true })
    await command('Fetch.enable', { patterns: [{ urlPattern: '*' }] })
    await command('Emulation.setDeviceMetricsOverride', { width: 1280, height: 720, deviceScaleFactor: 2, mobile: false })
    const result = await command('Page.navigate', { url: url.href })
    if (result.errorText) throw Error('navigation failed')
    const evaluate = async expression => (await command('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true })).result.value
    for (let i = 0; i < 45 && !blocked; i++) {
      if (await evaluate('document.readyState !== "loading" && !!document.body')) break
      await delay(100)
    }
    await evaluate('Promise.race([document.fonts.ready.then(()=>true),new Promise(r=>setTimeout(r,2500))])')
    await delay(550)
    if (blocked || !(await evaluate('location.origin === ' + JSON.stringify(url.origin) + ' && !document.querySelector("input[type=password]")'))) throw Error('not available')
    const images = []
    for (const scale of [.25, .5, 1]) {
      const { data } = await command('Page.captureScreenshot', {
        format: 'webp', quality: 82, captureBeyondViewport: false, clip: { x: 0, y: 0, width: 1280, height: 720, scale },
      })
      images.push(data)
    }
    if (blocked || images.join('').length > 4000000) throw Error('shot rejected')
    return images
  } finally {
    clearTimeout(timer)
    stop()
    await exited
    rmSync(home, { recursive: true, force: true })
  }
}

try {
  let input = ''
  for await (const chunk of process.stdin) {
    input += chunk
    if (input.length > 16384) throw Error('oversize')
  }
  process.stdout.write(JSON.stringify(await capture(JSON.parse(input))))
} catch {
  process.stderr.write('preview screenshot unavailable\n')
  process.exitCode = 1
}
