// Grasp's bridge to @cursor/sdk: one local Cursor agent per process, driven
// by the sandbox backend over stdio. Commands arrive on stdin as JSON lines
// {id, type, ...} and are answered {type:"response", id, ok, data|error};
// everything else on stdout is an event of the running turn.
import { createRequire } from "node:module";
import { createInterface } from "node:readline";

const writeOut = process.stdout.write.bind(process.stdout);
// stdout carries protocol frames only; stray SDK logging goes to stderr.
process.stdout.write = process.stderr.write.bind(process.stderr);
console.log = console.info = console.debug = console.warn = console.error;
process.stdout.on("error", () => {});
process.stderr.on("error", () => {});

const emit = (frame) => writeOut(JSON.stringify(frame) + "\n");

// The SDK settles some promises nothing awaits. These are its own recovery and
// must not end the agent: a final frame written to a stream a cancel already
// closed, its stall detector aborting a request, and a shell spawn it already
// reported to the tool call.
const shellSpawnMarkers = ["dump_zsh_state", "dump_bash_state", "__CURSOR_SANDBOX_ENV_RESTORE"];

function benignSdkRejection(reason) {
  if (!(reason instanceof Error)) return false;
  if (reason.name === "WriteIterableClosedError") return true;
  if (reason.name === "ConnectError" && reason.cause?.code === "ERR_STREAM_WRITE_AFTER_END") return true;
  if (reason.name === "AbortError" && /^\s+at (?:\S+\.)?onStall\b/m.test(reason.stack ?? "")) return true;
  return (
    typeof reason.syscall === "string" &&
    reason.syscall.startsWith("spawn") &&
    Array.isArray(reason.spawnargs) &&
    reason.spawnargs.some((arg) => typeof arg === "string" && shellSpawnMarkers.some((m) => arg.includes(m)))
  );
}

// Node prints the throwing source line first, which for the minified SDK fills
// the stderr tail the backend reports; the message and stack go first instead.
function fatal(kind, err) {
  console.error(`cursor sdk ${kind}: ${err instanceof Error ? (err.stack ?? errorText(err)) : String(err)}`);
  process.exit(1);
}

process.on("unhandledRejection", (reason) => {
  if (benignSdkRejection(reason)) {
    console.error(`cursor sdk: ignored ${errorText(reason)}`);
    return;
  }
  fatal("unhandled rejection", reason);
});
process.on("uncaughtException", (err) => fatal("uncaught exception", err));

const sdkDir = process.env.GRASP_CURSOR_SDK_DIR || "/opt/grasp/cursor-sdk";
const sdk = createRequire(`${sdkDir}/package.json`)("@cursor/sdk");

let agent;
let agentOptions;
let catalog = [];
let cwd;
// The running turn: the run started by send, then each follow-up run the
// server queued from a steer. The turn ends when the last of them ends.
let turn;

function errorText(err) {
  if (err === undefined || err === null) return "";
  if (typeof err === "string") return err;
  const code = err.code ? ` (${err.code})` : "";
  return `${err.name && err.name !== "Error" ? `${err.name}: ` : ""}${err.message ?? String(err)}${code}`;
}

async function open({ agentId, cwd: dir, model, mcpServers, apiKey, instructionsDir, platformTools }) {
  catalog = platformTools ?? [];
  cwd = dir;
  agentOptions = {
    apiKey,
    model,
    // The platform has no one to answer the agent's own questions.
    disallowedTools: ["askQuestion"],
    ...(mcpServers && Object.keys(mcpServers).length > 0 ? { mcpServers } : {}),
    local: {
      cwd: dir,
      ...(instructionsDir ? { dirs: [instructionsDir] } : {}),
      // Team, MDM and plugin settings sync from the account at start and can
      // block the first turn; project rules and the user's config still load.
      settingSources: ["project", "user"],
      enableAgentRetries: true,
      onConnectionStateChange: (state) => emit({ type: "connection", ...state }),
    },
  };
  let resumeError;
  if (agentId) {
    try {
      agent = await sdk.Agent.resume(agentId, agentOptions);
      return { agentId: agent.agentId, ...(typeof agent.summarize === "function" ? { compact: true } : {}), resumed: true };
    } catch (err) {
      resumeError = errorText(err);
    }
  }
  agent = await sdk.Agent.create(agentOptions);
  return { agentId: agent.agentId, ...(typeof agent.summarize === "function" ? { compact: true } : {}), resumed: false, ...(resumeError ? { resumeError } : {}) };
}

// checkpointed reports whether the run reached the conversation: Cursor keeps
// a stopped run only from its first checkpoint on.
async function checkpointed(runId) {
  try {
    const platform = await sdk.createAgentPlatform({ workspaceRef: cwd });
    const run = await platform.store.getRun(agent.agentId, runId);
    const latest = run?.latestCheckpointRef?.blobId;
    return latest !== undefined && latest !== run?.startCheckpointRef?.blobId;
  } catch {
    return undefined;
  }
}

function addUsage(a, b) {
  if (!a) return { ...b };
  const out = { ...a };
  for (const [k, v] of Object.entries(b)) if (typeof v === "number") out[k] = (out[k] ?? 0) + v;
  return out;
}

function follow(t, run) {
  t.runs.push(run);
  t.current = run;
  run
    .wait()
    .then(
      (result) => ({ result }),
      (err) => ({ error: err }),
    )
    .then(async ({ result, error }) => {
      if (result?.usage) t.usage = addUsage(t.usage, result.usage);
      if (t.current !== run) return;
      const status = error ? "error" : result.status;
      const frame = { type: "run_end", runId: run.id, status };
      if (t.usage) frame.usage = t.usage;
      const err = error ?? result.error;
      if (err) frame.error = errorText(err);
      if (status === "cancelled") {
        const kept = await checkpointed(run.id);
        if (kept !== undefined) frame.checkpointed = kept;
      }
      endTurn(t);
      emit(frame);
    });
}

