import React from "react";
import { useCurrentFrame, useVideoConfig } from "remotion";
import { Badge, Beam, C, Card, Hud, Icon, Lang, MONO, Node, Ripple, Scene, Step, TEXT_FONT, Window, curve, enter, lit } from "../kit";

type Copy = {
  label: string; file: string; term: string; checksTitle: string;
  steps: [string, string, string][];
  config: [string, string?][];
  commands: [string, ("ok" | "cmd" | "dim")?][];
  topo: { icon: string; logo?: string; title: string; sub: string }[];
  links: string[];
  checks: string[];
};
type Driver = { zh: Copy; en: Copy };

const S = [0, 130, 260, 390];
export const DEPLOY_FRAMES = 540;

const DeployScene: React.FC<{ copy: Copy }> = ({ copy: t }) => {
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const steps: Step[] = t.steps.map(([title, body, short], i) => ({ at: S[i], title, body, short }));
  const shots = [
    { at: 0, x: 600, y: 650, s: 1.06 },
    { at: S[1], dur: 40, x: 1000, y: 650, s: 1.02 },
    { at: S[2], dur: 40, x: 1380, y: 650, s: 1.02 },
    { at: S[3], dur: 40, x: 760, y: 650, s: 1.0 },
    { at: 505, dur: 30, x: 960, y: 650, s: 0.92 },
  ];
  const tone = (k?: string) => k === "ok" ? "#8ee6b5" : k === "dim" ? "#9c96c9" : "#e9e7ff";
  const nodeY = (i: number) => 340 + i * 160;
  return (
    <Scene shots={shots} hud={<Hud label={t.label} steps={steps} end={DEPLOY_FRAMES} />}>
      <Window x={100} y={340} w={640} h={610} start={4} exit={S[3]} title={t.file} glow={lit(f, 0, S[1]) * 0.6}>
        <div style={{ padding: "22px 26px", fontFamily: MONO, fontSize: 19, lineHeight: 1.6 }}>
          {t.config.map(([key, value], i) => (
            <div key={key + i} style={{ display: "flex", gap: 10, padding: t.config.length > 8 ? "9px 0" : "14px 0", borderBottom: `1px dashed ${C.line}`, whiteSpace: "nowrap", overflow: "hidden", ...enter(f, fps, 14 + i * 12) }}>
              <span style={{ color: C.violetDeep, flex: "none" }}>{key}</span>
              {value && <span style={{ color: C.sub, overflow: "hidden", textOverflow: "ellipsis" }}>{value}</span>}
            </div>
          ))}
        </div>
      </Window>

      <Window x={780} y={340} w={600} h={610} start={S[1] - 8} title={t.term} dark glow={lit(f, S[1], S[2]) * 0.6}>
        <div style={{ padding: "20px 24px", fontFamily: MONO, fontSize: 19, lineHeight: 2.05 }}>
          {t.commands.map(([text, kind], i) => {
            const at = S[1] + 10 + i * 16;
            return f >= at && <div key={text + i} style={{ color: tone(kind), whiteSpace: "nowrap", overflow: "hidden", textOverflow: "ellipsis", ...enter(f, fps, at) }}>{text}</div>;
          })}
        </div>
      </Window>
      <Beam pts={curve([740, 520], [780, 520])} start={S[1]} dur={16} comets={2} cometEvery={10} />

      {t.topo.map((node, i) => (
        <Node key={node.title} x={1400} y={nodeY(i)} w={460} h={130} start={S[2] - 10 + i * 12} icon={node.icon} logo={node.logo}
          title={node.title} sub={node.sub} tone={i === 2 ? "violet" : "glass"} glow={lit(f, S[2] + 10 + i * 18, S[3]) * 0.7} />
      ))}
      {[0, 1, 2].map(i => (
        <React.Fragment key={i}>
          <Beam pts={curve([1630, nodeY(i) + 130], [1630, nodeY(i + 1)], true)} start={S[2] + 14 + i * 18} dur={18} comets={2} cometEvery={10} color={i === 2 ? C.blue : undefined} />
          {f >= S[2] + 20 + i * 18 && (
            <div style={{ position: "absolute", left: 1652, top: nodeY(i) + 133, ...enter(f, fps, S[2] + 20 + i * 18) }}>
              <Badge style={{ fontSize: 14, padding: "3px 10px", fontFamily: MONO }} bg="#f3f1fa" color={C.sub}>{t.links[i]}</Badge>
            </div>
          )}
        </React.Fragment>
      ))}
      <Beam pts={curve([1380, 520], [1400, nodeY(2) + 65])} start={S[2] + 4} dur={20} comets={2} cometEvery={12} />

      <Card x={100} y={340} w={640} h={610} start={S[3]} tone="mint" glow={lit(f, S[3], DEPLOY_FRAMES) * 0.6}>
        <div style={{ padding: "24px 28px 8px", fontFamily: TEXT_FONT, fontSize: 16, fontWeight: 600, letterSpacing: "0.08em", color: "#13795b" }}>{t.checksTitle.toUpperCase()}</div>
        {t.checks.map((check, i) => {
          const at = S[3] + 14 + i * 12;
          const done = f >= at + 8;
          return (
            <div key={check} style={{ display: "flex", alignItems: "center", gap: 14, margin: "8px 28px", padding: "13px 16px", borderRadius: 14, background: "#ffffffcc", border: "1px solid #c9eedd", ...enter(f, fps, at) }}>
              <div style={{ width: 30, height: 30, borderRadius: 15, display: "grid", placeItems: "center", background: done ? "#13795b" : "#e3f7ef", flex: "none" }}>
                {done && <Icon name="check" size={20} color="#fff" stroke={2.6} />}
              </div>
              <span style={{ fontFamily: TEXT_FONT, fontSize: 21, fontWeight: 500, color: C.ink }}>{check}</span>
            </div>
          );
        })}
      </Card>
      <Ripple x={420} y={900} at={S[3] + 14 + t.checks.length * 12} color={C.mint} size={300} />
    </Scene>
  );
};

