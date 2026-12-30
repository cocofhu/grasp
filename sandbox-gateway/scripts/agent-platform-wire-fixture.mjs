#!/usr/bin/env node
// CI double for agents that cannot be pointed at the localhost model without a
// vendor credential: Cursor (@cursor/sdk), Trae, and Kimi Code. This is never a
// claim of vendor inference. The real Grasp server and runtime still load the
// selected config, negotiate their native wire protocol, call the actual
// scoped MCP server, and execute commands issued by the localhost model fixture.
import {spawn} from 'node:child_process'
import {once} from 'node:events'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import readline from 'node:readline'
import {randomUUID} from 'node:crypto'
import {pathToFileURL} from 'node:url'

const provider = process.argv[2]
const args = process.argv.slice(3)
let selectedModel = traeModelArgs(args)

export function traeModelArgs(args) {
  const selected = args.indexOf('--model')
  if (selected !== -1) return args[selected + 1]
  const override = args.find((arg, i) => args[i - 1] === '-c' && arg.startsWith('model='))
  return override ? JSON.parse(override.slice('model='.length)) : 'gpt-5'
}
let selectedEffort = ''
let selectedThinking = true
const sid = randomUUID()
const send = (value) => process.stdout.write(`${JSON.stringify(value)}\n`)
let mcp, messages = []

// These proprietary-platform doubles exercise only the matrix's fixed
// checkpoint operations. Model output is data, never a host shell command.
// Configurable native CLIs separately exercise their real command tools.
export function checkpointOperation(command, cwd = process.cwd()) {
  const file = path.join(cwd, 'checkpoint.txt')
  if (command === 'cat checkpoint.txt') return fs.readFileSync(file, 'utf8')
  const append = typeof command === 'string' && command.match(/^printf "%s\\n" (task-[a-f0-9]{24}:step=(?:0|[1-9][0-9]{0,2})) >> checkpoint\.txt; cat checkpoint\.txt$/)
  if (!append) throw new Error('unsupported platform fixture checkpoint operation')
  fs.appendFileSync(file, append[1]+'\n', {encoding: 'utf8', mode: 0o600})
  return fs.readFileSync(file, 'utf8')
}

const kimiEfforts = ['low', 'high', 'max']
const kimiModels = ['k3.1-pro', 'k3.1-pro-highspeed', 'k3', 'k3-256k', 'kimi-for-coding', 'kimi-for-coding-highspeed']
const kimiSupportsEffort = (model) => kimiModels.slice(0, -1).includes(model)
const kimiDefaultEffort = (model) => model === 'kimi-for-coding' ? 'max' : 'high'

// Read only Grasp's generated TOML fields. This deliberately consumes the
// native CLI config, never Grasp's desired session-effort environment variable.
export function kimiConfiguration(config, secret) {
  if (!secret) throw new Error('KIMI_CODE_API_KEY was not set')
  if (!config.includes('api_key_env = "KIMI_CODE_API_KEY"') || config.includes(secret)) throw new Error('kimi config.toml must name the key variable and must not contain the key')
  if (!/base_url = "https:\/\/api\.kimi\.(?:com|ai)\/coding\/v1"/.test(config)) throw new Error('kimi config.toml site is not an official Kimi Code subscription endpoint')
  const tables = new Map([['', {}]])
  let table = tables.get('')
  for (const raw of config.split('\n')) {
    const line = raw.trim()
    const section = line.match(/^\[(.+)\]$/)
    if (section) {
      table = {}
      tables.set(section[1], table)
    } else {
      const field = line.match(/^([a-z_]+)\s*=\s*(.+)$/)
      if (field) table[field[1]] = JSON.parse(field[2])
    }
  }
  const model = tables.get('').default_model
  if (!kimiModels.includes(model)) throw new Error('unknown fixture Kimi model')
  const nativeModel = tables.get(`models."${model}"`) || tables.get(`models.${model}`) || {}
  if (nativeModel.model !== model) throw new Error('Kimi model must match its exact native wire ID')
  if (!nativeModel.capabilities?.includes('thinking')) throw new Error('Kimi model thinking capabilities were not written to native config')
  const supportsEffort = kimiSupportsEffort(model)
  if (supportsEffort && (JSON.stringify(nativeModel.support_efforts) !== JSON.stringify(kimiEfforts) || nativeModel.default_effort !== kimiDefaultEffort(model))) throw new Error('Kimi model thinking capabilities were not written to native config')
  const thinking = tables.get('thinking')
  if (thinking && (!supportsEffort || thinking.enabled !== true || !kimiEfforts.includes(thinking.effort))) throw new Error('invalid native Kimi thinking effort')
  return {model, effort: supportsEffort ? thinking?.effort || nativeModel.default_effort : ''}
}

