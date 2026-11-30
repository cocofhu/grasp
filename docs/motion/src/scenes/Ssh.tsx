import React from "react";
import { useCurrentFrame, useVideoConfig } from "remotion";
import { Badge, Beam, C, Caret, Card, FONT, Hud, Icon, Lang, MONO, Node, Ripple, Scene, Step, Window, curve, enter, lit, ramp, typed } from "../kit";

const T = {
  zh: {
    label: "Grasp · 本地 IDE", ide: "VS Code · Remote-SSH", gateway: "Grasp SSH 网关", sandbox: "沙箱 sbx-42", key: "已登记的公钥", keySub: "ed25519 · MacBook",
    checks: ["公钥匹配", "有权访问 sbx-42"], idle: "E2B 空闲计时已暂停", explorer: "资源管理器", status: "SSH: sbx-42",
    steps: [
      ["用户名选择沙箱", "IDE 连接网关，用户名 sbx-<沙箱 ID> 决定连哪个沙箱。", "连接"],
      ["公钥认证", "网关核对你在 Grasp 登记的公钥，并检查访问权限。", "认证"],
      ["以 root 连入沙箱", "网关用平台自己的连接登录 sshd，公钥不写入沙箱。", "连入"],
      ["在本地编辑", "IDE 打开同一份工作区；连接期间 E2B 暂停空闲计时。", "编辑"],
    ],
  },
  en: {
    label: "Grasp · Local IDE", ide: "VS Code · Remote-SSH", gateway: "Grasp SSH gateway", sandbox: "Sandbox sbx-42", key: "Registered public key", keySub: "ed25519 · MacBook",
    checks: ["Key matches", "May access sbx-42"], idle: "E2B idle timer paused", explorer: "Explorer", status: "SSH: sbx-42",
    steps: [
      ["The user name picks the sandbox", "The IDE dials the gateway; sbx-<sandbox id> selects the sandbox.", "Connect"],
      ["Public key check", "The gateway checks the key registered in Grasp and your access.", "Auth"],
      ["Log in as root", "The gateway logs into sshd over the platform's connection; keys stay in Grasp.", "Log in"],
      ["Edit locally", "The IDE opens the same workspace; E2B pauses its idle timer meanwhile.", "Edit"],
    ],
  },
};

const S = [0, 130, 250, 360];
export const SSH_FRAMES = 500;
const FILES = ["src/", "  views/Settings.vue", "  styles/theme.ts", "package.json", "README.md"];