const docker: Driver = {
  zh: {
    label: "Grasp · Docker 部署", file: "~/.config/grasp-deploy/production.env", term: "宿主机 · 仓库根目录", checksTitle: "产品验收",
    steps: [
      ["准备部署配置", "在仓库外保存环境文件：固定三个镜像版本，生成 Gateway key、加密主密钥和管理员哈希。", "配置"],
      ["校验、拉取并启动", "同一组 Compose 参数完成校验、拉取和启动，再检查两个健康接口。", "启动"],
      ["同机 host 网络", "Grasp 与 Docker 驱动网关同机运行，网关经 docker.sock 在宿主上创建沙箱容器。", "拓扑"],
      ["用真实会话验收", "确认网关就绪后，在 Grasp 里跑通一次完整会话。", "验收"],
    ],
    config: [["GRASP_IMAGE=", "ghcr.io/cocofhu/grasp:<tag>"], ["SANDBOX_IMAGE=", "…/universal-sandbox:<tag>"], ["GRASP_GATEWAY_SECRET=", "••••••••"], ["GRASP_SECRETS_KEY=", "•••••••• 保持不变"], ["GRASP_TRUSTED_PROXIES=", "127.0.0.1,::1"], ["GRASP_PUBLIC_ADVERTISE=", "https://grasp.example.com"], ["GRASP_MCP_ADVERTISE=", "http://10.20.30.10:8080"]],
    commands: [["$ docker compose … config --quiet"], ["$ docker compose … pull"], ["$ docker pull …/universal-sandbox:<tag>"], ["$ docker compose … up -d"], ["✓ grasp  gateway  running", "ok"], ["$ curl -f 127.0.0.1:8080/api/health"], ["✓ ok", "ok"], ["$ curl -fsS http://127.0.0.1:8090/readyz"], ["✓ ok", "ok"], ["$ docker compose … exec -T grasp … setup-code"]],
    topo: [{ icon: "browser", title: "HTTPS 反向代理", sub: "保留 Host · WebSocket" }, { icon: "", logo: "grasp", title: "Grasp", sub: "host 网络 · :8080" }, { icon: "gateway", title: "Docker Gateway", sub: "HTTP · docker.sock" }, { icon: "cube", title: "沙箱容器", sub: "privileged · DinD" }],
    links: ["HTTPS", "HTTP(S)", "bridge 网络"],
    checks: ["用安装码创建首位管理员", "沙箱启动，终端能执行命令", "文件在会话之间保留", "Agent 与 MCP 往返成功", "IDE 的 HTTP 和 WebSocket", "注册的应用预览", "noVNC 桌面"],
  },
  en: {
    label: "Grasp · Docker deployment", file: "~/.config/grasp-deploy/production.env", term: "Host · repository root", checksTitle: "Product checks",
    steps: [
      ["Prepare the deploy config", "Keep the env file outside the repo: pin three images and generate the Gateway key, encryption key and admin hash.", "Config"],
      ["Validate, pull and start", "One set of Compose arguments validates, pulls and starts, then both health endpoints are checked.", "Start"],
      ["One host, host network", "Grasp and the Docker Gateway share the host; the gateway creates sandbox containers through docker.sock.", "Topology"],
      ["Accept with a real session", "Once the gateway reports ready, run a full session in Grasp.", "Accept"],
    ],
    config: [["GRASP_IMAGE=", "ghcr.io/cocofhu/grasp:<tag>"], ["SANDBOX_IMAGE=", "…/universal-sandbox:<tag>"], ["GRASP_GATEWAY_SECRET=", "••••••••"], ["GRASP_SECRETS_KEY=", "•••••••• keep stable"], ["GRASP_TRUSTED_PROXIES=", "127.0.0.1,::1"], ["GRASP_PUBLIC_ADVERTISE=", "https://grasp.example.com"], ["GRASP_MCP_ADVERTISE=", "http://10.20.30.10:8080"]],
    commands: [["$ docker compose … config --quiet"], ["$ docker compose … pull"], ["$ docker pull …/universal-sandbox:<tag>"], ["$ docker compose … up -d"], ["✓ grasp  gateway  running", "ok"], ["$ curl -f 127.0.0.1:8080/api/health"], ["✓ ok", "ok"], ["$ curl -fsS http://127.0.0.1:8090/readyz"], ["✓ ok", "ok"], ["$ docker compose … exec -T grasp … setup-code"]],
    topo: [{ icon: "browser", title: "HTTPS proxy", sub: "keeps Host · WebSocket" }, { icon: "", logo: "grasp", title: "Grasp", sub: "host network · :8080" }, { icon: "gateway", title: "Docker Gateway", sub: "HTTP · docker.sock" }, { icon: "cube", title: "Sandbox container", sub: "privileged · DinD" }],
    links: ["HTTPS", "HTTP(S)", "bridge network"],
    checks: ["First admin via installation code", "Sandbox starts, terminal runs", "Files persist across sessions", "Agent and MCP round trip", "IDE over HTTP and WebSocket", "Registered app preview", "noVNC desktop"],
  },
};

