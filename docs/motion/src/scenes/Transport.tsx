import React from "react";
import { useCurrentFrame, useVideoConfig } from "remotion";
import { Badge, Beam, C, Card, FONT, Hud, Icon, Lang, Logo, MONO, Node, Scene, Step, curve, enter, lit } from "../kit";

const T = {
  zh: {
    label: "Grasp · 沙箱连接方式", zone: "沙箱所在网络", grasp: "Grasp", graspSub: "控制面", gatewaySub: "生命周期 · v2 通道", sandbox: "沙箱",
    ports: ["SSH :22", "会话 :8765", "IDE :8744", "CDP :9222", "VNC :6080"], lifecycle: "生命周期 API", direct: "direct · 默认", tunnel: "v2 认证通道 · Bearer", listen: "本地监听，转发现有连接",
    warn: "Grasp 必须能访问这个网络", ok: "Grasp 不需要直接访问沙箱",
    steps: [
      ["direct：直连端点", "网关只管创建和回收，Grasp 直接连沙箱返回的端口。", "direct"],
      ["gateway：经网关转发", "所有数据走网关的 v2 认证 TCP 通道，适合沙箱在另一个网络。", "gateway"],
    ],
  },
  en: {
    label: "Grasp · Sandbox transports", zone: "Sandbox network", grasp: "Grasp", graspSub: "Control plane", gatewaySub: "Lifecycle · v2 channel", sandbox: "Sandbox",
    ports: ["SSH :22", "Session :8765", "IDE :8744", "CDP :9222", "VNC :6080"], lifecycle: "Lifecycle API", direct: "direct · default", tunnel: "Authenticated v2 · bearer", listen: "Local listeners relay existing calls",
    warn: "Grasp must reach this network", ok: "Grasp never dials sandboxes",
    steps: [
      ["direct: dial endpoints", "The gateway only creates and reclaims; Grasp dials the returned ports.", "direct"],
      ["gateway: relay through it", "All data uses the gateway's authenticated v2 TCP channel, for remote networks.", "gateway"],
    ],
  },
};

const S = [0, 240];
export const TRANSPORT_FRAMES = 500;
const PY = [706, 758, 810, 862, 914];
const PORT_COLORS = ["#7a5cf2", "#4f8ff7", "#1fbf8f", "#f2a33a", "#e46fb5"];

