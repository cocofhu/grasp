import { escape, layout, localized, repository } from "./layout.mjs";
import { arrow, gatewayTraces, graphicDefs, glyph } from "./home-graphics.mjs";
import { runtimeArt } from "./runtime-art.mjs";

const providers = ["e2b", "kubernetes", "docker", "cloud"];
// Agent Studio accepts these eight backends (server/internal/runtime/acp_backend.go).
export const codingTools = [
  ["codex", "Codex"], ["claude", "Claude Code"], ["cursor", "Cursor"], ["opencode", "OpenCode"],
  ["codebuddy", "CodeBuddy"], ["trae", "Trae"], ["deepseek", "DeepSeek Harness"], ["kimi", "Kimi Code"],
];
// Additional providers registered by the standalone in-sandbox bridge.
const runtimeAdapters = ["Antigravity", "DevEco", "Gemini CLI", "GitHub Copilot CLI", "Grok", "Hermes", "Kiro", "OpenClaw", "Pi", "Qoder"];
const connections = [
  ["e2b-v1", "E2B_GATEWAY_KEY"], ["k8s-v1", "K8S_GATEWAY_KEY"],
  ["docker-v1", "DOCKER_GATEWAY_KEY"], ["cloud-v1", "CLOUD_GATEWAY_KEY"],
];
const storyModes = ["solo", "preview", "ssh"];
const copy = {
  "zh-CN": {
    title: "Grasp · 代码和数据不出你的云",
    description: "自托管 Grasp，在 E2B（含腾讯云 Agent Sandbox）、Kubernetes、Docker 或兼容网关的云沙箱上运行 Coding Agent。",
    tencent: ["腾讯云", "已支持 Agent Sandbox（AGS）"], tencentGuide: "腾讯云 AGS 接入指南",
    headline: ["代码和数据，", "不出你的云。"],
    intro: "在你的基础设施上自托管运行 Coding Agent。Agent 在隔离沙箱中编写并测试代码，你随时审查或接管。",
    deploy: "部署 Grasp", explore: "了解工作方式",
    boundary: {
      label: "Grasp 的部署边界：你通过浏览器或本地 IDE 接入，控制面、沙箱、代码仓库、模型服务、凭据与审计日志均保留在你的云内。",
      cloud: "你的云", you: ["你", "浏览器 · 本地 IDE"], crossing: "界面与 SSH", core: "控制面",
      nodes: [["沙箱", "E2B · 腾讯云 AGS · K8s · Docker"], ["代码仓库", "克隆、修改、测试"], ["模型服务", "自主指定的 API 地址"], ["凭据与审计", "加密存储，操作留痕"]],
    },
    bounds: {
      eyebrow: "部署边界", title: ["代码、模型与凭据，", "全部留在你的云内。"],
      items: [
        ["代码与工作区", "代码仓库直接克隆至你的沙箱，编辑、构建和测试都在沙箱内完成。", "仓库与授权", "/help/repositories/"],
        ["运行环境", "沙箱运行在你的 E2B、腾讯云 Agent Sandbox、Kubernetes 或 Docker 环境中。", "沙箱网关", "/help/gateway/"],
        ["模型调用", "自主配置 API Base URL，所有模型请求直连你指定的服务或内网网关。", "凭据与模型组", "/help/agents-models/#credentials"],
        ["凭据与审计", "凭据使用你的主密钥加密保存，审批链接的创建、使用与吊销均记入审计日志。", "审计日志", "/help/tracking/#audit"],
      ],
      facts: [["8", "款原生编码工具，另扩展 10 种适配"], ["4", "类沙箱运行时后端"], ["MIT", "开源许可，支持完整自托管"]],
    },
    boardImage: "/assets/home-board-zh.webp", boardAlt: "Grasp 看板：运行中的 Agent 任务、等待人工处理的审批和最近完成的执行。",
    tools: "编码工具", toolGuide: "配置模型组", moreTools: "查看其余 10 种适配",
    adapterNote: "以下工具通过沙箱内桥接运行时扩展支持，需在沙箱中安装对应 CLI 并配置凭据。", adapterGuide: "接入说明",
    backends: [["E2B", "E2B 部署指南"], ["Kubernetes", "Kubernetes 部署指南"], ["Docker", "Docker 部署指南"], ["公有云沙箱", "公有云接入契约"]],
    access: "云端开发工作区", overview: "全图", inspect: "聚焦界面细节",
    practice: ["工作方式", ["从任务下发，", "到可审查的交付。"], "在看板上统一追踪每个 Agent 的进展：它在隔离沙箱中完成编码与测试，你在实时应用预览中标注反馈，也可随时通过本地 IDE 接管同一份工作区。"],
    sandbox: "云端沙箱", changed: "改动文件", sshConnected: "已通过 Grasp SSH 网关连接到 Agent 的工作区", reply: "设置页已加上深色模式，12 项测试全部通过。可打开预览检查效果。",
    scenes: [
      ["Solo", "在持久化沙箱中编码并验证。", "发起任务后，Agent 读取代码、完成修改并运行测试，结果与改动差异实时回传。", "查看 Solo 界面"],
      ["应用预览", "在实时预览中直接标注修改点。", "选取页面元素并附带截图反馈，直接发回给 Agent 迭代调整。", "预览指南"],
      ["本地 IDE", "随时用本地 IDE 接管工作区。", "通过内置 SSH 网关直连沙箱，在本地编辑器中打开 Agent 正在使用的工作目录。", "连接指南"],
    ],
    request: "给设置页加上深色模式。", agentSteps: ["读取设置页代码", "加入深色主题与切换开关", "运行测试，12 项通过"], seeResult: "查看这次请求的页面预览",
    soloAlt: "Grasp Solo 界面中的诊断结果和修复选项。", previewAlt: "Grasp 预览中的外观设置和页面标注工具。",
    focus: [["设置页", "检查 Agent 交付的主题设置。"], ["标注", "选中页面上的元素，将意见发回给 Agent。"]],
    ssh: ["本地 IDE", "Grasp SSH 网关", "云端工作区"], close: "关闭大图",
    integrations: "对接你的运行环境。", bridge: "沙箱网关", control: "控制面", controlRole: "调度 Agent、审批与预览", choose: "选择运行环境",
    bridgeRole: "创建、连接、回收沙箱", bridgeNote: "每个网关进程运行一种驱动，控制面可登记多个网关连接",
    drivers: ["E2B 驱动", "Kubernetes 驱动", "Docker 驱动", "厂商适配"], links: ["控制 API", "会话与预览"],
    config: "配置示例", boot: "启动服务", register: "网关配置", setupTabs: "部署示例",
    switchRuntime: "运行环境", changeRuntime: "更换运行环境",
    setup: "适用于已安装 Docker 和 Compose 的 Linux 主机。", envNote: "替换为实际网关地址，并在 Grasp 服务环境中设置对应密钥。",
    handbook: "帮助中心", openSource: "开源 · MIT 许可证",
    toolsTitle: "接入你常用的编码工具。", closing: ["几分钟内，", "在你的基础设施上启动 Grasp。"], closingNote: "只需一台装好 Docker 与 Compose 的 Linux 主机。快速开始、配置项索引与常见问题都在帮助中心。",
  },
  en: {
    title: "Grasp · Your code and data never leave your cloud",
    description: "Self-host Grasp to run coding agents on E2B (including Tencent Cloud Agent Sandbox), Kubernetes, Docker, or compatible cloud sandboxes.",
    tencent: ["Tencent Cloud", "Agent Sandbox (AGS) supported"], tencentGuide: "Tencent Cloud AGS guide",
    headline: ["Your code and data", "never leave your cloud."],
    intro: "Self-host coding agents on your own infrastructure. Agents write and test code in isolated sandboxes while you review or take over at any point.",
    deploy: "Deploy Grasp", explore: "See how it works",
    boundary: {
      label: "Grasp deployment boundary: you connect through a browser or local IDE; the control plane, sandboxes, repositories, model services, credentials, and audit log all stay inside your cloud.",
      cloud: "Your cloud", you: ["You", "Browser · local IDE"], crossing: "UI and SSH", core: "Control plane",
      nodes: [["Sandboxes", "E2B · Tencent AGS · K8s · Docker"], ["Repositories", "Clone, edit, test"], ["Model services", "Your configured API base URL"], ["Credentials & audit", "Encrypted at rest, actions logged"]],
    },
    bounds: {
      eyebrow: "Deployment boundary", title: ["Code, models, and credentials", "stay inside your cloud."],
      items: [
        ["Code and workspaces", "Repositories clone directly into your sandboxes, where all edits, builds, and tests execute.", "Repositories and access", "/help/repositories/"],
        ["Sandbox runtimes", "Sandboxes run on your E2B, Tencent Cloud Agent Sandbox, Kubernetes, or Docker infrastructure.", "Sandbox gateway", "/help/gateway/"],
        ["Model requests", "Configure any compatible API base URL; model traffic goes straight to your chosen service or internal gateway.", "Credentials and model groups", "/help/agents-models/#credentials"],
        ["Credentials and audit", "Credentials are encrypted with your master key, and every approval link creation, use, and revocation is recorded.", "Audit log", "/help/tracking/#audit"],
      ],
      facts: [["8", "built-in coding CLIs, plus 10 adapters"], ["4", "sandbox runtime backends"], ["MIT", "open source and self-hosted"]],
    },
    boardImage: "/assets/home-board.webp", boardAlt: "The Grasp board: active agent runs, approvals waiting for human review, and recent completions.",
    tools: "Coding tools", toolGuide: "Configure model groups", moreTools: "10 more adapters",
    adapterNote: "These tools are supported through the in-sandbox bridge runtime and require the corresponding CLI and credentials inside the sandbox.", adapterGuide: "Integration guide",
    backends: [["E2B", "E2B deployment guide"], ["Kubernetes", "Kubernetes deployment guide"], ["Docker", "Docker deployment guide"], ["Public cloud", "Public-cloud integration contract"]],
    access: "Cloud development workspace", overview: "Overview", inspect: "Inspect interface details",
    practice: ["How it works", ["From task assignment", "to reviewable delivery."], "Track every agent on one board. It edits code and runs tests inside an isolated sandbox, while you annotate the live preview or take over the same workspace in your local IDE."],
    sandbox: "Cloud sandbox", changed: "Changed file", sshConnected: "Connected to the agent workspace through the Grasp SSH gateway", reply: "Dark mode is added to the settings page and all 12 tests pass. Open the preview to inspect the changes.",
    scenes: [
      ["Solo", "Code and test inside a persistent sandbox.", "Send a task and let the agent inspect the repo, apply changes, and run tests with live diffs and execution logs.", "View Solo interface"],
      ["App preview", "Annotate changes on the live preview.", "Select UI elements with an automatic screenshot and send targeted feedback directly back to the agent.", "Preview guide"],
      ["Local IDE", "Take over in your own IDE at any time.", "Connect through the built-in SSH gateway to open the exact working directory the agent is using.", "Connection guide"],
    ],
    request: "Add a dark mode setting.", agentSteps: ["Read the settings page", "Add a dark theme and toggle", "Run tests · 12 passed"], seeResult: "See the page preview for this request",
    soloAlt: "Performance findings and proposed fixes in the Grasp Solo interface.", previewAlt: "The Appearance settings and annotation tools in Grasp preview.",
    focus: [["Appearance", "Inspect the theme settings delivered by the agent."], ["Annotate", "Select an element on the page to send feedback back to the agent."]],
    ssh: ["Local IDE", "Grasp SSH gateway", "Cloud workspace"], close: "Close image",
    integrations: "Connect your sandbox runtimes.", bridge: "Sandbox gateway", control: "Control plane", controlRole: "Schedules agents, approvals, and previews", choose: "Choose a runtime",
    bridgeRole: "Creates, connects, and reclaims sandboxes", bridgeNote: "One driver per gateway process; register multiple gateways in the control plane.",
    drivers: ["E2B driver", "Kubernetes driver", "Docker driver", "Vendor adapter"], links: ["Control API", "Sessions and previews"],
    config: "Configuration examples", boot: "Start Grasp", register: "Gateway settings", setupTabs: "Deployment examples",
    switchRuntime: "Runtime", changeRuntime: "Change runtime",
    setup: "For Linux hosts with Docker and Compose installed.", envNote: "Replace the gateway URL and set the matching key in the Grasp server environment.",
    handbook: "Help Center", openSource: "Open source · MIT license",
    toolsTitle: "Bring the coding tools your team already uses.", closing: ["Self-hosted.", "Running on your own infrastructure."], closingNote: "Start with a Linux host running Docker and Compose. Quick start, configuration index, and troubleshooting live in the Help Center.",
  },
};