// Use the same Worker descendant as a native client. Neither SDK nor ACP
// configuration may supply credentials or select another transport.
async function withRunner(server, prompt) {
  if (server?.command !== 'grasp-runner' || JSON.stringify(server.args) !== '["mcp","--stdio"]' ||
      (server.type && server.type !== 'stdio') || server.url || server.headers || Object.keys(server.env || {}).length) {
    throw new Error('expected the local grasp-tool stdio command')
  }
  const child = spawn(server.command, server.args, {env: {PATH: process.env.PATH}, stdio: ['pipe', 'pipe', 'ignore']})
  const closed = once(child, 'close').catch(() => [1])
  const lines = readline.createInterface({input: child.stdout})
  const responses = lines[Symbol.asyncIterator]()
  const write = (request) => child.stdin.write(JSON.stringify({jsonrpc: '2.0', ...request})+'\n')
  // A failed spawn or closed pipe also closes stdout. Report a protocol
  // failure without printing a frame, environment or raw child error.
  child.stdin.on('error', () => child.kill())
  const rpc = async (method, params) => {
    const id = randomUUID()
    write({id, method, params})
    const line = await responses.next()
    let reply
    try { reply = JSON.parse(line.value) } catch { throw new Error('invalid MCP stdio response') }
    if (reply?.jsonrpc !== '2.0' || reply.id !== id || reply.error || !reply.result) throw new Error(`MCP ${method} failed`)
    return reply.result
  }
  try {
    await rpc('initialize', {protocolVersion: '2024-11-05', capabilities: {}, clientInfo: {name: 'grasp-platform-wire-fixture', version: '1'}})
    write({method: 'notifications/initialized'})
    return await prompt(rpc)
  } finally {
    child.stdin.end()
    lines.close()
    const timer = setTimeout(() => child.kill('SIGKILL'), 2000)
    await closed
    clearTimeout(timer)
  }
}

// The SDK selection Cursor's bridge passes to Agent.create/resume: the base id
// plus every parameter of one offered variant.
const cursorEfforts = ['none', 'low', 'medium', 'high', 'extra-high']
const cursorModels = [{
  id: 'gpt-5.5', displayName: 'GPT-5.5', aliases: ['gpt-5-5'],
  parameters: [{id: 'reasoning', values: cursorEfforts.map((value) => ({value}))}, {id: 'fast', values: [{value: 'false'}, {value: 'true'}]}],
  variants: cursorEfforts.flatMap((reasoning) => ['false', 'true'].map((fast) => ({params: [{id: 'reasoning', value: reasoning}, {id: 'fast', value: fast}], isDefault: reasoning === 'medium' && fast === 'false'}))),
}]

export function cursorSelection(model) {
  const known = cursorModels.find((entry) => entry.id === model?.id)
  if (!known) throw new Error('unknown fixture Cursor model')
  const params = Object.fromEntries((model.params || []).map(({id, value}) => [id, value]))
  if (Object.keys(params).length !== 2 || !known.variants.some((variant) => variant.params.every((p) => params[p.id] === p.value))) throw new Error('Cursor model selection is not an offered variant')
  const effort = {none: '', 'extra-high': 'xhigh'}[params.reasoning] ?? params.reasoning
  return {model: known.id, effort, fast: params.fast === 'true'}
}

// Agents persist across bridge processes like Cursor's local store, so a
// reopened session resumes its conversation and an unknown id fails.
const cursorStore = () => process.env.GRASP_CURSOR_FIXTURE_STORE || path.join(os.tmpdir(), 'grasp-cursor-sdk-fixture')

