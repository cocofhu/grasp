import React from "react";
import { interpolate, useCurrentFrame, useVideoConfig } from "remotion";
import { Badge, Beam, C, Card, FONT, Hud, Icon, Lang, Logo, MONO, Node, Ripple, Scene, Step, curve, enter, inOut, lit, ramp } from "../kit";

const T = {
  zh: {
    label: "Grasp · 一次 Agent 回合", browser: "浏览器", browserSub: "Solo · 工作流", grasp: "Grasp 控制面", modules: ["编排引擎", "Artifact MCP", "Token 账本"],
    gatewaySub: "生命周期 API", creating: "创建中", created: "已创建", sandbox: "沙箱", bundle: "运行时包", verified: "sha256 已校验",
    message: "给设置页加上深色模式", artifacts: ["规格.md", "提问卡片", "预览 :5173"], reply: ["读取 Settings.vue", "编辑 theme.ts", "12 项测试通过"], tokens: "tokens",
    steps: [
      ["发起请求", "用户在 Solo 发消息，或工作流走到 Agent 节点。", "请求"],
      ["创建沙箱", "没有可用沙箱时，Grasp 让网关创建一个，并传入运行时包地址。", "创建"],
      ["启动环境", "引导程序下载并校验运行时包，再启动 backend、sshd 和 IDE。", "启动"],
      ["发起回合", "Grasp 经 WSP/1 连接 backend，backend 通过 ACP 驱动所选 CLI。", "回合"],
      ["回连 MCP", "Agent 通过 grasp-tool 提交产物、提问卡片和预览。", "MCP"],
      ["推送结果", "事件持久化后推到浏览器，Token 用量写入账本。", "推送"],
    ],
  },
  en: {
    label: "Grasp · One agent turn", browser: "Browser", browserSub: "Solo · workflows", grasp: "Grasp control plane", modules: ["Orchestration", "Artifact MCP", "Token ledger"],
    gatewaySub: "Lifecycle API", creating: "Creating", created: "Created", sandbox: "Sandbox", bundle: "Runtime bundle", verified: "sha256 verified",
    message: "Add dark mode to settings", artifacts: ["spec.md", "Question card", "Preview :5173"], reply: ["Read Settings.vue", "Edit theme.ts", "12 tests passed"], tokens: "tokens",
    steps: [
      ["Request", "A user sends a Solo message, or a workflow reaches an agent node.", "Request"],
      ["Create a sandbox", "With none available, Grasp asks the gateway for one and passes the bundle URL.", "Create"],
      ["Start the environment", "The bootstrap verifies the runtime bundle, then starts backend, sshd and the IDE.", "Start"],
      ["Start the turn", "Grasp reaches backend over WSP/1; backend drives the chosen CLI over ACP.", "Turn"],
      ["Call back to MCP", "The agent submits artifacts, question cards and previews through grasp-tool.", "MCP"],
      ["Push results", "Events are persisted and pushed to the browser; tokens go to the ledger.", "Push"],
    ],
  },
};

const S = [0, 100, 210, 330, 450, 560];
export const TURN_FRAMES = 690;

