import React from "react";
import { useCurrentFrame, useVideoConfig } from "remotion";
import { Badge, Beam, C, Card, Cursor, FONT, Hud, Icon, Lang, Logo, MONO, Ripple, Scene, Step, TEXT_FONT, curve, enter, inOut, lit, ramp } from "../kit";

const T = {
  zh: {
    label: "Grasp · 工作流", board: "需求交付 · v3 · 已发布", run: "运行 #42",
    kinds: ["输入", "Agent", "人工门禁", "Agent", "Agent", "人工门禁", "输出"],
    names: ["需求", "需求澄清", "规格评审", "代码实现", "测试评审", "人工确认", "交付"],
    request: "给设置页加上深色模式", repo: "web · main",
    ask: "默认主题怎么选？", pick: "跟随系统", artifacts: ["规格.md", "计划.md", "page.html"],
    gateTitle: "等待评审", reject: "打回", approve: "批准", approved: "已批准",
    tests: ["dark-mode.spec.ts", "theme-toggle.spec.ts", "settings.spec.ts"], fail: "11 通过 · 1 失败", pass: "12 通过",
    retry: "failure · 重试 1/3", context: "带上错误上下文", sign: "人工确认", waiting: "等待你的决定",
    pr: "设置页支持深色模式", prMeta: "已创建 PR · web",
    steps: [
      ["需求进入", "输入节点带着需求和运行参数启动这次运行。", "输入"],
      ["澄清并产出规格", "一次只问一题，再写出规格、计划和页面原型。", "澄清"],
      ["人工批准", "门禁暂停运行，看完产物批准后沿 success 边继续。", "门禁"],
      ["实现并测试", "同一个沙箱里改代码，再由测试评审跑测试。", "实现"],
      ["失败就退回", "failure 边带着错误上下文退回实现，计入重试上限。", "回滚"],
      ["修复后等待确认", "测试通过，运行停在人工确认门禁。", "确认"],
      ["交付", "批准后推送分支并创建 PR / MR。", "交付"],
    ],
  },
  en: {
    label: "Grasp · Workflows", board: "Delivery · v3 · Published", run: "Run #42",
    kinds: ["Input", "Agent", "Human gate", "Agent", "Agent", "Human gate", "Output"],
    names: ["Request", "Clarify", "Spec review", "Implement", "Test review", "Sign-off", "Deliver"],
    request: "Add dark mode to settings", repo: "web · main",
    ask: "Which theme by default?", pick: "Follow system", artifacts: ["spec.md", "plan.md", "page.html"],
    gateTitle: "Awaiting review", reject: "Send back", approve: "Approve", approved: "Approved",
    tests: ["dark-mode.spec.ts", "theme-toggle.spec.ts", "settings.spec.ts"], fail: "11 passed · 1 failed", pass: "12 passed",
    retry: "failure · retry 1/3", context: "With error context", sign: "Sign-off", waiting: "Waiting for your decision",
    pr: "Dark mode for settings", prMeta: "PR opened · web",
    steps: [
      ["Request in", "The input node starts the run with the request and parameters.", "Input"],
      ["Clarify and specify", "One question at a time, then a spec, plan and page prototype.", "Clarify"],
      ["Human approval", "The gate pauses the run; approval follows the success edge.", "Gate"],
      ["Implement and test", "Code changes in the same sandbox, then the test review runs.", "Implement"],
      ["Fail and roll back", "The failure edge returns work with error context and counts a retry.", "Rollback"],
      ["Fixed, waiting", "Tests pass and the run waits at the sign-off gate.", "Sign-off"],
      ["Deliver", "After approval, the branch is pushed and a PR / MR opened.", "Deliver"],
    ],
  },
};

const S = [0, 110, 230, 350, 470, 580, 680];
export const WORKFLOW_FRAMES = 800;
const X = [180, 560, 940, 1320, 1700, 2080, 2460];
const NY = 700, NW = 290, NH = 150;

