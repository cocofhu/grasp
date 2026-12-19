import React from "react";
import { interpolate, useCurrentFrame, useVideoConfig } from "remotion";
import { Badge, Beam, C, Card, Cursor, FONT, Hud, Icon, Lang, MONO, Ripple, Scene, Step, curve, enter, inOut, lit, ramp } from "../kit";

const T = {
  zh: {
    label: "Grasp · 沙箱生命周期", laneA: "Docker / Kubernetes", laneB: "E2B", coldStop: "冷停止", pause: "快照暂停",
    running: "运行中", stopping: "保存中", released: "已释放", restoring: "恢复中", paused: "已暂停", resuming: "恢复中",
    stop: "停止", archive: "工作区归档", archiveSub: "sandbox_backup · 本地或 S3", verified: "校验通过", turnEnd: "模型回合结束", idle: "空闲计时",
    snapshot: "原生快照", snapshotSub: "内存 + 磁盘", noMemory: "不含进程内存", keepMemory: "保留进程内存", tcp: "TCP 连接需重连",
    steps: [
      ["停止或到期", "Docker / K8s 只在手动停止时保存；E2B 回合结束后开始空闲计时。", "停止"],
      ["保存", "Docker / K8s 校验归档后删除容器；E2B 到期后原生快照暂停。", "保存"],
      ["再次使用", "Docker / K8s 重建并恢复最新归档；E2B 从快照恢复。", "恢复"],
      ["继续工作", "重新连接后回到运行中。只有 E2B 保留进程内存。", "继续"],
    ],
  },
  en: {
    label: "Grasp · Sandbox lifecycle", laneA: "Docker / Kubernetes", laneB: "E2B", coldStop: "Cold stop", pause: "Snapshot pause",
    running: "Running", stopping: "Saving", released: "Released", restoring: "Restoring", paused: "Paused", resuming: "Resuming",
    stop: "Stop", archive: "Workspace archive", archiveSub: "sandbox_backup · local or S3", verified: "Verified", turnEnd: "Model turn ended", idle: "Idle timer",
    snapshot: "Native snapshot", snapshotSub: "Memory + disk", noMemory: "No process memory", keepMemory: "Process memory kept", tcp: "TCP reconnects",
    steps: [
      ["Stop or expire", "Docker / K8s save only on a manual stop; E2B starts an idle timer after a turn.", "Stop"],
      ["Save", "Docker / K8s verify an archive, then delete the container; E2B pauses with a snapshot.", "Save"],
      ["Use it again", "Docker / K8s rebuild and restore the archive; E2B resumes from its snapshot.", "Restore"],
      ["Keep working", "Connections return and it runs again. Only E2B keeps process memory.", "Continue"],
    ],
  },
};

const S = [0, 160, 320, 470];
export const LIFECYCLE_FRAMES = 620;