async function startRun(message, options) {
  try {
    return await agent.send(message, options);
  } catch (err) {
    // This process runs one turn at a time, so a persisted active run here
    // was left by a bridge that died mid-turn and would block the Agent for
    // good. The SDK's force send expires it.
    if (!/already has active run/.test(err?.message ?? "")) throw err;
    return agent.send(message, { ...options, local: { ...options.local, force: true } });
  }
}

const unavailable = () => ({ isError: true, content: [{ type: "text", text: "tool unavailable" }] });

function endTurn(t) {
  if (turn === t) turn = undefined;
  for (const resolve of t.pending?.values() ?? []) resolve(unavailable());
  t.pending?.clear();
}

// These closures are owned by a single send, including its queued steers.
// A delayed SDK invocation must never look up a replacement turn's binding.
function customTools(t) {
  return Object.fromEntries(catalog.map(({ name, description, inputSchema }) => [name, {
    description: "grasp-tool: " + description,
    inputSchema,
    execute(args) {
      if (turn !== t || t.cancelled) return unavailable();
      const callId = ++t.seq;
      return new Promise((resolve) => {
        t.pending.set(callId, resolve);
        emit({ type: "platform_call", binding: t.binding, callId, name, arguments: args });
      });
    },
  }]));
}

function platformResult({ binding, callId, result }) {
  const t = turn;
  if (!binding || t?.binding !== binding) return;
  const resolve = t.pending.get(callId);
  t.pending.delete(callId);
  resolve?.(result ?? unavailable());
}

async function send({ text, images, binding }) {
  if (!agent) throw new Error("agent is not open");
  if (turn) throw new Error("a turn is already running");
  const t = { runs: [], binding, seq: 0, pending: new Map() };
  turn = t;
  try {
    const message = images?.length ? { text, images } : text;
    const options = {
      ...(binding ? { local: { customTools: customTools(t) } } : {}),
      onDelta: ({ update }) => {
        if (turn === t) emit({ type: "delta", update });
      },
    };
    t.start = startRun(message, options);
    const run = await t.start;
    follow(t, run);
    return { runId: run.id };
  } catch (err) {
    endTurn(t);
    throw err;
  }
}

// The bridge creates only local agents. summarize requires a saved turn and
// cannot accept a steer. Consume the matching summary as well as the run end.
async function compact() {
  if (!agent || turn) throw new Error("agent unavailable");
  const t = { runs: [], compact: true };
  turn = t;
  try {
    t.start = agent.summarize();
    t.current = await t.start;
    void followSummary(t);
    return { runId: t.current.id };
  } catch (err) {
    endTurn(t);
    throw err;
  }
}

async function followSummary(t) {
  const run = t.current;
  const frame = { type: "run_end", runId: run.id, status: "unknown" };
  const end = run.wait().catch(() => ({ status: "error" }));
  try {
    for await (const message of run.stream()) {
      if (message.type !== "summary" || message.run_id !== run.id || message.agent_id !== agent.agentId) continue;
      if (message.status === "completed" || message.status === "error") {
        frame.summary = message.status;
        frame.trimmed = message.fallback === true;
      }
    }
  } catch {
    delete frame.summary;
  }
  const result = await end;
  frame.status = result.status;
  if (result.usage) frame.usage = result.usage;
  endTurn(t);
  emit(frame);
}

async function steer({ text }) {
  if (turn?.compact) return { outcome: "revert_to_followup" };
  const t = turn;
  const run = t?.current;
  if (!run) return { outcome: "no_turn" };
  if (typeof run.steer !== "function") return { outcome: "revert_to_followup" };
  const outcome = await run.steer(text);
  if (typeof outcome === "string") return { outcome };
  if (outcome?.outcome === "queued" && outcome.run) {
    if (turn !== t) return { outcome: "revert_to_followup" };
    follow(t, outcome.run);
    return { outcome: "queued" };
  }
  // A follow-up the server queued without naming its run would go unseen.
  return { outcome: "revert_to_followup" };
}

async function cancel() {
  const t = turn;
  if (!t) return false;
  t.cancelled = true;
  // An early stop follows this send (including a force retry) until the SDK
  // supplies its handle. A rejected send has no run_end to wait for.
  const run = t.current ?? await t.start.catch(() => null);
  if (!run) return false;
  try {
    await run.cancel();
  } catch (err) {
    if (run.status === "running") throw err;
  }
  return true;
}

async function models({ apiKey }) {
  return sdk.Cursor.models.list({ apiKey });
}

const handlers = { open, send, compact, steer, cancel, models };

async function handle(line) {
  let req;
  try {
    req = JSON.parse(line);
  } catch {
    return;
  }
  if (req.type === "platform_result") return platformResult(req);
  if (req.type === "close") {
    try {
      await turn?.current?.cancel();
    } catch {}
    try {
      await agent?.close();
    } catch {}
    emit({ type: "response", id: req.id, ok: true });
    process.exit(0);
  }
  const fn = handlers[req.type];
  if (!fn) {
    emit({ type: "response", id: req.id, ok: false, error: `unknown command ${req.type}` });
    return;
  }
  try {
    const data = await fn(req);
    emit({ type: "response", id: req.id, ok: true, data: data ?? null });
  } catch (err) {
    emit({ type: "response", id: req.id, ok: false, error: errorText(err) });
  }
}

const rl = createInterface({ input: process.stdin, crlfDelay: Infinity });
rl.on("line", (line) => {
  if (line.trim()) void handle(line);
});
rl.on("close", async () => {
  try {
    await agent?.close();
  } catch {}
  process.exit(0);
});