const kubernetes: Driver = {
  zh: {
    label: "Grasp · Kubernetes 部署", file: "~/.config/grasp-k8s/stack.example.yaml", term: "管理机 · kubectl", checksTitle: "产品验收",
    steps: [
      ["改好清单与密钥", "复制三份示例清单到仓库外，替换域名、镜像、存储类；密钥只放进 Secret。", "清单"],
      ["先权限，再部署", "管理员创建命名空间和限定作用域的 RBAC，核对后再部署两个控制面服务。", "部署"],
      ["两个命名空间", "控制面在 grasp-system，沙箱在 grasp-sandboxes；网关用自己的 ServiceAccount 创建 Pod 和 PVC。", "拓扑"],
      ["用真实会话验收", "沙箱 PVC Bound、Pod Running 之后，在 Grasp 里跑通一次完整会话。", "验收"],
    ],
    config: [["server.public_advertise:", "https://grasp.example.com"], ["server.mcp_advertise:", "http://grasp.grasp-system.svc…:8080"], ["sandbox.pools[0].id:", "cluster"], ["sandbox_memory_mb:", "0  # 跟随网关"], ["kubernetes.image:", "…/universal-sandbox@sha256:…"], ["kubernetes.storageClass:", "fast-rwo"], ["SBGW_RUNNER_URL=", "wss://pool.example.com/runner"]],
    commands: [["$ kubectl apply -f rbac.example.yaml"], ["$ kubectl auth can-i create deployments.apps \\"], ["    -n grasp-sandboxes --as=…:sandbox-gateway", "dim"], ["yes", "ok"], ["$ kubectl -n grasp-system create secret …"], ["$ kubectl apply -f stack.example.yaml"], ["$ kubectl rollout status deployment/grasp"], ["✓ successfully rolled out", "ok"], ["$ kubectl apply -f ingress.example.yaml"], ["$ kubectl exec deployment/grasp -- … setup-code"]],
    topo: [{ icon: "browser", title: "Ingress", sub: "HTTPS · WebSocket · Host" }, { icon: "", logo: "grasp", title: "Grasp", sub: "grasp-system · 单副本 PostgreSQL" }, { icon: "gateway", title: "Kubernetes Gateway", sub: "ServiceAccount · RBAC" }, { icon: "cube", title: "沙箱 Pod + PVC", sub: "grasp-sandboxes · Runtime" }],
    links: [":8080", "HTTP(S)", "Deployment · PVC"],
    checks: ["沙箱 PVC Bound，Pod Running", "终端与文件", "Agent 与 MCP 往返成功", "IDE WebSocket", "注册的应用预览", "noVNC 桌面"],
  },
  en: {
    label: "Grasp · Kubernetes deployment", file: "~/.config/grasp-k8s/stack.example.yaml", term: "Admin machine · kubectl", checksTitle: "Product checks",
    steps: [
      ["Edit manifests and secrets", "Copy the three example manifests outside the repo, set domain, images and storage class; secrets go only in a Secret.", "Manifests"],
      ["Permissions first, then deploy", "An admin creates the namespaces and scoped RBAC, checks them, then deploys the two control-plane services.", "Deploy"],
      ["Two namespaces", "The control plane runs in grasp-system and sandboxes in grasp-sandboxes; the gateway's ServiceAccount creates Pods and PVCs.", "Topology"],
      ["Accept with a real session", "Once the sandbox PVC is Bound and the Pod Running, run one full session in Grasp.", "Accept"],
    ],
    config: [["server.public_advertise:", "https://grasp.example.com"], ["server.mcp_advertise:", "http://grasp.grasp-system.svc…:8080"], ["sandbox.pools[0].id:", "cluster"], ["sandbox_memory_mb:", "0  # follow gateway"], ["kubernetes.image:", "…/universal-sandbox@sha256:…"], ["kubernetes.storageClass:", "fast-rwo"], ["SBGW_RUNNER_URL=", "wss://pool.example.com/runner"]],
    commands: [["$ kubectl apply -f rbac.example.yaml"], ["$ kubectl auth can-i create deployments.apps \\"], ["    -n grasp-sandboxes --as=…:sandbox-gateway", "dim"], ["yes", "ok"], ["$ kubectl -n grasp-system create secret …"], ["$ kubectl apply -f stack.example.yaml"], ["$ kubectl rollout status deployment/grasp"], ["✓ successfully rolled out", "ok"], ["$ kubectl apply -f ingress.example.yaml"], ["$ kubectl exec deployment/grasp -- … setup-code"]],
    topo: [{ icon: "browser", title: "Ingress", sub: "HTTPS · WebSocket · Host" }, { icon: "", logo: "grasp", title: "Grasp", sub: "grasp-system · one replica" }, { icon: "gateway", title: "Kubernetes Gateway", sub: "ServiceAccount · RBAC" }, { icon: "cube", title: "Sandbox Pod + PVC", sub: "grasp-sandboxes · Runtime" }],
    links: [":8080", "HTTP(S)", "Deployment · PVC"],
    checks: ["Sandbox PVC Bound, Pod Running", "Terminal and files", "Agent and MCP round trip", "IDE WebSocket", "Registered app preview", "noVNC desktop"],
  },
};