// Positions in the 1200 × 460 drawing. The dashed edge is the deployment
// boundary; only the browser and SSH cross it.
const boundaryRoutes = ["M210 230H452", "M668 230C752 230 752 90 834 90", "M668 230C752 230 752 183 834 183", "M668 230C752 230 752 277 834 277", "M668 230C752 230 752 370 834 370"];
function boundaryFigure(c, url) {
  const b = c.boundary;
  return `<figure class="boundary" role="img" aria-label="${escape(b.label)}">
    <svg class="boundary__wires" viewBox="0 0 1200 460" aria-hidden="true" focusable="false">
      ${boundaryRoutes.map((d, i) => `<path class="boundary__wire" d="${d}" pathLength="100"/><path class="boundary__pulse" d="${d}" pathLength="100" style="--delay:${(i * -.55).toFixed(2)}s"/>`).join("")}
      <circle class="boundary__gate" cx="270" cy="230" r="6"/>
    </svg>
    <div class="boundary__you" aria-hidden="true"><strong>${b.you[0]}</strong><span>${b.you[1]}</span></div>
    <span class="boundary__crossing" aria-hidden="true">${b.crossing}</span>
    <div class="boundary__inside" aria-hidden="true"><span class="boundary__label">${b.cloud}</span>
      <div class="boundary__core"><span class="origin-brand"><img src="${url("/assets/logo-mark.svg")}" width="24" height="24" alt="">Grasp</span><strong>${b.core}</strong></div>
      ${b.nodes.map(([name, detail], i) => `<div class="boundary__node" style="--row:${i}"><strong>${name}</strong><span>${detail}</span></div>`).join("")}
    </div>
  </figure>`;
}