const Machine: React.FC<{ y: number; state: string; alive: number; frozen: number; gone: number; tone: string; children?: React.ReactNode }> = ({ y, state, alive, frozen, gone, tone, children }) => {
  const f = useCurrentFrame();
  return (
    <>
      <div style={{ position: "absolute", left: 210, top: y, width: 420, height: 230, borderRadius: 26, border: "3px dashed #cfc9e6", opacity: gone * 0.9 }} />
      <div style={{
        position: "absolute", left: 210, top: y, width: 420, height: 230, borderRadius: 26, overflow: "hidden",
        background: frozen > 0.5 ? "linear-gradient(160deg,#eef4ff,#dde8ff)" : "linear-gradient(160deg,#ffffff,#f6f4ff)",
        border: `1.5px solid ${frozen > 0.5 ? "#a9c4f7" : "#ddd6f6"}`, boxShadow: "0 30px 60px -30px rgba(40,28,120,.35)",
        opacity: 1 - gone, transform: `scale(${1 - gone * 0.12}) translateY(${gone * 20}px)`, filter: `blur(${gone * 10}px)`,
      }}>
        <div style={{ display: "flex", alignItems: "center", gap: 14, padding: "22px 24px" }}>
          <Icon name="cube" size={40} color={frozen > 0.5 ? C.blue : tone} />
          <span style={{ fontFamily: FONT, fontSize: 28, fontWeight: 600, color: C.ink }}>sandbox-42</span>
          <Badge style={{ marginLeft: "auto", fontSize: 17, padding: "5px 12px" }} color={alive > 0.5 ? "#13795b" : frozen > 0.5 ? "#2456b8" : "#7a5a10"} bg={alive > 0.5 ? "#dff6ec" : frozen > 0.5 ? "#e2ecff" : "#fff1d6"}>
            <span style={{ width: 9, height: 9, borderRadius: 5, background: alive > 0.5 ? C.mint : frozen > 0.5 ? C.blue : C.amber }} />{state}
          </Badge>
        </div>
        <div style={{ display: "flex", gap: 10, alignItems: "flex-end", height: 90, padding: "0 26px" }}>
          {Array.from({ length: 14 }, (_, i) => {
            const h = 16 + alive * (Math.sin(f / 6 + i * 1.3) * 0.5 + 0.5) * 58;
            return <div key={i} style={{ flex: 1, height: h, borderRadius: 4, background: frozen > 0.5 ? "#a9c4f7" : alive > 0.5 ? "linear-gradient(180deg,#8b6cff,#4f8ff7)" : "#d6d2e6" }} />;
          })}
        </div>
        {frozen > 0 && <div style={{ position: "absolute", right: 24, bottom: 18, display: "flex", gap: 8, opacity: frozen }}><div style={{ width: 12, height: 34, borderRadius: 3, background: C.blue }} /><div style={{ width: 12, height: 34, borderRadius: 3, background: C.blue }} /></div>}
      </div>
      {children}
    </>
  );
};

