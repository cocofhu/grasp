import React from "react";
import { useCurrentFrame, useVideoConfig } from "remotion";
import { Badge, Beam, C, Caret, Card, Cursor, FONT, Hud, Icon, Lang, Logo, MONO, Ripple, Scene, Step, Window, curve, enter, lit, ramp, typed } from "../kit";

const T = {
  zh: {
    label: "Grasp · 快速开始", term: "终端 · Linux 主机", browser: "localhost:8080", code: "安装码", user: "用户名", pass: "密码", login: "创建管理员", setupTitle: "创建首位管理员", codeNote: "30 分钟内有效", welcome: "让 Coding Agent 在自己的云上运行。", signed: "已登录",
    healthy: "健康", firewall: "先用防火墙限制 8080 与 8899",
    steps: [
      ["准备主机", "一台装好 Git、Docker 和 Docker Compose 的 Linux 主机。", "准备"],
      ["克隆仓库", "从 GitHub 克隆 Grasp。", "克隆"],
      ["启动发布镜像", "./start.sh -d 拉取镜像，启动沙箱网关和 Grasp。", "启动"],
      ["创建首位管理员", "./start.sh setup-code 签发一次性安装码，在 localhost:8080 用它创建管理员。", "登录"],
    ],
  },
  en: {
    label: "Grasp · Quick start", term: "Terminal · Linux host", browser: "localhost:8080", code: "Installation code", user: "Username", pass: "Password", login: "Create admin", setupTitle: "Create the first admin", codeNote: "valid for 30 minutes", welcome: "Coding agents, on your own cloud.", signed: "Signed in",
    healthy: "healthy", firewall: "Firewall 8080 and 8899 first",
    steps: [
      ["Prepare the host", "A Linux host with Git, Docker and Docker Compose.", "Prepare"],
      ["Clone the repository", "Clone Grasp from GitHub.", "Clone"],
      ["Start the release images", "./start.sh -d pulls the images and starts the gateway and Grasp.", "Start"],
      ["Create the first admin", "./start.sh setup-code issues a one-time code; use it at localhost:8080 to create the admin.", "Sign in"],
    ],
  },
};

const S = [0, 110, 220, 350];
export const QUICKSTART_FRAMES = 510;
const REQS = ["Linux", "Git", "Docker", "Compose"];

