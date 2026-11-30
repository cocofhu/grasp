import React from "react";
import { useCurrentFrame, useVideoConfig } from "remotion";
import { Badge, Beam, C, Caret, Card, Cursor, FONT, Hud, Icon, Lang, MONO, Ripple, Scene, Step, Window, curve, enter, lit, ramp, typed } from "../kit";

const T = {
  zh: {
    label: "Grasp · 用 API 触发工作流", editor: "需求交付 · v3", tabs: ["画布", "运行", "访问 API"], create: "创建 Key", keyName: "ci-pipeline", once: "明文只显示这一次", gate: "人工确认", approve: "批准", approved: "已批准",
    requirement: "给设置页加上深色模式", terminal: "CI · 外部系统",
    steps: [
      ["创建 API Key", "发布工作流后，在「访问 API」为它创建命名 Key，明文只显示一次。", "Key"],
      ["启动运行", "POST /v1/workflows/{id}/runs 启动已发布版本，返回 run_id。", "启动"],
      ["轮询状态", "GET /v1/runs/{id} 查看状态；waiting_human 时由人在 Grasp 里处理。", "轮询"],
      ["取回产物", "列出这次运行的产物并按 ID 下载。", "产物"],
    ],
  },
  en: {
    label: "Grasp · Trigger workflows by API", editor: "Delivery · v3", tabs: ["Canvas", "Runs", "API access"], create: "Create key", keyName: "ci-pipeline", once: "Shown only once", gate: "Sign-off", approve: "Approve", approved: "Approved",
    requirement: "Add dark mode to settings", terminal: "CI · external system",
    steps: [
      ["Create an API key", "After publishing, create a named key under API access; it is shown only once.", "Key"],
      ["Start a run", "POST /v1/workflows/{id}/runs starts the published version and returns run_id.", "Start"],
      ["Poll the status", "GET /v1/runs/{id} reports status; waiting_human is handled by a person in Grasp.", "Poll"],
      ["Fetch artifacts", "List the run's artifacts and download them by ID.", "Artifacts"],
    ],
  },
};

const S = [0, 130, 270, 420];
export const API_FRAMES = 560;
const STATUSES = ["queued", "running", "waiting_human", "completed"];

