import React from "react";
import { useCurrentFrame, useVideoConfig } from "remotion";
import { Badge, C, Card, Caret, Cursor, FONT, Hud, Icon, Lang, Logo, MONO, Ripple, Scene, Step, Window, enter, inOut, lit, ramp, typed } from "../kit";

const T = {
  zh: {
    label: "Grasp · @ 引用", title: "Conversation · 主题重构", tabs: ["会话", "GitHub", "讨论", "产物"], search: "搜索…",
    issue: "设置页支持深色模式", issueMeta: "issue · web", session: "上周的主题讨论", sessionMeta: "会话 · 已关闭", artifact: "规格.md", artifactMeta: "产物 · v3",
    prompt: "按引用的需求实现，保持规格一致。", count: "3 / 5",
    reads: ["read_reference · 会话里用户要求的摘要", "gh issue view 128 --comments", "read_reference · 规格.md v3"],
    notes: ["默认跟随系统", "暗色要过对比度", "开关放在外观页"], snapshot: "本轮开始时的快照", later: "之后的新消息", ignored: "不会混进来",
    steps: [
      ["输入 @ 选择类型", "在 Conversation 输入框输入 @ 或点「+」，按类型搜索要引用的内容。", "@"],
      ["引用 GitHub issue", "输入 #编号或粘贴链接，平台用沙箱同一份 Git 凭据检查访问。", "issue"],
      ["加上会话和产物", "已关闭的会话也能引用；产物会记下发送时的版本。每条最多 5 个。", "更多"],
      ["Agent 读取引用", "Agent 用 read_reference 分页读取，GitHub 内容在沙箱里用 gh 读。", "读取"],
      ["固定在快照", "引用内容固定在这一轮开始时，之后的新消息不会混进来。", "快照"],
    ],
  },
  en: {
    label: "Grasp · @ references", title: "Conversation · Theme refactor", tabs: ["Sessions", "GitHub", "Discussions", "Artifacts"], search: "Search…",
    issue: "Dark mode for settings", issueMeta: "issue · web", session: "Last week's theme thread", sessionMeta: "Conversation · closed", artifact: "spec.md", artifactMeta: "artifact · v3",
    prompt: "Implement the referenced request and keep the spec.", count: "3 / 5",
    reads: ["read_reference · summary of the user's asks", "gh issue view 128 --comments", "read_reference · spec.md v3"],
    notes: ["Default to system", "Dark must pass contrast", "Toggle lives in Appearance"], snapshot: "Snapshot at turn start", later: "Later messages", ignored: "not included",
    steps: [
      ["Type @ and pick a kind", "Type @ or press + in the Conversation composer, then search by kind.", "@"],
      ["Reference a GitHub issue", "Type #number or paste a link; access is checked with the sandbox's Git credential.", "Issue"],
      ["Add a session and an artifact", "Closed sessions work too; artifacts keep the version you sent. Up to 5 per message.", "More"],
      ["The agent reads them", "It pages through with read_reference and reads GitHub with gh in the sandbox.", "Read"],
      ["Frozen at the snapshot", "References are fixed at the start of the turn; later messages stay out.", "Snapshot"],
    ],
  },
};

const S = [0, 120, 240, 370, 490];
export const REFERENCES_FRAMES = 620;