const gatewayState = (lang: Lang): Copy["config"] => [
  ["SBGW_DB_DSN=", "postgres://…/gateway"],
  ["SBGW_REDIS_URL=", "redis://redis:6379/0"],
  ["SBGW_STATE_KEY=", lang === "zh" ? "独立随机密钥 · 32 字节 · Base64" : "Unique 32-byte key · Base64"],
];

const e2b: Driver = {
  zh: {
    label: "Grasp · E2B 部署", file: "gateway.e2b.yaml + .env", term: "宿主机 · 仓库根目录", checksTitle: "在目标 provider 上验收",
    steps: [
      ["写好网关配置", "配置 E2B 地址和模板。网关使用独立的 PostgreSQL 数据库、Redis 和状态密钥。", "配置"],
      ["构建模板并启动", "从 @sha256 固定的镜像构建模板，探针 guest 核对依赖和空间，结果填回配置后用 compose.e2b.yaml 启动。", "启动"],
      ["控制与回连", "Gateway 管理 E2B 资源。项目 Runner 连接本池 Gateway。", "拓扑"],
      ["验收暂停与恢复", "模板探针不替代运行验证：还要实测创建、暂停恢复和各个连接。", "验收"],
    ],
    config: [["driver:", "e2b"], ["e2b.apiURL:", "https://api.e2b.example.com"], ["e2b.sandboxURL:", "https://sandbox.e2b.example.com"], ["e2b.defaultTemplate:", "standard"], ...gatewayState("zh"), ["templates.standard.templateID:", "实际返回的 ID"], ["cpuCores · memoryMB · diskGi:", "2 · 3072 · 20"]],
    commands: [["$ python prepare-template.py \\"], ["    --image …/universal-sandbox@sha256:… \\", "dim"], ["    --alias grasp-production-v1 --name standard", "dim"], ["✓ probe guest · bootstrap · IMAGE_LEVEL · CLIs", "ok"], ["✓ workspaceAvailableBytes ≥ 20 GiB", "ok"], ["→ gatewayTemplates.standard", "dim"], ["$ docker compose --env-file … \\"], ["    -f compose.e2b.yaml up -d --build", "dim"], ["✓ Gateway ready", "ok"], ["$ docker compose … exec -T server … setup-code"]],
    topo: [{ icon: "browser", title: "浏览器", sub: "/preview/… 路径代理" }, { icon: "", logo: "grasp", title: "Grasp", sub: "host 网络 · 同一宿主" }, { icon: "gateway", title: "E2B Gateway", sub: "HTTP · 恢复记录" }, { icon: "cube", title: "E2B guest", sub: "模板 · 暂停 / 恢复" }],
    links: ["HTTPS", "HTTP(S)", "envd · traffic token"],
    checks: ["创建 guest", "暂停后恢复原 guest", "SSH 与文件", "Agent 与 MCP 往返成功", "IDE 与应用预览", "CDP 与 noVNC"],
  },
  en: {
    label: "Grasp · E2B deployment", file: "gateway.e2b.yaml + .env", term: "Host · repository root", checksTitle: "Check on the target provider",
    steps: [
      ["Write the gateway config", "Set E2B endpoints and templates. Provide a dedicated PostgreSQL database, Redis and a separate state key.", "Config"],
      ["Build the template and start", "Build from an @sha256-pinned image; a probe guest checks dependencies and space, then start with compose.e2b.yaml.", "Start"],
      ["Control and Runtime", "The Gateway manages E2B resources. Each project Runner connects to the pool Gateway separately.", "Topology"],
      ["Accept pause and resume", "The template probe is not a run check: also test create, pause and resume, and every connection.", "Accept"],
    ],
    config: [["driver:", "e2b"], ["e2b.apiURL:", "https://api.e2b.example.com"], ["e2b.sandboxURL:", "https://sandbox.e2b.example.com"], ["e2b.defaultTemplate:", "standard"], ...gatewayState("en"), ["templates.standard.templateID:", "ID from the build"], ["cpuCores · memoryMB · diskGi:", "2 · 3072 · 20"]],
    commands: [["$ python prepare-template.py \\"], ["    --image …/universal-sandbox@sha256:… \\", "dim"], ["    --alias grasp-production-v1 --name standard", "dim"], ["✓ probe guest · bootstrap · IMAGE_LEVEL · CLIs", "ok"], ["✓ workspaceAvailableBytes ≥ 20 GiB", "ok"], ["→ gatewayTemplates.standard", "dim"], ["$ docker compose --env-file … \\"], ["    -f compose.e2b.yaml up -d --build", "dim"], ["✓ Gateway ready", "ok"], ["$ docker compose … exec -T server … setup-code"]],
    topo: [{ icon: "browser", title: "Browser", sub: "/preview/… path proxy" }, { icon: "", logo: "grasp", title: "Grasp", sub: "host network · same host" }, { icon: "gateway", title: "E2B Gateway", sub: "HTTP · resume records" }, { icon: "cube", title: "E2B guest", sub: "template · pause / resume" }],
    links: ["HTTPS", "HTTP(S)", "envd · traffic token"],
    checks: ["Create a guest", "Pause, then resume the same guest", "SSH and files", "Agent and MCP round trip", "IDE and app preview", "CDP and noVNC"],
  },
};