export const Ssh: React.FC<{ lang: Lang }> = ({ lang }) => {
  const t = T[lang];
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const steps: Step[] = t.steps.map(([title, body, short], i) => ({ at: S[i], title, body, short }));
  const cmd = "ssh sbx-42@grasp.example.com -p 2222";
  const shots = [
    { at: 0, x: 620, y: 660, s: 1.1 },
    { at: S[1], dur: 40, x: 1060, y: 620, s: 1.08 },
    { at: S[2], dur: 40, x: 1360, y: 660, s: 1.0 },
    { at: S[3], dur: 40, x: 900, y: 660, s: 0.98 },
    { at: 460, dur: 34, x: 980, y: 660, s: 0.9 },
  ];
  const keyIn = ramp(f, S[1] + 10, S[1] + 44);
  const unlocked = f >= S[1] + 56;
  return (
    <Scene shots={shots} hud={<Hud label={t.label} steps={steps} end={SSH_FRAMES} />}>
      <Beam pts={curve([800, 640], [960, 640])} start={84} dur={24} comets={3} cometEvery={14} />
      <Beam pts={curve([1260, 640], [1420, 640])} start={S[2] + 10} dur={24} comets={3} cometEvery={14} color={C.violet} color2={C.mint} />
      <Beam pts={[[1420, 690], [1300, 690], [960, 760], [800, 760]]} start={S[3] + 6} dur={30} comets={4} cometEvery={12} color={C.mint} color2={C.blue} />

      <Window x={60} y={380} w={740} h={560} start={4} title={t.ide} dark glow={lit(f, 0, 90) + lit(f, S[3] + 20, 500)}>
        <div style={{ position: "absolute", left: 0, top: 0, bottom: 40, width: 250, borderRight: "1px solid #ffffff14", padding: "18px 16px", fontFamily: MONO, fontSize: 16, color: "#b9b4e6" }}>
          <div style={{ fontSize: 14, letterSpacing: "0.1em", color: "#8f8ab8", marginBottom: 12 }}>{t.explorer.toUpperCase()}</div>
          {FILES.map((file, i) => f >= S[3] + 20 + i * 7 && <div key={file} style={{ padding: "5px 0", whiteSpace: "pre", ...enter(f, fps, S[3] + 20 + i * 7) }}>{file}</div>)}
        </div>
        <div style={{ position: "absolute", left: 270, right: 20, top: 20, fontFamily: MONO, fontSize: 18, lineHeight: 1.9, color: "#e9e7ff" }}>
          <div><span style={{ color: "#8ee6b5" }}>➜</span> {f < 84 ? <>{typed(f, cmd, 12, 30)}<Caret color="#b8a6ff" h={22} /></> : cmd}</div>
          {f >= 100 && <div style={{ color: "#8f8ab8", ...enter(f, fps, 100) }}>Connecting to grasp.example.com:2222 …</div>}
          {f >= S[2] + 40 && <div style={{ color: "#8ee6b5", ...enter(f, fps, S[2] + 40) }}>root@sbx-42:~/workspace#</div>}
        </div>
        <div style={{ position: "absolute", left: 0, right: 0, bottom: 0, height: 40, display: "flex", alignItems: "center", padding: "0 16px", background: f >= S[3] + 10 ? "#5a40cc" : "#ffffff10", fontFamily: MONO, fontSize: 15, color: "#fff" }}>
          {f >= S[3] + 10 ? `⇄ ${t.status}` : ""}
        </div>
      </Window>

      <Card x={960} y={520} w={300} h={240} start={20} tone="violet" glow={lit(f, 96, S[2] + 30)}>
        <div style={{ display: "grid", justifyItems: "center", paddingTop: 30 }}>
          <div style={{ width: 96, height: 96, borderRadius: 28, display: "grid", placeItems: "center", background: "#fff", boxShadow: "0 12px 26px -14px rgba(60,40,160,.5)" }}>
            <Icon name={unlocked ? "shield" : "lock"} size={56} color={unlocked ? C.mint : C.violet} />
          </div>
          <div style={{ marginTop: 18, fontFamily: FONT, fontSize: 25, fontWeight: 600, color: C.ink, whiteSpace: "nowrap" }}>{t.gateway}</div>
          <div style={{ fontFamily: MONO, fontSize: 17, color: C.sub }}>:2222</div>
        </div>
      </Card>
      <Ripple x={1110} y={598} at={S[1] + 52} color={C.mint} size={260} />
      {/* registered key slides in from above */}
      <div style={{ position: "absolute", left: 930, top: 330 + keyIn * 40, width: 360, opacity: (f >= S[1] + 6 ? 1 : 0) * (1 - ramp(f, S[2] + 30, S[2] + 50)) }}>
        <Card x={0} y={0} w={360} h={110} start={S[1] + 6}>
          <div style={{ display: "flex", alignItems: "center", gap: 16, padding: "22px 24px" }}>
            <Icon name="key" size={40} />
            <div><div style={{ fontSize: 22, fontWeight: 600, color: C.ink }}>{t.key}</div><div style={{ fontFamily: MONO, fontSize: 16, color: C.sub }}>{t.keySub}</div></div>
          </div>
        </Card>
      </div>
      <div style={{ position: "absolute", left: 960, top: 790, display: "grid", gap: 10 }}>
        {t.checks.map((c, i) => f >= S[1] + 60 + i * 12 && <Badge key={c} style={enter(f, fps, S[1] + 60 + i * 12)} color="#13795b" bg="#dff6ec"><Icon name="check" size={18} color={C.mint} stroke={2.6} />{c}</Badge>)}
      </div>

      <Node x={1420} y={560} w={420} h={170} start={S[2] - 10} icon="cube" title={t.sandbox} sub="sshd :22" tone="mint" glow={lit(f, S[2] + 30, S[3] + 40)} />
      {f >= S[2] + 34 && <Badge style={{ position: "absolute", left: 1290, top: 590, fontFamily: MONO, fontSize: 17, ...enter(f, fps, S[2] + 34, S[3] + 10) }} bg="#fff">root</Badge>}
      {f >= S[3] + 50 && <Badge style={{ position: "absolute", left: 1420, top: 760, ...enter(f, fps, S[3] + 50) }} color="#2456b8" bg="#e2ecff"><Icon name="clock" size={18} color={C.blue} />{t.idle}</Badge>}
    </Scene>
  );
};