export const References: React.FC<{ lang: Lang }> = ({ lang }) => {
  const t = T[lang];
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const steps: Step[] = t.steps.map(([title, body, short], i) => ({ at: S[i], title, body, short }));
  const shots = [
    { at: 0, x: 760, y: 720, s: 1.04 },
    { at: S[3], dur: 40, x: 860, y: 640, s: 1.0 },
    { at: S[4], dur: 40, x: 1320, y: 640, s: 1.04 },
    { at: 590, dur: 30, x: 960, y: 640, s: 0.9 },
  ];
  const tab = f < S[1] + 10 ? 0 : f < S[2] + 10 ? 1 : f < S[2] + 60 ? 0 : 3;
  const popover = f >= 30 && f < S[3] - 20;
  const sent = S[3] + 4;
  const chips = [
    { at: S[1] + 80, logo: "github", text: "#128 " + t.issue },
    { at: S[2] + 50, icon: "spark", text: t.session },
    { at: S[2] + 96, icon: "doc", text: t.artifact + " · v3" },
  ];
  const results = tab === 1 ? [["github", "#128 " + t.issue, t.issueMeta], ["github", "#131 Theme tokens", "PR · web"]]
    : tab === 3 ? [["doc", t.artifact, t.artifactMeta], ["doc", "plan.md", "v2"]]
    : [["spark", t.session, t.sessionMeta], ["spark", "Release checklist", "Conversation"]];
  return (
    <Scene shots={shots} hud={<Hud label={t.label} steps={steps} end={REFERENCES_FRAMES} />}>
      <Window x={240} y={330} w={1040} h={640} start={4} title={t.title}>
        {/* sent message */}
        {f >= sent && (
          <div style={{ position: "absolute", right: 34, top: 28, width: 640, ...enter(f, fps, sent) }}>
            <div style={{ display: "flex", flexWrap: "wrap", gap: 8, justifyContent: "flex-end" }}>
              {chips.map(c => <Badge key={c.text} style={{ fontSize: 16, padding: "5px 12px" }} bg="#fff">{c.logo ? <Logo name={c.logo} size={18} /> : <Icon name={c.icon!} size={18} />}@{c.text}</Badge>)}
            </div>
            <div style={{ marginTop: 10, marginLeft: "auto", width: "fit-content", padding: "14px 20px", borderRadius: "20px 20px 6px 20px", background: "linear-gradient(135deg,#8063f4,#5a40cc)", color: "#fff", fontSize: 22 }}>{t.prompt}</div>
          </div>
        )}
        <div style={{ position: "absolute", left: 34, top: 190, width: 700 }}>
          {t.reads.map((r, i) => f >= sent + 30 + i * 18 && (
            <div key={r} style={{ display: "flex", alignItems: "center", gap: 12, marginBottom: 12, padding: "12px 16px", borderRadius: 14, background: "#faf9ff", border: "1px solid #ebe7f8", fontFamily: MONO, fontSize: 18, color: C.text, ...enter(f, fps, sent + 30 + i * 18) }}>
              <span style={{ width: 28, height: 28, borderRadius: 14, display: "grid", placeItems: "center", background: f > sent + 50 + i * 18 ? "#e3f7ef" : "#efeaff" }}>
                {f > sent + 50 + i * 18 ? <Icon name="check" size={18} color={C.mint} stroke={2.6} /> : <span style={{ width: 14, height: 14, borderRadius: 7, border: `3px solid ${C.violet}`, borderRightColor: "transparent", transform: `rotate(${f * 14}deg)` }} />}
              </span>{r}
            </div>
          ))}
        </div>
        {/* composer with chips */}
        <div style={{ position: "absolute", left: 34, right: 34, bottom: 28, minHeight: 150, padding: "18px 22px", borderRadius: 22, background: "#fff", border: `1.5px solid ${f < sent ? "#cfc3fb" : "#e8e4f6"}`, boxShadow: f < sent ? "0 0 0 6px #7a5cf214" : "none" }}>
          {f < sent && (
            <>
              <div style={{ display: "flex", flexWrap: "wrap", gap: 8, minHeight: 40, alignItems: "center" }}>
                {chips.map(c => f >= c.at && <Badge key={c.text} style={{ fontSize: 17, padding: "6px 12px", ...enter(f, fps, c.at) }} bg="#f3efff">{c.logo ? <Logo name={c.logo} size={18} /> : <Icon name={c.icon!} size={18} />}@{c.text}<span style={{ color: C.faint, marginLeft: 4 }}>×</span></Badge>)}
                {f >= chips[0].at && <span style={{ marginLeft: "auto", fontFamily: MONO, fontSize: 16, color: C.sub }}>{f >= chips[2].at ? t.count : f >= chips[1].at ? "2 / 5" : "1 / 5"}</span>}
              </div>
              <div style={{ marginTop: 12, fontSize: 24, color: C.ink }}>
                {f < 30 ? <>{typed(f, "@", 14, 8)}<Caret /></> : f < S[2] + 110 ? <><span style={{ color: C.violet }}>@</span><Caret /></> : <>{typed(f, t.prompt, S[2] + 110, lang === "zh" ? 16 : 34)}<Caret /></>}
              </div>
            </>
          )}
          <div style={{ position: "absolute", right: 18, bottom: 16, width: 50, height: 50, borderRadius: 15, display: "grid", placeItems: "center", background: "linear-gradient(135deg,#8063f4,#5a40cc)", color: "#fff", fontSize: 26 }}>↑</div>
        </div>
      </Window>
      {/* reference picker */}
      <Card x={280} y={486} w={620} h={300} start={30} exit={S[3] - 24} radius={22}>
        <div style={{ display: "flex", gap: 6, padding: "16px 16px 0" }}>
          {t.tabs.map((name, i) => <div key={name} style={{ padding: "9px 16px", borderRadius: 12, fontSize: 18, fontWeight: 600, color: i === tab ? C.violetDeep : C.sub, background: i === tab ? "#efeaff" : "transparent" }}>{name}</div>)}
        </div>
        <div style={{ margin: "14px 16px", padding: "12px 16px", borderRadius: 14, border: "1.5px solid #e2ddf5", fontFamily: MONO, fontSize: 19, color: C.ink }}>
          {tab === 1 ? <>{typed(f, "#128", S[1] + 20, 10)}<Caret h={22} /></> : <span style={{ color: C.faint }}>{t.search}</span>}
        </div>
        {popover && results.map(([icon, name, meta], i) => {
          const active = i === 0 && (tab === 1 ? f > S[1] + 50 : tab === 3 ? f > S[2] + 80 : f > S[2] + 30);
          return (
            <div key={`${tab}-${name}`} style={{ display: "flex", alignItems: "center", gap: 14, margin: "0 16px 8px", padding: "13px 16px", borderRadius: 14, background: active ? "#f3efff" : "#fbfbfe", border: `1.5px solid ${active ? C.violet : "#eeebf7"}`, ...enter(f, fps, (tab === 1 ? S[1] + 34 : tab === 3 ? S[2] + 66 : 40) + i * 6) }}>
              {icon === "github" ? <Logo name="github" size={24} /> : <Icon name={icon} size={24} />}
              <div><div style={{ fontSize: 20, fontWeight: 600, color: C.ink }}>{name}</div><div style={{ fontSize: 16, color: C.sub }}>{meta}</div></div>
              {active && <span style={{ marginLeft: "auto", fontFamily: MONO, fontSize: 15, color: C.violet }}>Enter ↵</span>}
            </div>
          );
        })}
      </Card>
      <Cursor show={[S[2] + 20, S[2] + 100]} keys={[{ at: S[2] + 20, x: 700, y: 900 }, { at: S[2] + 44, x: 380, y: 526 }, { at: S[2] + 64, x: 720, y: 526 }]} clicks={[S[2] + 46, S[2] + 66]} />
      <Ripple x={1200} y={930} at={sent - 2} />

      {/* snapshot timeline */}
      <Card x={1340} y={360} w={460} h={520} start={S[4] - 10}>
        <div style={{ padding: "26px 28px" }}>
          <div style={{ display: "flex", alignItems: "center", gap: 12, fontFamily: FONT, fontSize: 26, fontWeight: 600, color: C.ink }}><Icon name="spark" size={28} />{t.session}</div>
          <div style={{ position: "relative", marginTop: 26, paddingLeft: 30 }}>
            <div style={{ position: "absolute", left: 9, top: 6, bottom: 6, width: 3, borderRadius: 2, background: "#e4e0f4" }} />
            {[0, 1, 2].map(i => (
              <div key={i} style={{ position: "relative", marginBottom: 18, padding: "12px 16px", borderRadius: 14, background: "#f7f5ff", border: "1px solid #e4def8", fontSize: 18, color: C.text, ...enter(f, fps, S[4] + i * 6) }}>
                <span style={{ position: "absolute", left: -27, top: 18, width: 12, height: 12, borderRadius: 6, background: C.violet }} />{t.notes[i]}
              </div>
            ))}
            <div style={{ display: "flex", alignItems: "center", gap: 10, margin: "4px 0 18px -30px", ...enter(f, fps, S[4] + 24) }}>
              <div style={{ flex: 1, height: 2, background: C.violet }} /><Badge style={{ fontSize: 16, padding: "4px 12px" }}>{t.snapshot}</Badge><div style={{ flex: 1, height: 2, background: C.violet }} />
            </div>
            <div style={{ position: "relative", padding: "12px 16px", borderRadius: 14, border: "1.5px dashed #d6d2e6", color: C.faint, fontSize: 18, opacity: ramp(f, S[4] + 40, S[4] + 56) * (1 - 0.5 * lit(f, S[4] + 70, 640)), ...enter(f, fps, S[4] + 40) }}>
              <span style={{ position: "absolute", left: -27, top: 18, width: 12, height: 12, borderRadius: 6, background: "#d6d2e6" }} />{t.later}
              {f >= S[4] + 70 && <Badge style={{ marginLeft: 12, fontSize: 15, padding: "3px 10px", ...enter(f, fps, S[4] + 70) }} color="#7a5a10" bg="#fff1d6">{t.ignored}</Badge>}
            </div>
          </div>
        </div>
      </Card>
    </Scene>
  );
};