const ags: Driver = {
  zh: {
    label: "Grasp · 接入腾讯云 AGS", file: "gateway.ags.yaml + .env", term: "构建机 · 仓库根目录", checksTitle: "在 AGS 上验收",
    steps: [
      ["写好网关配置", "设置 AGS 地域地址和沙箱工具 ID，留空 sandboxURL。网关需要 PostgreSQL、Redis 和独立状态密钥。", "配置"],
      ["构建、预热并发布", "ags.Dockerfile 给环境镜像加上 envd 并推到 TCR；prepare-ags-template.py 预热镜像、创建沙箱工具并探针验证。", "发布"],
      ["Gateway 调用 AGS", "Gateway 用 AGS API Key 管理沙箱，项目 Runner 连接本池 Gateway。", "拓扑"],
      ["验收暂停与恢复", "探针不替代运行验证：在 Grasp 里实测创建、暂停恢复和各个连接。", "验收"],
    ],
    config: [["driver:", "e2b"], ["e2b.dialect:", "tencent-ags"], ["e2b.apiURL:", "https://api.ap-guangzhou.tencentags.com"], ...gatewayState("zh"), ["templates.standard.templateID:", "sdt-xxxxxxxx"], ["cpuCores · memoryMB · diskGi:", "4 · 8192 · 19"], ["E2B_API_KEY=", "•••••••• AGS API Key"]],
    commands: [["$ docker build -f ags.Dockerfile -t …/grasp-ags:v1 ."], ["$ docker push …/grasp-ags:v1"], ["$ python prepare-ags-template.py \\"], ["    --image …:v1@sha256:… --registry-type enterprise", "dim"], ["✓ precache · digest matches", "ok"], ["✓ sandbox tool sdt-… ACTIVE", "ok"], ["✓ probe · envd 0.5.14 · 19.6 GiB free", "ok"], ["→ gatewayE2B · gatewayTemplates", "dim"], ["$ docker compose … -f compose.e2b.yaml up -d"], ["✓ Gateway ready", "ok"]],
    topo: [{ icon: "", logo: "grasp", title: "Grasp", sub: "host 网络 · 同一宿主" }, { icon: "gateway", title: "E2B Gateway", sub: "dialect: tencent-ags" }, { icon: "chip", title: "AGS 控制 API", sub: "api.<地域>.tencentags.com" }, { icon: "cube", title: "AGS 沙箱", sub: "沙箱工具 · 暂停 / 恢复" }],
    links: ["HTTP(S)", "HTTPS · API Key", "创建 · 暂停 · 恢复"],
    checks: ["创建并就绪", "暂停后恢复原沙箱", "SSH 与文件", "Agent 与 MCP 往返成功", "IDE 与应用预览", "CDP、noVNC 与桌面 MCP"],
  },
  en: {
    label: "Grasp · Tencent Cloud AGS", file: "gateway.ags.yaml + .env", term: "Build host · repository root", checksTitle: "Check on AGS",
    steps: [
      ["Write the gateway config", "Use the AGS region and sandbox tool ID. Provide PostgreSQL, Redis and a separate gateway state key.", "Config"],
      ["Build, precache and publish", "ags.Dockerfile adds envd and pushes to TCR; prepare-ags-template.py precaches, creates the sandbox tool and probes it.", "Publish"],
      ["Gateway calls AGS", "The Gateway manages AGS resources with its API key. The Runner connects to the pool Gateway.", "Topology"],
      ["Accept pause and resume", "The probe is not a run check: test create, pause and resume, and every connection in Grasp.", "Accept"],
    ],
    config: [["driver:", "e2b"], ["e2b.dialect:", "tencent-ags"], ["e2b.apiURL:", "https://api.ap-guangzhou.tencentags.com"], ...gatewayState("en"), ["templates.standard.templateID:", "sdt-xxxxxxxx"], ["cpuCores · memoryMB · diskGi:", "4 · 8192 · 19"], ["E2B_API_KEY=", "•••••••• AGS API key"]],
    commands: [["$ docker build -f ags.Dockerfile -t …/grasp-ags:v1 ."], ["$ docker push …/grasp-ags:v1"], ["$ python prepare-ags-template.py \\"], ["    --image …:v1@sha256:… --registry-type enterprise", "dim"], ["✓ precache · digest matches", "ok"], ["✓ sandbox tool sdt-… ACTIVE", "ok"], ["✓ probe · envd 0.5.14 · 19.6 GiB free", "ok"], ["→ gatewayE2B · gatewayTemplates", "dim"], ["$ docker compose … -f compose.e2b.yaml up -d"], ["✓ Gateway ready", "ok"]],
    topo: [{ icon: "", logo: "grasp", title: "Grasp", sub: "host network · same host" }, { icon: "gateway", title: "E2B Gateway", sub: "dialect: tencent-ags" }, { icon: "chip", title: "AGS control API", sub: "api.<region>.tencentags.com" }, { icon: "cube", title: "AGS sandbox", sub: "sandbox tool · pause / resume" }],
    links: ["HTTP(S)", "HTTPS · API key", "create · pause · resume"],
    checks: ["Create and become ready", "Pause, then resume the same sandbox", "SSH and files", "Agent and MCP round trip", "IDE and app preview", "CDP, noVNC and desktop MCP"],
  },
};

