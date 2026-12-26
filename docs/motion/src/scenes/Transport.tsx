import React from "react";
import { useCurrentFrame, useVideoConfig } from "remotion";
import { Badge, Beam, C, Card, FONT, Hud, Icon, Lang, MONO, Node, Scene, Step, curve, enter, lit } from "../kit";

const T = {
  zh: {
    label: "Grasp · 项目沙箱", zone: "资源池", grasp: "Grasp Server", graspSub: "认证与请求路由", runnerSub: "创建、暂停、恢复与释放", sandbox: "项目 Runtime",
    services: ["SSH", "会话", "IDE", "应用预览", "远程桌面"], pool: "池控制", session: "项目服务", ready: "核对沙箱归属",
    steps: [
      ["Grasp 调用 Runner", "Grasp 通过所属池的 HTTP(S) 接口管理沙箱生命周期。", "Runner"],
      ["Runtime 建立独立连接", "项目服务通过这条连接传输，无需发布沙箱端口。", "Runtime"],
    ],
  },
  en: {
    label: "Grasp · Project sandboxes", zone: "Resource pool", grasp: "Grasp Server", graspSub: "Authentication and routing", runnerSub: "Create, pause, resume and release", sandbox: "Project Runtime",
    services: ["SSH", "Session", "IDE", "App preview", "Remote desktop"], pool: "Pool API", session: "Project services", ready: "Check allocation",
    steps: [
      ["Grasp calls the Runner", "Grasp sends lifecycle requests to the selected pool over HTTP(S).", "Runner"],
      ["Runtime opens its own connection", "Project services share the Runtime connection without publishing sandbox ports.", "Runtime"],
    ],
  },
};

const S = [0, 240];
export const TRANSPORT_FRAMES = 500;
const PY = [706, 758, 810, 862, 914];
const SERVICE_COLORS = ["#7a5cf2", "#4f8ff7", "#1fbf8f", "#f2a33a", "#e46fb5"];

export const Transport: React.FC<{ lang: Lang }> = ({ lang }) => {
  const t = T[lang];
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const steps: Step[] = t.steps.map(([title, body, short], i) => ({ at: S[i], title, body, short }));
  const runtime = f >= S[1];
  const shots = [
    { at: 0, x: 1000, y: 660, s: 0.9 },
    { at: 120, dur: 60, x: 900, y: 690, s: 0.98 },
    { at: S[1], dur: 40, x: 1000, y: 640, s: 0.92 },
    { at: 380, dur: 60, x: 1080, y: 680, s: 0.98 },
    { at: 470, dur: 30, x: 1000, y: 660, s: 0.9 },
  ];
  const zoneGlow = runtime ? lit(f, S[1] + 140, 520) : lit(f, 110, S[1]);
  return (
    <Scene shots={shots} hud={<Hud label={t.label} steps={steps} end={TRANSPORT_FRAMES} />}>
      {/* network boundary */}
      <div style={{ position: "absolute", left: 760, top: 340, width: 1160, height: 640, borderRadius: 40, border: `3px dashed ${runtime ? "#9bd9c2" : "#d9cdf9"}`, background: "rgba(255,255,255,.35)", boxShadow: zoneGlow ? `0 0 ${60 * zoneGlow}px ${runtime ? "#1fbf8f40" : "#f2a33a40"}` : undefined, ...enter(f, fps, 0) }}>
        <div style={{ position: "absolute", left: 30, top: 22, display: "flex", alignItems: "center", gap: 10, fontSize: 21, fontWeight: 600, color: C.sub }}><Icon name="lock" size={24} color={C.faint} />{t.zone}</div>
      </div>
      <Beam pts={curve([520, 600], [840, 475])} start={20} dur={30} width={7} comets={6} cometEvery={32} />
      <Beam pts={curve([1300, 775], [520, 665])} start={S[1] + 14} dur={30} width={9} color={C.mint} comets={6} cometEvery={22} />

      <Node x={120} y={540} w={400} h={170} start={4} logo="grasp" title={t.grasp} sub={t.graspSub} tone="violet" glow={lit(f, 40, 130) + lit(f, S[1] + 10, S[1] + 90)} />
      <Badge style={{ position: "absolute", left: 535, top: 430, ...enter(f, fps, 30) }} bg="#fff"><Icon name="lock" size={20} />HTTP(S) · {t.pool}</Badge>
      {runtime && <Badge style={{ position: "absolute", left: 720, top: 600, ...enter(f, fps, S[1] + 40) }} color="#13795b" bg="#dff6ec"><Icon name="lock" size={20} />WSS · {t.session}</Badge>}

      <Node x={840} y={400} w={560} h={150} start={10} icon="gateway" title="Runner" sub={t.runnerSub} glow={runtime ? lit(f, S[1] + 20, 500) : lit(f, 30, 80)} />
      <Card x={1300} y={600} w={560} h={350} start={S[1]} tone="mint" glow={lit(f, S[1] + 40, 500)}>
        <div style={{ display: "flex", alignItems: "center", gap: 14, padding: "22px 26px 6px" }}><Icon name="cube" size={40} color={C.mint} /><span style={{ fontFamily: FONT, fontSize: 30, fontWeight: 600, color: C.ink }}>{t.sandbox}</span></div>
        {t.services.map((p, i) => (
          <div key={p} style={{ position: "absolute", left: 22, top: PY[i] - 600 - 20, width: 300, display: "flex", alignItems: "center", gap: 12, padding: "8px 14px", borderRadius: 12, background: "#fff", border: "1px solid #cfeadf", fontFamily: MONO, fontSize: 18, color: C.text }}>
            <span style={{ width: 12, height: 12, borderRadius: 6, background: SERVICE_COLORS[i] }} />{p}
          </div>
        ))}
      </Card>
      {f >= S[1] + 150 && <Badge style={{ position: "absolute", left: 790, top: 900, ...enter(f, fps, S[1] + 150) }} color="#13795b" bg="#dff6ec"><Icon name="shield" size={20} color={C.mint} />{t.ready}</Badge>}
    </Scene>
  );
};