export const Api: React.FC<{ lang: Lang }> = ({ lang }) => {
  const t = T[lang];
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const steps: Step[] = t.steps.map(([title, body, short], i) => ({ at: S[i], title, body, short }));
  const shots = [
    { at: 0, x: 560, y: 650, s: 1.1 },
    { at: S[1], dur: 40, x: 1380, y: 650, s: 1.04 },
    { at: S[2], dur: 40, x: 960, y: 650, s: 0.92 },
    { at: S[3], dur: 40, x: 1380, y: 650, s: 1.04 },
    { at: 530, dur: 30, x: 960, y: 650, s: 0.9 },
  ];
  const keyAt = 60;
  const approveAt = S[2] + 70;
  const statusIdx = f < S[2] + 20 ? 0 : f < S[2] + 45 ? 1 : f < approveAt + 10 ? 2 : 3;
  const post = `curl -X POST $GRASP/v1/workflows/wf_9f2/runs \\`;
  const json = lang === "zh" ? `-d '{"inputs":{"requirement":"${t.requirement}"}}'` : `-d '{"inputs":{"requirement":"${t.requirement}"}}'`;
  const line = (at: number, node: React.ReactNode, key: string, color?: string) => f >= at && <div key={key} style={{ color, ...enter(f, fps, at) }}>{node}</div>;
  return (
    <Scene shots={shots} hud={<Hud label={t.label} steps={steps} end={API_FRAMES} />}>
      <Window x={110} y={340} w={780} h={600} start={4} title={t.editor} glow={lit(f, 0, S[1]) + lit(f, S[2] + 50, S[2] + 110)}>
        <div style={{ display: "flex", gap: 6, padding: "16px 20px", borderBottom: `1px solid ${C.line}` }}>
          {t.tabs.map((name, i) => { const on = i === (f < S[2] + 30 ? 2 : 1); return <div key={name} style={{ padding: "8px 16px", borderRadius: 12, fontSize: 18, fontWeight: 600, color: on ? C.violetDeep : C.sub, background: on ? "#efeaff" : "transparent" }}>{name}</div>; })}
        </div>
        {f < S[2] + 30 ? (
          <div style={{ padding: 24 }}>
            <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
              <span style={{ fontFamily: FONT, fontSize: 26, fontWeight: 600, color: C.ink }}>API Key</span>
              <span style={{ padding: "10px 18px", borderRadius: 12, background: "linear-gradient(135deg,#8063f4,#5a40cc)", color: "#fff", fontSize: 18, fontWeight: 600, transform: `scale(${1 - lit(f, keyAt, keyAt + 6) * 0.04})` }}>+ {t.create}</span>
            </div>
            {f >= keyAt + 8 && (
              <div style={{ marginTop: 20, padding: 20, borderRadius: 18, background: "#fff", border: `1.5px solid ${f < S[1] ? C.violet : "#e6e1f8"}`, ...enter(f, fps, keyAt + 8) }}>
                <div style={{ display: "flex", alignItems: "center", gap: 10, fontSize: 20, fontWeight: 600, color: C.ink }}><Icon name="key" size={24} />{t.keyName}</div>
                <div style={{ marginTop: 12, padding: "12px 14px", borderRadius: 12, background: "#f7f6fb", fontFamily: MONO, fontSize: 18, color: C.text }}>{f < S[1] ? "cf_wf_7Hq2kM9sX4pL1vB8nR3d9a" : "cf_wf_••••••••••••••••3d9a"}</div>
                {f < S[1] && <Badge style={{ marginTop: 12, fontSize: 16, padding: "4px 12px" }} color="#7a5a10" bg="#fff1d6">{t.once}</Badge>}
              </div>
            )}
            <div style={{ marginTop: 18, fontFamily: MONO, fontSize: 16, color: C.sub }}>Authorization: Bearer cf_wf_…</div>
          </div>
        ) : (
          <div style={{ padding: 30, ...enter(f, fps, S[2] + 30) }}>
            <div style={{ display: "flex", alignItems: "center", gap: 12, fontSize: 22, fontWeight: 600, color: "#a8640b" }}><Icon name="user" size={26} color={C.amber} />{t.gate} · run_42</div>
            <div style={{ marginTop: 18, display: "flex", gap: 10 }}>{["spec.md", "page.html", "test-report.md"].map(a => <Badge key={a} style={{ fontSize: 16 }} bg="#fff">{a}</Badge>)}</div>
            <div style={{ marginTop: 28, padding: "14px 0", textAlign: "center", borderRadius: 14, background: f < approveAt + 4 ? "linear-gradient(135deg,#8063f4,#5a40cc)" : C.mint, color: "#fff", fontSize: 20, fontWeight: 600 }}>{f < approveAt + 4 ? t.approve : "✓ " + t.approved}</div>
          </div>
        )}
      </Window>
      <Cursor show={[30, 80]} keys={[{ at: 30, x: 640, y: 700 }, { at: keyAt - 2, x: 780, y: 452 }]} clicks={[keyAt]} />
      <Cursor show={[S[2] + 40, S[2] + 110]} keys={[{ at: S[2] + 40, x: 700, y: 880 }, { at: approveAt - 2, x: 520, y: 600 }]} clicks={[approveAt]} />

      <Beam pts={curve([890, 520], [960, 520])} start={S[1] - 10} dur={20} comets={2} />
      <Window x={960} y={340} w={880} h={600} start={S[1] - 16} title={t.terminal} dark glow={lit(f, S[1], S[2]) + lit(f, S[3], 560)}>
        <div style={{ padding: "22px 26px", fontFamily: MONO, fontSize: 18, lineHeight: 1.75, color: "#e9e7ff" }}>
          {f >= S[1] && <div><span style={{ color: "#8ee6b5" }}>$</span> {f < S[1] + 40 ? <>{typed(f, post, S[1], 60)}<Caret color="#b8a6ff" h={20} /></> : post}</div>}
          {line(S[1] + 40, <span>{"  "}-H "Authorization: Bearer $GRASP_KEY" \</span>, "auth")}
          {line(S[1] + 52, <span>{"  "}{json}</span>, "json")}
          {line(S[1] + 76, <span>{`{"run_id":"run_42","status":"queued"}`}</span>, "resp", "#8ee6b5")}
          {line(S[2], <span><span style={{ color: "#8ee6b5" }}>$</span> curl $GRASP/v1/runs/run_42</span>, "poll")}
          {f >= S[2] + 10 && (
            <div style={{ display: "flex", gap: 10, flexWrap: "wrap", margin: "8px 0 10px", ...enter(f, fps, S[2] + 10) }}>
              {STATUSES.map((s, i) => <span key={s} style={{ padding: "4px 12px", borderRadius: 999, fontSize: 16, background: i === statusIdx ? (s === "waiting_human" ? "#f2a33a33" : s === "completed" ? "#1fbf8f33" : "#7a5cf233") : "#ffffff0d", color: i <= statusIdx ? "#fff" : "#77729f", border: `1px solid ${i === statusIdx ? "#ffffff40" : "#ffffff14"}` }}>{s}</span>)}
            </div>
          )}
          {line(S[2] + 20, <span>{`{"status":"${STATUSES[statusIdx]}"${statusIdx === 2 ? `,"current_node":"sign-off"` : ""}}`}</span>, "st", statusIdx === 3 ? "#8ee6b5" : statusIdx === 2 ? "#ffd479" : "#cfcaf5")}
          {line(S[3], <span><span style={{ color: "#8ee6b5" }}>$</span> curl $GRASP/v1/runs/run_42/artifacts</span>, "list")}
          {line(S[3] + 16, <span>{`[{"artifact_id":"a_17","name":"spec.md"}, …]`}</span>, "arts", "#cfcaf5")}
          {line(S[3] + 40, <span><span style={{ color: "#8ee6b5" }}>$</span> curl -O $GRASP/v1/artifacts/a_17/download</span>, "dl")}
          {line(S[3] + 64, <span>✓ spec.md  12.4 KB</span>, "saved", "#8ee6b5")}
        </div>
      </Window>
      <Beam pts={[[960, 760], [920, 760], [920, 640], [890, 640]]} start={S[2] + 30} dur={20} comets={2} color={C.amber} color2={C.violet} until={approveAt + 30} />
      <Ripple x={500} y={600} at={approveAt + 2} color={C.mint} size={260} />
      {f >= S[3] + 70 && (
        <Card x={1500} y={760} w={300} h={140} start={S[3] + 70}>
          <div style={{ display: "flex", alignItems: "center", gap: 14, padding: "26px 24px" }}>
            <Icon name="doc" size={42} />
            <div><div style={{ fontSize: 22, fontWeight: 600, color: C.ink }}>spec.md</div><div style={{ fontFamily: MONO, fontSize: 16, color: C.sub }}>12.4 KB</div></div>
          </div>
        </Card>
      )}
    </Scene>
  );
};