export const QuickStart: React.FC<{ lang: Lang }> = ({ lang }) => {
  const t = T[lang];
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const steps: Step[] = t.steps.map(([title, body, short], i) => ({ at: S[i], title, body, short }));
  const clone = "git clone https://github.com/cocofhu/grasp.git";
  const start = "cd grasp && ./start.sh -d";
  const shots = [
    { at: 0, x: 620, y: 650, s: 1.12 },
    { at: S[1], dur: 30, x: 640, y: 660, s: 1.08 },
    { at: S[2], dur: 40, x: 900, y: 650, s: 0.96 },
    { at: S[3], dur: 40, x: 1350, y: 650, s: 1.06 },
    { at: 470, dur: 34, x: 980, y: 650, s: 0.9 },
  ];
  const clicked = S[3] + 96;
  const line = (at: number, node: React.ReactNode, key: string) => f >= at && <div key={key} style={enter(f, fps, at)}>{node}</div>;
  return (
    <Scene shots={shots} hud={<Hud label={t.label} steps={steps} end={QUICKSTART_FRAMES} />}>
      <Window x={80} y={360} w={1040} h={600} start={4} title={t.term} dark glow={lit(f, 0, S[3])}>
        <div style={{ padding: "26px 30px", fontFamily: MONO, fontSize: 21, lineHeight: 2, color: "#e9e7ff" }}>
          <div style={{ display: "flex", gap: 12, marginBottom: 14 }}>
            {REQS.map((r, i) => <Badge key={r} style={{ fontFamily: MONO, fontSize: 18, ...enter(f, fps, 16 + i * 10) }} color="#8ee6b5" bg="#ffffff12">{f >= 40 + i * 10 ? "✓" : "·"} {r}</Badge>)}
          </div>
          {f >= S[1] && <div><span style={{ color: "#8ee6b5" }}>$</span> {f < S[1] + 50 ? <>{typed(f, clone, S[1] + 4, 44)}<Caret color="#b8a6ff" h={24} /></> : clone}</div>}
          {line(S[1] + 56, <span style={{ color: "#8f8ab8" }}>Receiving objects: {Math.round(ramp(f, S[1] + 56, S[1] + 90) * 100)}%</span>, "recv")}
          {f >= S[2] && <div><span style={{ color: "#8ee6b5" }}>$</span> {f < S[2] + 28 ? <>{typed(f, start, S[2] + 2, 40)}<Caret color="#b8a6ff" h={24} /></> : start}</div>}
          {line(S[2] + 34, <span style={{ color: "#8f8ab8" }}>Pulling ghcr.io/cocofhu/grasp …</span>, "pull")}
          {line(S[2] + 60, <span style={{ color: "#8ee6b5" }}>✓ gateway  {t.healthy}  :8899</span>, "gw")}
          {line(S[2] + 78, <span style={{ color: "#8ee6b5" }}>✓ grasp    {t.healthy}  :8080</span>, "gr")}
          {line(S[2] + 96, <span style={{ color: "#ffd479" }}>! {t.firewall}</span>, "fw")}
          {line(S[3] + 2, <><span style={{ color: "#8ee6b5" }}>$</span> ./start.sh setup-code</>, "sc")}
          {line(S[3] + 14, <span style={{ color: "#b8a6ff" }}>3f9a7c0e5d…f18b52c41e · {t.codeNote}</span>, "code")}
        </div>
      </Window>
      <Beam pts={curve([1120, 640], [1260, 470])} start={S[2] + 56} dur={24} comets={2} cometEvery={14} />
      <Beam pts={curve([1120, 700], [1260, 700])} start={S[2] + 74} dur={24} comets={2} cometEvery={14} />
      <Card x={1260} y={400} w={560} h={150} start={S[2] + 54} exit={S[3] + 4} glow={lit(f, S[2] + 60, S[3])}>
        <div style={{ display: "flex", alignItems: "center", gap: 18, padding: "28px 28px" }}>
          <Icon name="gateway" size={46} />
          <div><div style={{ fontFamily: FONT, fontSize: 28, fontWeight: 600, color: C.ink }}>sandbox-gateway</div><div style={{ fontFamily: MONO, fontSize: 18, color: C.sub }}>:8899 · /healthz</div></div>
          <Badge style={{ marginLeft: "auto" }} color="#13795b" bg="#dff6ec">● {t.healthy}</Badge>
        </div>
      </Card>
      {/* Grasp card becomes the browser login window */}
      <Card x={1260} y={630} w={560} h={150} start={S[2] + 72} exit={S[3] + 4} tone="violet" glow={lit(f, S[2] + 80, S[3])}>
        <div style={{ display: "flex", alignItems: "center", gap: 18, padding: "28px 28px" }}>
          <Logo name="grasp" size={52} />
          <div><div style={{ fontFamily: FONT, fontSize: 28, fontWeight: 600, color: C.ink }}>Grasp</div><div style={{ fontFamily: MONO, fontSize: 18, color: C.sub }}>:8080 · /api/health</div></div>
          <Badge style={{ marginLeft: "auto" }} color="#13795b" bg="#dff6ec">● {t.healthy}</Badge>
        </div>
      </Card>
      <Window x={1200} y={380} w={680} h={560} start={S[3] + 4} title={t.browser} glow={lit(f, S[3] + 10, 510)}>
        {f < clicked + 8 ? (
          <div style={{ display: "grid", justifyItems: "center", paddingTop: 34 }}>
            <Logo name="grasp" size={56} />
            <div style={{ marginTop: 12, fontFamily: FONT, fontSize: 26, fontWeight: 600, color: C.ink }}>{t.setupTitle}</div>
            {[[t.code, f >= S[3] + 30 ? "3f9a7c0e…8b52c41e" : ""], [t.user, typed(f, "admin", S[3] + 50, 14)], [t.pass, "•".repeat(Math.min(12, Math.max(0, Math.floor((f - S[3] - 66) / 2))))]].map(([label, value]) => (
              <div key={label as string} style={{ width: 440, marginTop: 14 }}>
                <div style={{ fontSize: 17, color: C.sub, marginBottom: 6 }}>{label}</div>
                <div style={{ height: 50, borderRadius: 12, border: "1.5px solid #e2ddf5", background: "#fff", padding: "0 16px", display: "flex", alignItems: "center", fontFamily: MONO, fontSize: 20, color: C.ink }}>{value}</div>
              </div>
            ))}
            <div style={{ width: 440, marginTop: 22, height: 54, borderRadius: 14, display: "grid", placeItems: "center", background: "linear-gradient(135deg,#8063f4,#5a40cc)", color: "#fff", fontSize: 21, fontWeight: 600, transform: `scale(${1 - lit(f, clicked, clicked + 6) * 0.03})` }}>{t.login}</div>
          </div>
        ) : (
          <div style={{ padding: 40, ...enter(f, fps, clicked + 8) }}>
            <Badge color="#13795b" bg="#dff6ec"><Icon name="check" size={18} color={C.mint} stroke={2.6} />{t.signed} · admin</Badge>
            <div style={{ marginTop: 34, fontFamily: FONT, fontSize: 40, fontWeight: 600, color: C.ink, lineHeight: 1.25 }}>{t.welcome}</div>
            <div style={{ marginTop: 28, height: 92, borderRadius: 20, border: "1.5px solid #cfc3fb", background: "#fff", boxShadow: "0 0 0 6px #7a5cf214" }} />
          </div>
        )}
      </Window>
      <Cursor show={[S[3] + 60, clicked + 30]} keys={[{ at: S[3] + 60, x: 1700, y: 990 }, { at: clicked - 2, x: 1560, y: 900 }]} clicks={[clicked]} />
      <Ripple x={1540} y={660} at={clicked + 8} color={C.mint} size={320} />
    </Scene>
  );
};