export const Transport: React.FC<{ lang: Lang }> = ({ lang }) => {
  const t = T[lang];
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const steps: Step[] = t.steps.map(([title, body, short], i) => ({ at: S[i], title, body, short }));
  const gateway = f >= S[1];
  const shots = [
    { at: 0, x: 1000, y: 660, s: 0.9 },
    { at: 120, dur: 60, x: 900, y: 690, s: 0.98 },
    { at: S[1], dur: 40, x: 1000, y: 640, s: 0.92 },
    { at: 380, dur: 60, x: 1080, y: 680, s: 0.98 },
    { at: 470, dur: 30, x: 1000, y: 660, s: 0.9 },
  ];
  const zoneGlow = gateway ? lit(f, S[1] + 140, 520) : lit(f, 110, S[1]);
  return (
    <Scene shots={shots} hud={<Hud label={t.label} steps={steps} end={TRANSPORT_FRAMES} />}>
      {/* network boundary */}
      <div style={{ position: "absolute", left: 760, top: 340, width: 1160, height: 640, borderRadius: 40, border: `3px dashed ${gateway ? "#9bd9c2" : "#d9cdf9"}`, background: "rgba(255,255,255,.35)", boxShadow: zoneGlow ? `0 0 ${60 * zoneGlow}px ${gateway ? "#1fbf8f40" : "#f2a33a40"}` : undefined, ...enter(f, fps, 0) }}>
        <div style={{ position: "absolute", left: 30, top: 22, display: "flex", alignItems: "center", gap: 10, fontSize: 21, fontWeight: 600, color: C.sub }}><Icon name="lock" size={24} color={C.faint} />{t.zone}</div>
      </div>
      {/* direct */}
      <Beam pts={curve([520, 600], [840, 475])} start={20} dur={26} color="#9aa3b8" color2="#c0c6d6" width={3} until={S[1] - 10} />
      {PY.map((y, i) => <Beam key={`d${i}`} pts={curve([520, 650 + i * 12], [1300, y], false, 0.42)} start={50 + i * 10} dur={30} color={PORT_COLORS[i]} color2={PORT_COLORS[i]} comets={4} cometEvery={36} until={S[1] - 6} />)}
      {/* gateway */}
      <Beam pts={curve([520, 620], [840, 480])} start={S[1] + 14} dur={30} width={11} comets={6} cometEvery={22} />
      {PY.map((y, i) => <Beam key={`g${i}`} pts={curve([1120, 550], [1300, y], true, 0.6)} start={S[1] + 70 + i * 8} dur={30} color={PORT_COLORS[i]} color2={PORT_COLORS[i]} comets={3} cometEvery={34} />)}

      <Node x={120} y={540} w={400} h={170} start={4} logo="grasp" title={t.grasp} sub={t.graspSub} tone="violet" glow={lit(f, 40, 130) + lit(f, S[1] + 10, S[1] + 90)} />
      <Badge style={{ position: "absolute", left: 120, top: 736, ...enter(f, fps, 30, S[1] - 10) }}>{t.direct}</Badge>
      {gateway && <Badge style={{ position: "absolute", left: 120, top: 736, ...enter(f, fps, S[1] + 40) }} color="#13795b" bg="#dff6ec"><Icon name="code" size={18} color={C.mint} />{t.listen}</Badge>}
      {f >= 30 && f < S[1] && <Badge style={{ position: "absolute", left: 560, top: 470, fontSize: 17, ...enter(f, fps, 30, S[1] - 14) }} bg="#fff">{t.lifecycle}</Badge>}
      {gateway && <Badge style={{ position: "absolute", left: 540, top: 452, ...enter(f, fps, S[1] + 30) }} bg="#fff"><Icon name="lock" size={20} />{t.tunnel}</Badge>}

      <Node x={840} y={400} w={560} h={150} start={10} icon="gateway" title="sandbox-gateway" sub={t.gatewaySub} glow={gateway ? lit(f, S[1] + 20, 500) : lit(f, 30, 80)} />
      <Card x={1300} y={600} w={560} h={350} start={16} tone="mint" glow={lit(f, 90, S[1] - 20) + lit(f, S[1] + 110, 500)}>
        <div style={{ display: "flex", alignItems: "center", gap: 14, padding: "22px 26px 6px" }}><Icon name="cube" size={40} color={C.mint} /><span style={{ fontFamily: FONT, fontSize: 30, fontWeight: 600, color: C.ink }}>{t.sandbox}</span></div>
        {t.ports.map((p, i) => (
          <div key={p} style={{ position: "absolute", left: 22, top: PY[i] - 600 - 20, width: 300, display: "flex", alignItems: "center", gap: 12, padding: "8px 14px", borderRadius: 12, background: "#fff", border: "1px solid #cfeadf", fontFamily: MONO, fontSize: 18, color: C.text }}>
            <span style={{ width: 12, height: 12, borderRadius: 6, background: PORT_COLORS[i] }} />{p}
          </div>
        ))}
      </Card>
      {f >= 130 && f < S[1] && <Badge style={{ position: "absolute", left: 790, top: 900, ...enter(f, fps, 130, S[1] - 14) }} color="#9a5a06" bg="#fff1d6"><Icon name="lock" size={20} color={C.amber} />{t.warn}</Badge>}
      {f >= S[1] + 150 && <Badge style={{ position: "absolute", left: 790, top: 900, ...enter(f, fps, S[1] + 150) }} color="#13795b" bg="#dff6ec"><Icon name="shield" size={20} color={C.mint} />{t.ok}</Badge>}
    </Scene>
  );
};