function bounds(c, href) {
  const b = c.bounds;
  return `<section class="bounds" id="boundary" aria-labelledby="bounds-title"><div class="home-wrap">
    <header class="section-head"><p class="eyebrow">${b.eyebrow}</p><h2 id="bounds-title">${b.title.map(line => `<span>${line}</span>`).join(" ")}</h2></header>
    <ol class="bounds-list">${b.items.map(([title, text, link, route], i) => `<li><span class="bounds-index">0${i + 1}</span><h3>${title}</h3><p>${text}</p><a href="${href(route)}">${link} <span aria-hidden="true">${arrow("right")}</span></a></li>`).join("")}</ol>
    <dl class="facts">${b.facts.map(([value, label]) => `<div><dt>${value}</dt><dd>${label}</dd></div>`).join("")}</dl>
  </div></section>`;
}

function infrastructure(c, url, guides, tencentGuide) {
  return `<section class="runtime-section" id="sandbox" aria-labelledby="runtime-title"><div class="home-wrap">
    <figure class="network" data-network>
      <div class="network-heading"><h2 id="runtime-title">${c.integrations}</h2>
        <fieldset class="destinations"><legend class="sr-only">${c.choose}</legend>
          ${providers.map((id, i) => `<label class="destination"><input type="radio" name="provider" value="${id}"${id === "docker" ? " checked" : ""}><span>${c.backends[i][0]}</span></label>`).join("")}
        </fieldset>
      </div>
      <div class="network__plot" data-plot>
        ${gatewayTraces()}${gatewayTraces(true)}
        <div class="network-origin"><span class="origin-brand"><img src="${url("/assets/logo-mark.svg")}" width="24" height="24" alt="">Grasp</span>
          <strong>${c.control}</strong><small>${c.controlRole}</small></div>
        <span class="link-label link-label--in">${c.links[0]}</span><span class="link-label link-label--out">${c.links[1]}</span>
        <div class="gateway-card"><strong>${c.bridge}</strong>
          ${providers.map((id, i) => `<span class="gateway-driver" data-driver="${id}">${c.drivers[i]}</span>`).join("")}
          <small>${c.bridgeRole}</small>
        </div>
        <span class="gate-caption">${c.bridgeNote}</span>
        <div class="network-output" aria-live="polite">${providers.map((id, i) => `<div class="provider-note" data-note="${id}">
          ${runtimeArt(id)}<strong>${c.backends[i][0]}</strong><a href="${guides[i]}">${c.backends[i][1]} <span aria-hidden="true">${arrow("out")}</span></a>
          ${id === "e2b" ? `<a href="${tencentGuide}">${c.tencentGuide} <span aria-hidden="true">${arrow("out")}</span></a>` : ""}
        </div>`).join("")}</div>
      </div>
    </figure>
    ${deployment(c)}
  </div></section>`;
}