export const Turn: React.FC<{ lang: Lang }> = ({ lang }) => {
  const t = T[lang];
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const steps: Step[] = t.steps.map(([title, body, short], i) => ({ at: S[i], title, body, short }));
  const shots = [
    { at: 0, x: 640, y: 660, s: 1.1 },
    { at: S[1], dur: 40, x: 1180, y: 600, s: 1.0 },
    { at: S[2], dur: 40, x: 1520, y: 740, s: 1.0 },
    { at: S[3], dur: 40, x: 1180, y: 700, s: 0.96 },
    { at: S[5], dur: 40, x: 760, y: 680, s: 1.06 },
    { at: 650, dur: 36, x: 960, y: 660, s: 0.86 },
  ];
  const ready = f >= S[1] + 56;
  const fly = (i: number) => {
    const p = ramp(f, S[4] + 30 + i * 10, S[4] + 74 + i * 10, inOut);
    return { left: interpolate(p, [0, 1], [1300, 680]), top: interpolate(p, [0, 1], [690 + i * 58, 640 + i * 4]), opacity: (f >= S[4] + 24 + i * 10 ? 1 : 0) * (1 - ramp(f, S[4] + 70 + i * 10, S[4] + 82 + i * 10)) };
  };
  const tokens = Math.round(interpolate(ramp(f, S[5] + 30, S[5] + 100, inOut), [0, 1], [0, 12480]));
  return (
    <Scene shots={shots} hud={<Hud label={t.label} steps={steps} end={TURN_FRAMES} />}>
      {/* links */}
      <Beam pts={curve([500, 635], [620, 635])} start={30} dur={22} comets={2} cometEvery={14} />
      <Beam pts={curve([1100, 540], [1290, 405])} start={S[1] + 10} dur={26} comets={1} />
      <Beam pts={curve([1560, 480], [1560, 560], true)} start={S[2] + 4} dur={22} comets={1} />
      <Beam pts={curve([1100, 700], [1300, 700])} start={S[3] + 10} dur={24} comets={3} cometEvery={12} />
      <Beam pts={[[1300, 830], [1200, 830], [1180, 690], [1100, 690]]} start={S[4] + 6} dur={30} color={C.blue} color2="#6fd3ff" comets={3} cometEvery={12} />
      <Beam pts={[[620, 760], [560, 760], [560, 690], [500, 690]]} start={S[5] + 8} dur={24} comets={3} cometEvery={12} />

      <Node x={120} y={560} w={380} h={150} start={4} icon="browser" title={t.browser} sub={t.browserSub} glow={lit(f, 0, 60) + lit(f, S[5] + 26, 680)} />
      {f >= S[5] + 20 && (
        <Card x={120} y={740} w={380} h={200} start={S[5] + 20}>
          <div style={{ padding: "18px 22px" }}>
            {t.reply.map((r, i) => f >= S[5] + 30 + i * 12 && <div key={r} style={{ display: "flex", alignItems: "center", gap: 10, padding: "6px 0", fontSize: 19, color: C.text, ...enter(f, fps, S[5] + 30 + i * 12) }}><Icon name="check" size={18} color={C.mint} stroke={2.6} />{r}</div>)}
            <div style={{ marginTop: 10, fontFamily: MONO, fontSize: 22, color: C.violetDeep }}>{tokens.toLocaleString("en-US")} <span style={{ fontSize: 16, color: C.faint }}>{t.tokens}</span></div>
          </div>
        </Card>
      )}
      <Card x={110} y={420} w={400} h={96} start={10} exit={S[1] - 4} tone="violet">
        <div style={{ padding: "22px 24px", fontSize: 22, fontWeight: 600, color: C.ink }}>“{t.message}”</div>
      </Card>

      {/* Grasp */}
      <Card x={620} y={470} w={480} h={340} start={8} tone="violet" glow={lit(f, 40, S[1] + 40) + lit(f, S[3], S[3] + 50) + lit(f, S[4] + 50, S[5] + 50)}>
        <div style={{ display: "flex", alignItems: "center", gap: 18, padding: "26px 28px 10px" }}>
          <Logo name="grasp" size={58} />
          <div style={{ fontFamily: FONT, fontSize: 32, fontWeight: 600, color: C.ink }}>{t.grasp}</div>
        </div>
        <div style={{ display: "grid", gap: 12, padding: "12px 28px" }}>
          {t.modules.map((m, i) => {
            const on = [lit(f, 40, S[1] + 60) + lit(f, S[3], S[3] + 60), lit(f, S[4] + 30, S[5] + 10), lit(f, S[5] + 40, 690)][i];
            return (
              <div key={m} style={{ display: "flex", alignItems: "center", gap: 14, padding: "14px 18px", borderRadius: 16, background: "#fff", border: `1.5px solid ${on > 0.3 ? C.violet : "#e6e1f8"}`, boxShadow: on > 0.3 ? "0 0 0 5px #7a5cf21f" : "none", fontSize: 21, fontWeight: 600, color: C.text }}>
                <Icon name={["spark", "doc", "chip"][i]} size={24} />{m}
              </div>
            );
          })}
        </div>
      </Card>
      {fly(0).opacity > 0 && t.artifacts.map((a, i) => <Badge key={a} style={{ position: "absolute", ...fly(i), boxShadow: "0 12px 24px -12px rgba(60,40,160,.5)" }} bg="#fff">{a}</Badge>)}
      <Ripple x={860} y={700} at={S[4] + 80} color={C.blue} size={300} />

      {/* gateway */}
      <Node x={1290} y={330} w={540} h={150} start={S[1] - 6} icon="gateway" title="sandbox-gateway" sub={t.gatewaySub} glow={lit(f, S[1] + 30, S[2] + 30)}>
        {f >= S[1] + 28 && <Badge style={{ position: "absolute", right: 22, bottom: 20, fontSize: 17, padding: "5px 12px", ...enter(f, fps, S[1] + 28) }} color={ready ? "#13795b" : C.violetDeep} bg={ready ? "#dff6ec" : "#ede8ff"}>{ready ? "✓ " + t.created : t.creating}</Badge>}
      </Node>
      {f >= S[1] + 18 && f < S[2] + 40 && <Badge style={{ position: "absolute", left: 1110, top: 418, fontFamily: MONO, fontSize: 17, ...enter(f, fps, S[1] + 18, S[2] + 20) }} bg="#fff">POST /api/v1/sandboxes</Badge>}

      {/* sandbox */}
      <Card x={1300} y={560} w={600} h={400} start={S[2] + 14} tone="mint" glow={lit(f, S[2] + 20, S[3]) + lit(f, S[3] + 30, S[4] + 30)}>
        <div style={{ display: "flex", alignItems: "center", gap: 16, padding: "24px 26px 8px" }}>
          <Icon name="cube" size={44} color={C.mint} />
          <div style={{ fontFamily: FONT, fontSize: 30, fontWeight: 600, color: C.ink }}>{t.sandbox}</div>
        </div>
        <div style={{ margin: "10px 26px", display: "flex", alignItems: "center", gap: 12, padding: "12px 16px", borderRadius: 14, background: "#fff", border: "1px solid #c9eadc", ...enter(f, fps, S[2] + 28) }}>
          <Icon name="archive" size={24} color={C.mint} /><span style={{ fontSize: 19, fontWeight: 600 }}>{t.bundle}</span>
          {f >= S[2] + 50 && <Badge style={{ marginLeft: "auto", fontSize: 16, padding: "5px 12px", ...enter(f, fps, S[2] + 50) }} color="#13795b" bg="#dff6ec">✓ {t.verified}</Badge>}
        </div>
        <div style={{ display: "flex", gap: 10, margin: "14px 26px" }}>
          {["backend :8765", "sshd :22", "IDE :8744"].map((s, i) => (
            <div key={s} style={{ flex: 1, padding: "12px 8px", textAlign: "center", borderRadius: 12, background: "#fff", border: `1.5px solid ${i === 0 && lit(f, S[3] + 20, S[4]) > 0.3 ? C.violet : "#cfeadf"}`, fontFamily: MONO, fontSize: 16, color: C.text, whiteSpace: "nowrap", ...enter(f, fps, S[2] + 62 + i * 8) }}>
              {f >= S[2] + 72 + i * 8 ? "✓ " : ""}{s}
            </div>
          ))}
        </div>
        <div style={{ display: "flex", gap: 14, margin: "22px 26px 0", alignItems: "center" }}>
          {["claude", "codex", "cursor", "opencode"].map((l, i) => {
            const on = i === 0 ? lit(f, S[3] + 40, S[4] + 40) : 0;
            return <div key={l} style={{ width: 66, height: 66, borderRadius: 18, display: "grid", placeItems: "center", background: "#fff", border: `1.5px solid ${on > 0.3 ? C.violet : "#d9eee6"}`, boxShadow: on > 0.3 ? `0 0 0 6px #7a5cf226, 0 0 30px #7a5cf266` : "none", opacity: i === 0 ? 1 : 0.55, ...enter(f, fps, S[2] + 80 + i * 5) }}><Logo name={l} size={38} /></div>;
          })}
          <span style={{ fontFamily: MONO, fontSize: 18, color: C.sub, marginLeft: 6 }}>ACP</span>
        </div>
      </Card>
      {f >= S[3] + 6 && f < S[4] && <Badge style={{ position: "absolute", left: 1118, top: 640, fontFamily: MONO, fontSize: 17, ...enter(f, fps, S[3] + 6, S[4] - 14) }} bg="#fff">WSP/1</Badge>}
      <Ripple x={1360} y={860} at={S[3] + 40} />
    </Scene>
  );
};