export const Workflow: React.FC<{ lang: Lang }> = ({ lang }) => {
  const t = T[lang];
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const steps: Step[] = t.steps.map(([title, body, short], i) => ({ at: S[i], title, body, short }));
  const shots = [
    { at: 0, x: 500, y: 620, s: 1.08 },
    { at: S[1], dur: 40, x: 760, y: 600, s: 1.08 },
    { at: S[2], dur: 40, x: 1100, y: 600, s: 1.08 },
    { at: S[3], dur: 40, x: 1660, y: 600, s: 0.98 },
    { at: S[4], dur: 30, x: 1660, y: 640, s: 1.02 },
    { at: S[5], dur: 40, x: 2160, y: 600, s: 1.05 },
    { at: S[6], dur: 40, x: 2500, y: 600, s: 1.08 },
    { at: 752, dur: 40, x: 1500, y: 650, s: 0.52 },
  ];
  const kindTone = (i: number) => (i === 2 || i === 5 ? "amber" : i === 0 || i === 6 ? "glass" : "violet") as "amber" | "glass" | "violet";
  const nodeIcon = ["doc", "spark", "user", "code", "check", "user", "pr"];
  const active = [[0, S[1]], [S[1], S[2]], [S[2], S[3]], [S[3], S[5]], [S[3] + 60, S[5] + 30], [S[5], S[6]], [S[6], 800]];
  const edge = (i: number, at: number, color?: string) => <Beam key={`e${i}-${at}`} pts={curve([X[i] + NW, NY + NH / 2], [X[i + 1], NY + NH / 2])} start={at} dur={24} color={color} comets={1} track />;
  const testFail = f >= S[3] + 80 && f < S[5];
  const testPass = f >= S[5];
  const gateClick = S[2] + 62, signClick = S[6] - 20;
  return (
    <Scene shots={shots} hud={<Hud label={t.label} steps={steps} end={WORKFLOW_FRAMES} />}>
      {/* editor board */}
      <Card x={40} y={420} w={2760} h={560} start={0} radius={34} style={{ background: "rgba(255,255,255,.55)" }}>
        <div style={{ position: "absolute", inset: 0, backgroundImage: "radial-gradient(#7a5cf233 1.6px, transparent 1.8px)", backgroundSize: "30px 30px" }} />
        <div style={{ position: "absolute", left: 30, bottom: 24, display: "flex", gap: 14, alignItems: "center" }}>
          <Badge>{t.board}</Badge>
          <Badge color="#13795b" bg="#dff6ec"><span style={{ width: 10, height: 10, borderRadius: 5, background: C.mint }} />{t.run}</Badge>
        </div>
      </Card>
      {/* edges */}
      {X.slice(0, -1).map((_, i) => <Beam key={`t${i}`} pts={curve([X[i] + NW, NY + NH / 2], [X[i + 1], NY + NH / 2])} start={10 + i * 4} dur={30} comets={0} />)}
      {edge(0, S[0] + 40)}{edge(1, S[1] + 70)}{edge(2, gateClick + 12)}{edge(3, S[3] + 50)}
      <Beam pts={[[X[4] + 145, NY + NH], [X[4] + 145, NY + NH + 160], [X[3] + 145, NY + NH + 160], [X[3] + 145, NY + NH]]} start={S[4] + 10} dur={34} color={C.red} color2="#f28b58" comets={2} cometEvery={16} until={S[5] - 4} />
      {edge(3, S[5] - 30)}{edge(4, S[5] + 10)}{edge(5, signClick + 12)}
      {/* nodes */}
      {X.map((x, i) => {
        const glow = lit(f, active[i][0], active[i][1]);
        return (
          <Card key={i} x={x} y={NY} w={NW} h={NH} start={6 + i * 5} tone={kindTone(i)} glow={glow}>
            <div style={{ padding: "22px 24px" }}>
              <div style={{ display: "flex", alignItems: "center", gap: 10, fontSize: 17, fontWeight: 600, color: i === 2 || i === 5 ? "#a8640b" : C.violet, textTransform: "uppercase", letterSpacing: "0.06em" }}>
                <Icon name={nodeIcon[i]} size={22} color={i === 2 || i === 5 ? C.amber : C.violet} />{t.kinds[i]}
              </div>
              <div style={{ marginTop: 14, fontFamily: FONT, fontSize: 32, fontWeight: 600, color: C.ink }}>{t.names[i]}</div>
              {i === 4 && (testFail || testPass) && <div style={{ marginTop: 6, fontSize: 18, fontWeight: 600, color: testPass ? C.mint : C.red }}>{testPass ? t.pass : t.fail}</div>}
            </div>
          </Card>
        );
      })}
      {/* step overlays above the nodes */}
      <Card x={X[0] - 20} y={470} w={330} h={190} start={18} exit={S[1] + 40}>
        <div style={{ padding: 22 }}>
          <div style={{ fontSize: 23, fontWeight: 600, color: C.ink, lineHeight: 1.4 }}>{t.request}</div>
          <Badge style={{ marginTop: 18 }}><Logo name="github" size={20} />{t.repo}</Badge>
        </div>
      </Card>
      <Card x={X[1] - 20} y={460} w={340} h={210} start={S[1] + 8} exit={S[2] + 50}>
        <div style={{ padding: 22 }}>
          <div style={{ fontSize: 22, fontWeight: 600, color: C.ink }}>{t.ask}</div>
          <div style={{ marginTop: 14, padding: "10px 14px", borderRadius: 12, border: `1.5px solid ${C.violet}`, background: "#f3efff", color: C.violetDeep, fontWeight: 600, fontSize: 19, ...enter(f, fps, S[1] + 26) }}>● {t.pick}</div>
          <div style={{ display: "flex", gap: 8, marginTop: 16 }}>
            {t.artifacts.map((a, i) => <Badge key={a} style={{ fontSize: 16, padding: "6px 12px", ...enter(f, fps, S[1] + 44 + i * 8) }}><Icon name="doc" size={18} />{a}</Badge>)}
          </div>
        </div>
      </Card>
      <Card x={X[2] - 30} y={440} w={350} h={230} start={S[2] + 6} exit={S[3] + 40} tone="amber">
        <div style={{ padding: 22 }}>
          <div style={{ display: "flex", alignItems: "center", gap: 10, fontSize: 20, fontWeight: 600, color: "#a8640b" }}><Icon name="clock" size={22} color={C.amber} />{f < gateClick + 4 ? t.gateTitle : t.approved}</div>
          <div style={{ display: "flex", gap: 8, marginTop: 14 }}>{t.artifacts.map(a => <Badge key={a} style={{ fontSize: 15, padding: "5px 10px" }} bg="#fff">{a}</Badge>)}</div>
          <div style={{ display: "flex", gap: 12, marginTop: 22 }}>
            <div style={{ flex: 1, padding: "12px 0", textAlign: "center", borderRadius: 12, border: "1px solid #e8d9bd", background: "#fff", fontSize: 19, fontWeight: 600, color: C.sub }}>{t.reject}</div>
            <div style={{ flex: 1, padding: "12px 0", textAlign: "center", borderRadius: 12, background: f < gateClick + 4 ? "linear-gradient(135deg,#8063f4,#5a40cc)" : C.mint, color: "#fff", fontSize: 19, fontWeight: 600 }}>{f < gateClick + 4 ? t.approve : "✓ " + t.approved}</div>
          </div>
        </div>
      </Card>
      <Cursor show={[S[2] + 24, S[2] + 90]} keys={[{ at: S[2] + 24, x: 1300, y: 900 }, { at: gateClick - 2, x: 1140, y: 630 }]} clicks={[gateClick]} />
      {/* implement: streaming diff */}
      <Card x={X[3] - 30} y={430} w={360} h={240} start={S[3] + 6} exit={S[6]} tone="dark">
        <div style={{ padding: "18px 20px", fontFamily: MONO, fontSize: 16, lineHeight: 1.8 }}>
          {["theme.ts", "+ export const dark = {", "+   bg: '#17161f',", "+   text: '#f1f0ff' }", "Settings.vue", "+ <ThemeToggle v-model=\"mode\"/>"].map((l, i) =>
            f >= S[3] + 12 + i * 8 && <div key={l} style={{ color: l.startsWith("+") ? "#b8a6ff" : "#8f8ab8", ...enter(f, fps, S[3] + 12 + i * 8) }}>{l}</div>)}
          {f >= S[4] + 50 && <div style={{ color: "#8ee6b5", ...enter(f, fps, S[4] + 50) }}>+ prefers-color-scheme fix</div>}
        </div>
      </Card>
      {/* tests */}
      <Card x={X[4] - 30} y={430} w={360} h={240} start={S[3] + 64} exit={S[6]}>
        <div style={{ padding: "20px 22px" }}>
          {t.tests.map((name, i) => {
            const bad = i === 0 && testFail;
            const ok = !bad && f >= S[3] + 74 + i * 6;
            return (
              <div key={name} style={{ display: "flex", alignItems: "center", gap: 12, padding: "9px 0", fontFamily: MONO, fontSize: 17, color: bad ? C.red : C.text, transform: bad ? `translateX(${Math.sin(f * 1.6) * 3 * lit(f, S[3] + 82, S[3] + 110)}px)` : undefined }}>
                <span style={{ width: 26, height: 26, borderRadius: 13, display: "grid", placeItems: "center", background: bad ? "#fde4e3" : ok ? "#e3f7ef" : "#efeaff" }}><Icon name={bad ? "x" : "check"} size={16} color={bad ? C.red : C.mint} stroke={2.8} /></span>{name}
              </div>
            );
          })}
          <div style={{ marginTop: 10, fontSize: 20, fontWeight: 600, color: testPass ? C.mint : testFail ? C.red : C.sub }}>{testPass ? t.pass : testFail ? t.fail : "…"}</div>
        </div>
      </Card>
      {f >= S[4] + 20 && f < S[5] + 10 && (
        <div style={{ position: "absolute", left: (X[3] + X[4]) / 2 + 30, top: NY + NH + 132, display: "flex", gap: 12, ...enter(f, fps, S[4] + 20, S[5] - 8) }}>
          <Badge color="#b42318" bg="#fde4e3"><Icon name="x" size={18} color={C.red} stroke={2.6} />{t.retry}</Badge>
          <Badge color="#b42318" bg="#fff1f0">{t.context}</Badge>
        </div>
      )}
      <Ripple x={X[3] + 145} y={NY + NH} at={S[4] + 40} color={C.red} />
      {/* sign-off */}
      <Card x={X[5] - 30} y={440} w={350} h={220} start={S[5] + 20} exit={S[6] + 40} tone="amber">
        <div style={{ padding: 22 }}>
          <div style={{ display: "flex", alignItems: "center", gap: 10, fontSize: 20, fontWeight: 600, color: "#a8640b" }}><Icon name="user" size={22} color={C.amber} />{t.sign}</div>
          <div style={{ marginTop: 10, fontSize: 19, color: C.sub }}>{f < signClick + 4 ? t.waiting : t.approved}</div>
          <div style={{ marginTop: 22, padding: "12px 0", textAlign: "center", borderRadius: 12, background: f < signClick + 4 ? "linear-gradient(135deg,#8063f4,#5a40cc)" : C.mint, color: "#fff", fontSize: 19, fontWeight: 600 }}>{f < signClick + 4 ? t.approve : "✓ " + t.approved}</div>
        </div>
      </Card>
      <Cursor show={[S[5] + 50, S[6] + 10]} keys={[{ at: S[5] + 50, x: 2300, y: 920 }, { at: signClick - 2, x: 2200, y: 615 }]} clicks={[signClick]} />
      {/* PR */}
      <Card x={X[6] - 40} y={430} w={370} h={230} start={S[6] + 20}>
        <div style={{ padding: 22 }}>
          <div style={{ display: "flex", alignItems: "center", gap: 12 }}><Logo name="github" size={30} /><span style={{ fontFamily: MONO, fontSize: 22, color: C.sub }}>#128</span></div>
          <div style={{ marginTop: 12, fontSize: 24, fontWeight: 600, color: C.ink }}>{t.pr}</div>
          <div style={{ display: "flex", gap: 10, marginTop: 16, alignItems: "center" }}>
            <Badge color="#13795b" bg="#dff6ec"><Icon name="pr" size={18} color={C.mint} />{t.prMeta}</Badge>
            <span style={{ fontFamily: MONO, fontSize: 18 }}><span style={{ color: C.mint }}>+42</span> <span style={{ color: C.red }}>−7</span></span>
          </div>
        </div>
      </Card>
      <Ripple x={X[6] + 145} y={NY + 75} at={S[6] + 18} color={C.mint} size={240} />
    </Scene>
  );
};