// Focus points in the 1600 × 1000 preview capture: center, scale, marker.
const previewFocus = [[.81, .45, 2.15, .961, .263], [.806, .148, 1.95, .947, .101]];
function inspection(c, image) {
  return `<div class="inspection" data-inspection>
    <div class="inspection__view">
      <a href="${image}" class="product-shot" data-enlarge aria-label="${c.previewAlt}">
        <img src="${image}" alt="${c.previewAlt}" width="1600" height="1000" loading="lazy"><span class="enlarge-indicator" aria-hidden="true">${glyph("expand")}</span>
      </a>
      <div class="inspection__markers" data-markers hidden>
        ${previewFocus.map(([, , , pinX, pinY], j) => `<button type="button" data-pin="${j + 1}" style="left:${pinX * 100}%;top:${pinY * 100}%" aria-label="${c.focus[j][0]}" title="${c.focus[j][0]}">${glyph("focus")}</button>`).join("")}
      </div>
    </div>
    <div class="inspection__controls" data-inspect-controls hidden role="group" aria-label="${c.inspect}">
      <button type="button" data-pose="0" aria-pressed="true">${c.overview}</button>
      ${previewFocus.map(([x, y, scale], j) => `<button type="button" data-pose="${j + 1}" data-x="${x}" data-y="${y}" data-scale="${scale}" data-detail="${escape(c.focus[j][1])}" aria-pressed="false">${c.focus[j][0]}</button>`).join("")}
    </div>
  </div>`;
}