function cursorAgent(options, agentId) {
  if (!options?.apiKey) throw new Error('Cursor API key was not passed to the SDK')
  if (JSON.stringify(options.local?.settingSources) !== '["project","user"]') throw new Error('Cursor must load only project and user settings')
  const selected = cursorSelection(options.model)
  const id = agentId || `agent-${randomUUID()}`
  const file = path.join(cursorStore(), `${id}.json`)
  const save = (history) => {
    fs.mkdirSync(cursorStore(), {recursive: true, mode: 0o700})
    fs.writeFileSync(file, JSON.stringify(history), {mode: 0o600})
  }
  let history = []
  if (agentId) {
    if (!fs.existsSync(file)) throw new Error(`agent ${agentId} was not found`)
    history = JSON.parse(fs.readFileSync(file, 'utf8'))
  } else save(history)
  // Like the SDK store, a run stays active until it ends, so a process killed
  // mid-run wedges the agent until a force send expires it.
  const active = `${file}.active`
  return {
    agentId: id,
    async send(message, {onDelta, local} = {}) {
      if (fs.existsSync(active) && !local?.force) throw new Error(`Agent ${id} already has active run`)
      const text = typeof message === 'string' ? message : message.text
      const runId = `run-${randomUUID()}`
      fs.writeFileSync(active, runId, {mode: 0o600})
      const delta = (update) => onDelta?.({update})
      const calls = new Map()
      const done = (async () => {
        mcp = options.mcpServers?.['grasp-tool']
        if (mcp && local?.customTools) throw new Error('duplicate platform transport')
        messages = history
        selectedModel = selected.model
        const reply = await run(text, (update) => {
          if (update.sessionUpdate === 'tool_call') calls.set(update.toolCallId, update)
          const start = calls.get(update.toolCallId)
          const isMcp = start.title.startsWith('mcp__grasp-tool__')
          const toolCall = isMcp ? {type: 'mcp', args: {toolName: start.title.slice('mcp__grasp-tool__'.length), args: start.rawInput}} : {type: 'shell', args: {command: start.rawInput.cmd}}
          if (update.sessionUpdate === 'tool_call') return delta({type: 'tool-call-started', callId: update.toolCallId, toolCall})
          const output = update.content.map((entry) => entry.content.text).join('\n')
          delta({type: 'tool-call-completed', callId: update.toolCallId, toolCall: {...toolCall, result: {status: 'success', value: isMcp ? {content: [{type: 'text', text: output}]} : {stdout: output, exitCode: 0}}}})
        }, selected.effort ? {reasoning_effort: selected.effort} : {}, local?.customTools)
        history = messages
        save(history)
        fs.rmSync(active, {force: true})
        delta({type: 'text-delta', text: reply})
        return {id: runId, status: 'finished', usage: {inputTokens: 128, outputTokens: 32, cacheReadTokens: 0, cacheWriteTokens: 0}}
      })()
      return {id: runId, status: 'running', wait: () => done, cancel: async () => {}}
    },
    close() {},
  }
}

export const cursorSdk = {
  Agent: {create: async (options) => cursorAgent(options), resume: async (agentId, options) => cursorAgent(options, agentId)},
  Cursor: {models: {list: async () => cursorModels}},
  createAgentPlatform: async () => ({store: {getRun: async () => null}}),
}

function run(prompt, notify, extra = {}, customTools) {
  if (customTools) {
    const rpc = async (method, params) => {
      if (method === 'tools/list') return {tools: Object.entries(customTools).map(([name, {description, inputSchema}]) => ({name, description, inputSchema}))}
      if (method !== 'tools/call' || !Object.hasOwn(customTools, params.name)) throw new Error('unexpected platform tool')
      return customTools[params.name].execute(params.arguments, {})
    }
    return runPrompt(rpc, prompt, notify, extra)
  }
  return withRunner(mcp, (rpc) => runPrompt(rpc, prompt, notify, extra))
}

async function runPrompt(rpc, prompt, notify, extra) {
  const catalog = await rpc('tools/list', {})
  const tools = (catalog.tools || []).map((tool) => ({type: 'function', function: {name: `mcp__grasp-tool__${tool.name}`, description: tool.description, parameters: tool.inputSchema}}))
  tools.push({type: 'function', function: {name: 'exec_command', parameters: {type: 'object', properties: {cmd: {type: 'string'}}, required: ['cmd']}}})
  messages.push({role: 'user', content: prompt})
  for (let turn = 0; turn < 20; turn++) {
    const thinking = provider === 'kimi_code' ? {thinking: {type: selectedThinking ? 'enabled' : 'disabled', ...(selectedThinking && selectedEffort ? {effort: selectedEffort} : {}), keep: 'all'}} : {}
    const response = await fetch(`${process.env.GRASP_CI_MOCK_URL}/v1/chat/completions`, {method: 'POST', headers: {'content-type': 'application/json'}, body: JSON.stringify({model: selectedModel, messages, tools, stream: false, ...thinking, ...extra})})
    const body = await response.json()
    if (!response.ok) throw new Error(`mock model rejected the fixture request: ${JSON.stringify(body)}`)
    const message = body.choices?.[0]?.message
    if (!message) throw new Error('model response has no assistant message')
    messages.push(message)
    if (!message.tool_calls?.length) return message.content || ''
    for (const call of message.tool_calls) {
      const input = JSON.parse(call.function.arguments)
      notify({sessionUpdate: 'tool_call', toolCallId: call.id, title: call.function.name, status: 'in_progress', rawInput: input})
      let result
      if (call.function.name.startsWith('mcp__grasp-tool__')) {
        result = await rpc('tools/call', {name: call.function.name.slice('mcp__grasp-tool__'.length), arguments: input})
        if (result?.isError) throw new Error('the scoped MCP tool returned an error')
      } else if (call.function.name === 'exec_command') {
        result = checkpointOperation(input.cmd)
      } else throw new Error('fixture received an unadvertised tool')
      const text = typeof result === 'string' ? result : JSON.stringify(result)
      notify({sessionUpdate: 'tool_call_update', toolCallId: call.id, status: 'completed', content: [{type: 'content', content: {type: 'text', text}}]})
      messages.push({role: 'tool', tool_call_id: call.id, content: text})
    }
  }
  throw new Error('model/tool loop exceeded its bounded turn budget')
}