export const Lifecycle: React.FC<{ lang: Lang }> = ({ lang }) => {
  const t = T[lang];
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const steps: Step[] = t.steps.map(([title, body, short], i) => ({ at: S[i], title, body, short }));
  const shots = [
    { at: 0, x: 820, y: 650, s: 1.0 },
    { at: S[1], dur: 50, x: 860, y: 640, s: 1.02 },
    { at: S[3], dur: 50, x: 820, y: 650, s: 1.0 },
  ];
  const AY = 380, BY = 720;
  // Docker / K8s
  const stopClick = 80;
  const gone = ramp(f, 270, 300, inOut) * (1 - ramp(f, 330, 360));
  const aAlive = f < stopClick + 4 || f > 420 ? 1 : 0;
  const aState = f < stopClick + 4 ? t.running : f < 290 ? t.stopping : f < 330 ? t.released : f < 420 ? t.restoring : t.running;
  const fileFly = (i: number, back: boolean) => {
    const a = back ? 360 + i * 9 : S[1] + 16 + i * 9;
    const p = ramp(f, a, a + 34, inOut);
    const from = back ? [1020, AY + 90] : [560, AY + 90];
    const to = back ? [560, AY + 90] : [1020, AY + 90];
    return { left: interpolate(p, [0, 1], [from[0], to[0]]), top: interpolate(p, [0, 1], [from[1], to[1]]) - Math.sin(p * Math.PI) * 70 + i * 8, opacity: f >= a && p < 1 ? 1 : 0 };
  };
  const ring = ramp(f, S[1] + 20, S[1] + 90, inOut);
  // E2B
  const hours = interpolate(ramp(f, 40, S[1], (x: number) => x), [0, 1], [0, 6]);
  const clock = `${Math.floor(hours)}:${String(Math.floor((hours % 1) * 60)).padStart(2, "0")}`;
  const flash = lit(f, S[1] + 6, S[1] + 14);
  const frozen = ramp(f, S[1] + 10, S[1] + 30) * (1 - ramp(f, S[2] + 40, S[2] + 70));
  const bState = f < S[1] + 10 ? t.running : f < S[2] + 10 ? t.paused : f < S[2] + 70 ? t.resuming : t.running;
  return (
    <Scene shots={shots} hud={<Hud label={t.label} steps={steps} end={LIFECYCLE_FRAMES} />}>
      {[[AY - 50, t.laneA, t.coldStop], [BY - 50, t.laneB, t.pause]].map(([y, name, kind], i) => (
        <Card key={i} x={120} y={y as number} w={1400} h={320} start={i * 6} style={{ background: "rgba(255,255,255,.5)" }}>
          <div style={{ position: "absolute", left: 28, top: 18, display: "flex", gap: 12, alignItems: "center" }}>
            <span style={{ fontFamily: FONT, fontSize: 22, fontWeight: 600, color: C.sub }}>{name}</span>
            <Badge style={{ fontSize: 16, padding: "4px 12px" }} bg={i ? "#e2ecff" : "#ede8ff"} color={i ? "#2456b8" : C.violetDeep}>{kind}</Badge>
          </div>
        </Card>
      ))}

      {/* Docker / K8s lane */}
      <Machine y={AY} state={aState} alive={aAlive} frozen={0} gone={gone} tone={C.violet}>
        <div style={{ position: "absolute", left: 500, top: AY + 170, padding: "8px 18px", borderRadius: 12, background: f < stopClick + 4 ? "#fff" : "#f3f1fa", border: "1px solid #e2ddf2", fontSize: 18, fontWeight: 600, color: C.sub, opacity: 1 - gone, ...enter(f, fps, 20, S[1] + 20) }}>■ {t.stop}</div>
      </Machine>
      <Cursor show={[40, 110]} keys={[{ at: 40, x: 760, y: 700 }, { at: stopClick - 2, x: 560, y: AY + 186 }]} clicks={[stopClick]} />
      <Beam pts={curve([640, AY + 115], [1000, AY + 115])} start={S[1] + 10} dur={30} until={S[2] - 20} comets={3} cometEvery={14} />
      <Beam pts={curve([1000, AY + 140], [640, AY + 140])} start={350} dur={30} until={S[3] + 20} color={C.mint} color2={C.violet} comets={3} cometEvery={14} />
      <Card x={1000} y={AY - 4} w={420} h={240} start={S[1] + 4} glow={lit(f, S[1] + 20, S[1] + 110) * 0.7 + lit(f, 350, 410) * 0.7}>
        <div style={{ display: "flex", alignItems: "center", gap: 16, padding: "24px 26px" }}>
          <div style={{ position: "relative", width: 76, height: 76 }}>
            <svg width={76} height={76} style={{ position: "absolute", transform: "rotate(-90deg)" }}><circle cx={38} cy={38} r={32} fill="none" stroke="#ece8fb" strokeWidth={7} /><circle cx={38} cy={38} r={32} fill="none" stroke={ring >= 1 ? C.mint : C.violet} strokeWidth={7} strokeLinecap="round" strokeDasharray={201} strokeDashoffset={201 * (1 - ring)} /></svg>
            <div style={{ position: "absolute", inset: 0, display: "grid", placeItems: "center" }}><Icon name={ring >= 1 ? "check" : "archive"} size={32} color={ring >= 1 ? C.mint : C.violet} stroke={2.2} /></div>
          </div>
          <div>
            <div style={{ fontFamily: FONT, fontSize: 26, fontWeight: 600, color: C.ink }}>{t.archive}</div>
            <div style={{ marginTop: 4, fontFamily: MONO, fontSize: 16, color: C.sub }}>{t.archiveSub}</div>
          </div>
        </div>
        <div style={{ display: "flex", gap: 10, padding: "0 26px" }}>
          {ring >= 1 && <Badge style={{ fontSize: 17, padding: "5px 12px", ...enter(f, fps, S[1] + 90) }} color="#13795b" bg="#dff6ec">✓ {t.verified}</Badge>}
          {f >= S[3] && <Badge style={{ fontSize: 17, padding: "5px 12px", ...enter(f, fps, S[3] + 10) }} color="#7a5a10" bg="#fff1d6">{t.noMemory}</Badge>}
        </div>
      </Card>
      {[0, 1, 2, 3].map(i => [false, true].map(back => {
        const st = fileFly(i, back);
        return st.opacity ? <div key={`${i}${back}`} style={{ position: "absolute", left: st.left, top: st.top, width: 48, height: 58, borderRadius: 10, background: "#fff", border: "1px solid #ddd6f6", display: "grid", placeItems: "center", boxShadow: "0 10px 20px -12px rgba(60,40,160,.5)" }}><Icon name="doc" size={28} /></div> : null;
      }))}
      <Ripple x={420} y={AY + 115} at={330} color={C.violet} size={320} />

      {/* E2B lane */}
      <Machine y={BY} state={bState} alive={f < S[1] + 10 || f > S[2] + 70 ? 1 : 0} frozen={frozen} gone={0} tone={C.blue} />
      <div style={{ position: "absolute", left: 210, top: BY, width: 420, height: 230, borderRadius: 26, background: "#fff", opacity: flash * 0.9, boxShadow: `0 0 ${80 * flash}px #ffffff` }} />
      <Card x={1000} y={BY - 4} w={330} h={240} start={20} exit={S[1] + 30}>
        <div style={{ padding: "22px 26px" }}>
          <Badge style={{ fontSize: 16, padding: "4px 12px" }} bg="#f3f1fa" color={C.sub}>{t.turnEnd}</Badge>
          <div style={{ display: "flex", alignItems: "center", gap: 16, marginTop: 18 }}>
            <Icon name="clock" size={52} color={C.blue} />
            <div>
              <div style={{ fontFamily: MONO, fontSize: 46, fontWeight: 500, color: C.ink }}>{clock}</div>
              <div style={{ fontSize: 17, color: C.sub }}>{t.idle} · 6:00</div>
            </div>
          </div>
        </div>
      </Card>
      <Beam pts={curve([640, BY + 115], [1000, BY + 115])} start={S[1] + 24} dur={26} color={C.blue} color2="#6fd3ff" until={S[2] - 20} comets={2} />
      <Beam pts={curve([1000, BY + 140], [640, BY + 140])} start={S[2] + 6} dur={30} color={C.blue} color2={C.mint} until={S[3] + 20} comets={3} cometEvery={12} />
      <Card x={1000} y={BY - 4} w={420} h={240} start={S[1] + 30} glow={lit(f, S[1] + 30, S[2]) * 0.6 + lit(f, S[2], S[2] + 70) * 0.6}>
        <div style={{ display: "flex", alignItems: "center", gap: 16, padding: "24px 26px" }}>
          <div style={{ width: 76, height: 76, borderRadius: 20, display: "grid", placeItems: "center", background: "#e2ecff" }}><Icon name="chip" size={40} color={C.blue} /></div>
          <div>
            <div style={{ fontFamily: FONT, fontSize: 26, fontWeight: 600, color: C.ink }}>{t.snapshot}</div>
            <div style={{ marginTop: 4, fontSize: 18, color: C.sub }}>{t.snapshotSub}</div>
          </div>
        </div>
        <div style={{ display: "flex", gap: 10, padding: "0 26px" }}>
          {f >= S[3] && <Badge style={{ fontSize: 17, padding: "5px 12px", ...enter(f, fps, S[3] + 10) }} color="#13795b" bg="#dff6ec">✓ {t.keepMemory}</Badge>}
          {f >= S[3] && <Badge style={{ fontSize: 17, padding: "5px 12px", ...enter(f, fps, S[3] + 20) }} color="#7a5a10" bg="#fff1d6">{t.tcp}</Badge>}
        </div>
      </Card>
      <Ripple x={420} y={BY + 115} at={S[2] + 66} color={C.blue} size={320} />
    </Scene>
  );
};