// Test output appears line by line once the agent reaches its test step.
const testLines = [
  ["prompt", "$ npm test"], ["pass", "✓ settings/theme.spec.ts (5)"], ["pass", "✓ settings/toggle.spec.ts (4)"],
  ["pass", "✓ app/persist-theme.spec.ts (3)"], ["total", "Tests  12 passed (12)"], ["muted", "Duration  2.41s"],
  ["prompt gap", "$ git commit -am \"feat: dark mode\""], ["muted", "[feat/dark-mode 3f9c2a1] +42 −3"],
];
function soloTerminal() {
  return `<div class="solo-terminal" aria-hidden="true"><div class="solo-terminal__bar"><i></i><i></i><i></i><span>workspace · bash</span></div>
    <pre>${testLines.map(([kind, text], i) => `<span class="${kind.split(" ").map(k => "term-" + k).join(" ")}" style="--at:${.66 + i * .035}">${text}</span>`).join("\n")}</pre></div>`;
}

// The same working copy opened over SSH: the agent's lines are marked as added.
const tok = (kind, text) => `<b class="tok-${kind}">${text}</b>`;
const editorLines = [
  [tok("tag", "&lt;template&gt;")],
  ["  " + tok("tag", "&lt;SettingsSection") + " " + tok("attr", ":title") + "=" + tok("str", "\"t('appearance')\"") + tok("tag", "&gt;")],
  ["    " + tok("tag", "&lt;ThemePicker") + " " + tok("attr", "v-model") + "=" + tok("str", "\"theme\"") + " " + tok("tag", "/&gt;"), true],
  ["    " + tok("tag", "&lt;Toggle") + " " + tok("attr", "v-model") + "=" + tok("str", "\"followSystem\"") + tok("tag", "&gt;"), true],
  ["      {{ t('followSystem') }}", true],
  ["    " + tok("tag", "&lt;/Toggle&gt;"), true],
  ["  " + tok("tag", "&lt;/SettingsSection&gt;")],
  [tok("tag", "&lt;/template&gt;")],
  [""],
  [tok("tag", "&lt;script") + " " + tok("attr", "setup") + tok("tag", "&gt;")],
  [tok("key", "const") + " theme = " + tok("fn", "useStoredTheme") + "(" + tok("str", "'system'") + ")", true],
  [tok("key", "const") + " followSystem = " + tok("fn", "useFollowSystem") + "(theme)", true],
];
function editorScene(c) {
  let added = 0;
  return `<div class="ide-scene" aria-hidden="true">
    <div class="ide-bar"><i></i><i></i><i></i><span>SettingsView.vue</span><em>SSH: grasp-workspace</em></div>
    <div class="ide-body">
      <div class="ide-tree"><p>${c.ssh[2]}</p><span>src</span><span class="ide-in">components</span><span class="ide-in">views</span><span class="ide-in2 ide-on">SettingsView.vue</span><span class="ide-in2">BoardView.vue</span><span>package.json</span></div>
      <div class="ide-main"><pre class="ide-code">${editorLines.map(([code, isNew], i) => `<span${isNew ? ` class="ide-add" style="--at:${.12 + added++ * .09}"` : ""}><em>${i + 1}</em>${code}</span>`).join("\n")}</pre>
        <pre class="ide-term"><span class="ide-term__tab">TERMINAL</span><span><b class="tok-tag">$</b> ssh grasp-workspace</span><span class="ide-dim">${c.sshConnected}</span><span><b class="tok-str">~/workspace</b> <b class="tok-attr">(feat/dark-mode)</b> <b class="tok-tag">$</b> npm run dev<i class="ide-caret"></i></span></pre>
      </div>
    </div>
    <div class="ide-status"><span class="ide-ssh">${c.ssh[1]}</span><span>feat/dark-mode</span><span>+42 −3</span></div>
  </div>`;
}