async function main() {
if (args.includes('--version')) {
  console.log(`grasp-${provider}-platform-wire-fixture 1`)
} else if (provider === 'trae' || provider === 'kimi_code') {
  if (provider === 'kimi_code') {
    const root = process.env.KIMI_CODE_HOME
    if (!root) throw new Error('native KIMI_CODE_HOME was not set')
    const config = fs.readFileSync(path.join(root, 'config.toml'), 'utf8')
    const configured = kimiConfiguration(config, process.env.KIMI_CODE_API_KEY || '')
    selectedModel = configured.model
    selectedEffort = configured.effort
  }
  const lines = readline.createInterface({input: process.stdin})
  const options = () => {
    const models = provider === 'kimi_code' ? kimiModels : ['gpt-5', 'e2e-auxiliary']
    const result = [{id: 'model', category: 'model', currentValue: selectedModel, options: models.map((value) => ({value, name: value}))}]
    if (provider === 'kimi_code') {
      const efforts = kimiSupportsEffort(selectedModel) ? ['off', ...kimiEfforts] : ['off', 'on']
      result.push({id: 'thinking', category: 'thought_level', currentValue: selectedThinking ? selectedEffort || 'on' : 'off', options: efforts.map((value) => ({value, name: value}))})
    }
    return result
  }
  const traePATMethod = 'trae-tob-pat'
  const traeV2 = provider === 'trae' && args.includes('-c')
  let authenticated = !traeV2
  for await (const line of lines) {
    const request = JSON.parse(line)
    if (request.id === undefined) continue
    try {
      let result = {}
      if (request.method === 'initialize') {
        result = {protocolVersion: 1, agentCapabilities: {mcpCapabilities: {}}, agentInfo: {name: `grasp-${provider}-platform-wire-fixture`, version: '1'}}
        if (traeV2) result.authMethods = [{id: traePATMethod, name: 'PAT fixture'}]
      } else if (request.method === 'authenticate' && traeV2) {
        if (request.params.methodId !== traePATMethod || !process.env.TRAECLI_PERSONAL_ACCESS_TOKEN) throw new Error('Trae CLI 2 PAT authentication required')
        authenticated = true
      } else if (request.method === 'session/new') {
        if (!authenticated) throw new Error('Trae CLI 2 session opened without authentication')
        mcp = request.params.mcpServers.find((server) => server.name === 'grasp-tool')
        result = {sessionId: sid, configOptions: options()}
      } else if (request.method === 'session/set_config_option') {
        const option = options().find((option) => option.id === request.params.configId)
        if (!option?.options.some((option) => option.value === request.params.value)) throw new Error('unknown native ACP config selection')
        if (request.params.configId === 'model') {
          selectedModel = request.params.value
          selectedEffort = provider === 'kimi_code' && kimiSupportsEffort(selectedModel) ? kimiDefaultEffort(selectedModel) : ''
          selectedThinking = true
        } else if (request.params.configId === 'thinking') {
          selectedEffort = kimiEfforts.includes(request.params.value) ? request.params.value : ''
          selectedThinking = request.params.value !== 'off'
        }
        result = {configOptions: options()}
      } else if (request.method === 'session/prompt') {
        const reply = await run(request.params.prompt.filter((part) => part.type === 'text').map((part) => part.text).join('\n'), (update) => send({jsonrpc: '2.0', method: 'session/update', params: {sessionId: sid, update}}))
        send({jsonrpc: '2.0', method: 'session/update', params: {sessionId: sid, update: {sessionUpdate: 'agent_message_chunk', content: {type: 'text', text: reply}}}})
        result = {stopReason: 'end_turn'}
      } else {
        send({jsonrpc: '2.0', id: request.id, error: {code: -32601, message: 'unsupported fixture ACP method'}})
        continue
      }
      send({jsonrpc: '2.0', id: request.id, result})
    } catch (error) {
      send({jsonrpc: '2.0', id: request.id, error: {code: -32603, message: error.message}})
    }
  }
} else throw new Error('only proprietary platform wire fixtures are permitted here')
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) await main()