const cloud: Driver = {
  zh: {
    label: "Grasp · 接入公有云沙箱", file: "资源池配置", term: "控制面 · Gateway", checksTitle: "适配网关验收",
    steps: [
      ["登记资源池", "指定 Gateway 标识，为每个资源池单独设置密钥。", "资源池"],
      ["验证连接", "在 Gateway 的服务环境中检查就绪状态，再创建项目验证 Runtime。", "验证"],
      ["映射厂商 API", "Gateway 通过驱动管理云资源，沙箱中的 Runner 连接本池 Gateway。", "拓扑"],
      ["逐项验收", "用一次真实的创建、连接和清理核对平台需要的每项能力。", "验收"],
    ],
    config: [["sandbox:", ""], ["  pools:", ""], ["    - id:", "cloud"], ["      control_url:", "https://gateway.example.com"], ["      api_key_env:", "CLOUD_GATEWAY_SECRET"], ["  default_pool:", "cloud"]],
    commands: [["$ curl -fsS https://gateway.example.com/readyz"], ["✓ Gateway", "ok"], ["→ create project"], ["✓ Runtime", "ok"]],
    topo: [{ icon: "", logo: "grasp", title: "Grasp", sub: "命名连接 · cloud" }, { icon: "gateway", title: "Gateway", sub: "资源池 · cloud" }, { icon: "chip", title: "厂商沙箱 API", sub: "创建 · 查询 · 销毁" }, { icon: "cube", title: "厂商沙箱", sub: "引导程序 · 会话端点" }],
    links: ["HTTP(S)", "厂商 SDK / API", "启动 Runtime"],
    checks: ["健康检查", "创建后进入 running 并给出 session", "按标签列出", "读取日志", "删除并确认清理", "Runner 登记"],
  },
  en: {
    label: "Grasp · Public cloud sandboxes", file: "Gateway configuration", term: "Control plane · Gateway", checksTitle: "Adapter checks",
    steps: [
      ["Register the pool", "Assign an ID and a separate secret to each Gateway.", "Pool"],
      ["Verify connectivity", "Check the Gateway in its service environment and open a project to verify the Runtime.", "Check"],
      ["Map the vendor API", "The Gateway manages cloud resources. The Runner connects to the pool Gateway.", "Topology"],
      ["Check item by item", "Confirm every capability the platform needs with one real create, connect and cleanup.", "Accept"],
    ],
    config: [["sandbox:", ""], ["  pools:", ""], ["    - id:", "cloud"], ["      control_url:", "https://gateway.example.com"], ["      api_key_env:", "CLOUD_GATEWAY_SECRET"], ["  default_pool:", "cloud"]],
    commands: [["$ curl -fsS https://gateway.example.com/readyz"], ["✓ Gateway", "ok"], ["→ create project"], ["✓ Runtime", "ok"]],
    topo: [{ icon: "", logo: "grasp", title: "Grasp", sub: "named connection · cloud" }, { icon: "gateway", title: "Gateway", sub: "Resource pool · cloud" }, { icon: "chip", title: "Vendor API", sub: "create · get · delete" }, { icon: "cube", title: "Vendor sandbox", sub: "bootstrap · session endpoint" }],
    links: ["HTTP(S)", "vendor SDK / API", "start Runtime"],
    checks: ["Health check", "Create reaches running with a session", "List by label", "Read logs", "Delete and confirm cleanup", "Runner registration"],
  },
};

export const DeployDocker: React.FC<{ lang: Lang }> = ({ lang }) => <DeployScene copy={docker[lang]} />;
export const DeployKubernetes: React.FC<{ lang: Lang }> = ({ lang }) => <DeployScene copy={kubernetes[lang]} />;
export const DeployE2b: React.FC<{ lang: Lang }> = ({ lang }) => <DeployScene copy={e2b[lang]} />;
export const DeployAgs: React.FC<{ lang: Lang }> = ({ lang }) => <DeployScene copy={ags[lang]} />;
export const DeployCloud: React.FC<{ lang: Lang }> = ({ lang }) => <DeployScene copy={cloud[lang]} />;