function access(c, href, url) {
  const composer = `<div class="composer-scene"><div class="solo-chat">
    <div class="solo-head"><img src="${url("/assets/logo-mark.svg")}" width="26" height="26" alt="Grasp"><strong>Solo</strong><span>${c.sandbox}</span></div>
    <div class="composer-request"><p><span class="sr-only">${c.request}</span><span aria-hidden="true" data-typed>${c.request}</span><i class="composer-caret" aria-hidden="true"></i></p><div><span><img src="${url("/assets/coding-tools/claude.svg")}" width="18" height="18" alt=""> Claude Code</span>
    <a href="#case-preview" aria-label="${c.seeResult}" title="${c.seeResult}">${arrow("up")}</a></div></div>
    <ol class="composer-steps">${c.agentSteps.map((step, i) => `<li style="--at:${.4 + i * .08}">${step}</li>`).join("")}</ol>
    <p class="solo-diff" style="--at:.64"><span>${c.changed}</span><code>src/views/SettingsView.vue</code><b>+42</b><i>−3</i></p>
    <p class="solo-reply" style="--at:.9"><img src="${url("/assets/coding-tools/claude.svg")}" width="16" height="16" alt="">${c.reply}</p>
  </div>${soloTerminal()}</div>`;
  const graphics = [composer, inspection(c, url("/assets/home-preview.webp")), editorScene(c)];
  const links = [url("/assets/home-solo.webp"), href("/help/gateway/#preview"), href("/help/local-ide/")];
  return `<section class="evidence-band" id="solo" aria-labelledby="practice-title" data-access><div class="home-wrap access">
    <header class="section-head"><p class="eyebrow">${c.practice[0]}</p><h2 id="practice-title">${c.practice[1].map(line => `<span>${line}</span>`).join(" ")}</h2><p>${c.practice[2]}</p></header>
    <figure class="app-window"><div class="app-window__bar" aria-hidden="true"><i></i><i></i><i></i><span>grasp.example.com</span></div>
      <img src="${url(c.boardImage)}" alt="${c.boardAlt}" width="1920" height="1200" loading="lazy"></figure>
    <div class="story-flow" data-story><div class="story-stage">
      <div class="story-screen" data-screen hidden>
        <div class="story-screen__window" data-window></div>
        <nav class="story-nav" aria-label="${c.access}">${storyModes.map((id, i) =>
          `<a href="#case-${id}">${c.scenes[i][0]}</a>`).join("")}</nav>
      </div>
      <div class="story-chapters">${storyModes.map((id, i) => `<article id="case-${id}" data-interface="${id}" class="story-step" aria-labelledby="title-${id}">
        <header><p class="story-role"><span class="story-index">0${i + 1}</span>${c.scenes[i][0]}</p><h2 id="title-${id}">${c.scenes[i][1]}</h2></header>
        <div class="case-visual" data-visual="${id}">${graphics[i]}</div>
        <div class="case-detail"><p>${c.scenes[i][2]}</p><a class="text-link" href="${links[i]}"${i ? "" : ` data-enlarge data-image-alt="${c.soloAlt}" aria-label="${c.scenes[i][3]}"`}>${c.scenes[i][3]}</a></div>
      </article>`).join("")}</div>
    </div></div>
    <dialog class="product-dialog" data-image-dialog aria-label="${c.access}"><button type="button" data-close-image>${c.close}</button><img alt="" width="1600" height="1000"></dialog>
  </div></section>`;
}

function configurationSample(i) {
  const [id, key] = connections[i];
  return `<pre><code><span class="code-key">sandbox:</span>
  <span class="code-key">default_gateway:</span> ${id}
  <span class="code-key">gateways:</span>
    - <span class="code-key">id:</span> ${id}
      <span class="code-key">url:</span> https://gateway.example.test
      <span class="code-key">api_key_env:</span> ${key}
      <span class="code-key">transport:</span> gateway</code></pre>`;
}

function deployment(c) {
  return `<details class="deploy-section" id="deploy">
    <summary>${c.config}<span aria-hidden="true"></span></summary>
    <div class="deployment">
      <fieldset class="deployment__tabs"><legend class="sr-only">${c.setupTabs}</legend>
        <label><input type="radio" name="deploy-example" value="gateway" checked>${c.register}</label>
        <label><input type="radio" name="deploy-example" value="start">${c.boot}</label>
      </fieldset>
      <div class="terminal" data-snippet="start"><div class="terminal__bar">Terminal</div><pre><code><span class="code-key">git clone</span> ${repository}.git
<span class="code-key">cd</span> grasp
./start.sh -d</code></pre><p class="deployment__note">${c.setup}</p></div>
      <div class="terminal" data-snippet="gateway">
        <div class="config-picker">
          <label data-config-picker hidden>${c.switchRuntime}<select name="deploy-provider">${providers.map((id, i) => `<option value="${id}">${c.backends[i][0]}</option>`).join("")}</select></label>
          <a data-config-jump href="#sandbox">${c.changeRuntime}</a>
        </div>
        ${providers.map((id, i) => `<div data-example="${id}" class="provider-example"><div class="terminal__bar">config.yaml</div>${configurationSample(i)}</div>`).join("")}
        <p class="deployment__note">${c.envNote}</p>
      </div>
    </div>
  </details>`;
}

function closing(c, href) {
  return `<section class="closing" id="reference" aria-labelledby="closing-title"><div class="home-wrap"><div class="closing__panel">
    <div class="closing__copy"><h2 id="closing-title">${c.closing.map(line => `<span>${line}</span>`).join(" ")}</h2><p>${c.closingNote}</p>
      <div class="closing__actions"><a class="button hero-deploy" href="${href("/guide/quick-start/")}">${c.deploy}<span aria-hidden="true">${arrow("out")}</span></a><a class="text-link" href="${href("/help/")}">${c.handbook} <span aria-hidden="true">${arrow("out")}</span></a></div>
      <p class="closing__license">${c.openSource}</p></div>
    <div class="terminal closing__terminal"><div class="terminal__bar">Terminal</div><pre><code><span class="code-key">git clone</span> ${repository}.git
<span class="code-key">cd</span> grasp
./start.sh -d</code></pre></div>
  </div></div></section>`;
}

export function renderHome(locale, url) {
  const c = copy[locale];
  const href = route => url(localized(locale, route));
  const gatewayGuides = ["e2b", "kubernetes", "docker", "cloud"].map(id => href(`/help/deploy-${id}/`));
  const tencentGuide = href("/help/deploy-ags/");
  const main = `<main id="main" class="home-main">${graphicDefs()}
    <section class="hero" aria-labelledby="hero-title"><div class="home-wrap">
      <header class="hero-intro">
        <a class="hero-badge" href="${tencentGuide}"><strong>${c.tencent[0]}</strong> ${c.tencent[1]}<span aria-hidden="true">${arrow("out")}</span></a>
        <h1 id="hero-title">${c.headline.map(line => `<span>${escape(line)}</span>`).join(" ")}</h1>
        <p>${escape(c.intro)}</p>
        <div class="hero-actions"><a class="button hero-deploy" href="${href("/guide/quick-start/")}">${c.deploy}<span aria-hidden="true">${arrow("out")}</span></a>
          <a class="hero-architecture" href="#solo">${c.explore}<span aria-hidden="true">${arrow("down")}</span></a></div>
      </header>
      ${boundaryFigure(c, url)}
    </div></section>
    ${bounds(c, href)}
    ${access(c, href, url)}
    <section class="tool-rail" id="coding-tools" aria-labelledby="tools-title"><div class="home-wrap tool-rail__inner">
      <header class="tool-rail__head"><p class="eyebrow">${c.tools}</p><h2 id="tools-title">${c.toolsTitle}</h2></header>
      <div class="tool-marquee">${[0, 1, 2, 3].map(copyIndex => `<ul class="tool-logos"${copyIndex ? ' aria-hidden="true"' : ""}>${codingTools.map(([file, name]) => `<li><img${file === "kimi" ? ' class="color-mark"' : ""} src="${url("/assets/coding-tools/" + file + ".svg")}" width="25" height="25" alt="">${name}</li>`).join("")}</ul>`).join("")}</div>
      <div class="tool-links"><a href="${href("/help/agents-models/#model-groups")}">${c.toolGuide}</a><details class="tool-adapters"><summary>${c.moreTools}</summary><div class="tool-adapters__panel"><p>${c.adapterNote}</p><ul>${runtimeAdapters.map(name => `<li>${name}</li>`).join("")}</ul><a href="${repository}/blob/main/sandbox-gateway/sandbox/docs/BACKEND.md">${c.adapterGuide} <span aria-hidden="true">${arrow("out")}</span></a></div></details></div>
    </div></section>
    ${infrastructure(c, url, gatewayGuides, tencentGuide)}
    ${closing(c, href)}
  </main>`;
  return layout({ locale, route: localized(locale, "/"), kind: "home", title: c.title, description: c.description }, url, main);
}
