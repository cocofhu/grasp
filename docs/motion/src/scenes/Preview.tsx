import React from "react";
import { interpolate, useCurrentFrame, useVideoConfig } from "remotion";
import { Badge, C, Caret, Card, Cursor, FONT, Hud, Icon, Lang, MONO, Ripple, Scene, Step, Window, enter, inOut, lit, ramp, typed } from "../kit";

const T = {
  zh: {
    label: "Grasp · 应用预览与标注", chat: "Conversation · 设置页", preview: "预览 · 前端 :5173", page: "外观", toggle: "深色模式", save: "保存设置",
    pick: "取点", feedback: "对比度不够，按钮看不清", submit: "提交给 Agent", sent: "标注 · button.save", fix: "已提高按钮对比度",
    allow: "允许 Agent 操作页面", privacy: "页面内容会出现在会话里，建议用测试账号", picked: "采用候选 2",
    tools: ["set_preview · port 5173", "edit src/views/Settings.vue", "page_click · 深色模式", "page_state · 已切换"],
    steps: [
      ["Agent 登记预览", "Agent 用 set_preview 登记前端端口，预览打开同一个应用。", "登记"],
      ["点选元素写反馈", "点「取点」选中页面元素，写下问题，连同元素和截图一起发给 Agent。", "标注"],
      ["Agent 按标注修改", "Agent 收到选中的元素和描述，改完后预览直接刷新。", "修改"],
      ["允许 Agent 操作页面", "打开开关后，Agent 可以读取页面、点击和输入来自测。", "操作"],
      ["Live：三个候选", "开启 Live 后发送需求，页面上并排生成 3 个方案，选好再采用。", "Live"],
    ],
  },
  en: {
    label: "Grasp · App preview and annotation", chat: "Conversation · Settings", preview: "Preview · frontend :5173", page: "Appearance", toggle: "Dark mode", save: "Save settings",
    pick: "Pick", feedback: "Contrast is too low on this button", submit: "Send to agent", sent: "Annotation · button.save", fix: "Raised the button contrast",
    allow: "Let the agent operate the page", privacy: "Page content appears in the session; use a test account", picked: "Picked candidate 2",
    tools: ["set_preview · port 5173", "edit src/views/Settings.vue", "page_click · Dark mode", "page_state · switched"],
    steps: [
      ["The agent registers a preview", "With set_preview the agent registers the front-end port and the preview opens the app.", "Register"],
      ["Pick an element and comment", "Choose Pick, select an element, describe the issue; it goes to the agent with a screenshot.", "Annotate"],
      ["The agent fixes it", "The agent gets the element and the note, and the preview refreshes after the edit.", "Fix"],
      ["Let the agent operate the page", "With the switch on, the agent can read, click and type on the page to test it.", "Operate"],
      ["Live: three candidates", "With Live on, a request produces 3 options side by side on the page; pick one to adopt.", "Live"],
    ],
  },
};

const S = [0, 120, 250, 350, 470];
export const PREVIEW_FRAMES = 610;

export const Preview: React.FC<{ lang: Lang }> = ({ lang }) => {
  const t = T[lang];
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const steps: Step[] = t.steps.map(([title, body, short], i) => ({ at: S[i], title, body, short }));
  const shots = [
    { at: 0, x: 960, y: 650, s: 0.92 },
    { at: S[1], dur: 40, x: 1240, y: 640, s: 1.1 },
    { at: S[2], dur: 40, x: 960, y: 650, s: 0.92 },
    { at: S[3], dur: 36, x: 1240, y: 640, s: 1.06 },
    { at: S[4], dur: 36, x: 1240, y: 640, s: 1.08 },
    { at: 580, dur: 30, x: 960, y: 650, s: 0.9 },
  ];
  const picking = f >= S[1] + 20 && f < S[1] + 70;
  const fixed = f >= S[2] + 60;
  const darkOn = f >= S[3] + 60;
  const chosen = S[4] + 90;
  const bg = darkOn ? "#17161f" : "#f7f7fa";
  const ink = darkOn ? "#f1f0ff" : C.ink;
  const toolAt = [10, S[2] + 20, S[3] + 34, S[3] + 66];
  return (
    <Scene shots={shots} hud={<Hud label={t.label} steps={steps} end={PREVIEW_FRAMES} />}>
      <Window x={80} y={340} w={640} h={600} start={4} title={t.chat}>
        <div style={{ padding: "22px 26px" }}>
          {t.tools.map((row, i) => f >= toolAt[i] && (
            <div key={row} style={{ display: "flex", alignItems: "center", gap: 12, marginBottom: 12, padding: "12px 16px", borderRadius: 14, background: "#faf9ff", border: "1px solid #ebe7f8", fontFamily: MONO, fontSize: 17, color: C.text, ...enter(f, fps, toolAt[i]) }}>
              <Icon name="check" size={20} color={C.mint} stroke={2.6} />{row}
            </div>
          ))}
          {f >= S[1] + 96 && (
            <div style={{ margin: "14px 0", marginLeft: "auto", width: "fit-content", maxWidth: 520, padding: "14px 18px", borderRadius: "18px 18px 6px 18px", background: "linear-gradient(135deg,#8063f4,#5a40cc)", color: "#fff", ...enter(f, fps, S[1] + 96) }}>
              <div style={{ display: "flex", alignItems: "center", gap: 10, fontSize: 16, opacity: 0.9 }}><Icon name="spark" size={18} color="#fff" />{t.sent}</div>
              <div style={{ marginTop: 6, fontSize: 20 }}>{t.feedback}</div>
            </div>
          )}
          {fixed && <Badge style={{ ...enter(f, fps, S[2] + 60) }} color="#13795b" bg="#dff6ec"><Icon name="check" size={18} color={C.mint} stroke={2.6} />{t.fix}</Badge>}
        </div>
        <div style={{ position: "absolute", left: 22, right: 22, bottom: 22, display: "flex", alignItems: "center", gap: 14, padding: "14px 18px", borderRadius: 16, background: "#fff", border: `1.5px solid ${f >= S[3] + 14 ? C.violet : "#e8e4f6"}` }}>
          <div style={{ width: 48, height: 28, borderRadius: 14, background: f >= S[3] + 14 ? C.violet : "#d9d6e8", position: "relative" }}>
            <div style={{ position: "absolute", top: 3, left: f >= S[3] + 14 ? 23 : 3, width: 22, height: 22, borderRadius: 11, background: "#fff" }} />
          </div>
          <div><div style={{ fontSize: 18, fontWeight: 600, color: C.text }}>{t.allow}</div>{f >= S[3] + 14 && f < S[4] && <div style={{ fontSize: 15, color: C.sub, ...enter(f, fps, S[3] + 14) }}>{t.privacy}</div>}</div>
        </div>
      </Window>
      <Cursor show={[S[3] - 10, S[3] + 30]} keys={[{ at: S[3] - 10, x: 500, y: 980 }, { at: S[3] + 10, x: 140, y: 905 }]} clicks={[S[3] + 12]} />

      <Window x={780} y={340} w={1060} h={600} start={16} title={t.preview} glow={lit(f, 16, 80) + lit(f, S[2] + 60, S[2] + 100)}>
        <div style={{ position: "absolute", inset: 0, background: bg }}>
          <div style={{ position: "absolute", right: 18, top: 16, display: "flex", gap: 10 }}>
            <Badge style={{ fontSize: 16, padding: "6px 14px", background: picking ? C.violet : "#fff", color: picking ? "#fff" : C.violetDeep, border: "1px solid #ddd6f6" }}><Icon name="spark" size={18} color={picking ? "#fff" : C.violet} />{t.pick}</Badge>
          </div>
          <div style={{ padding: "34px 40px" }}>
            <div style={{ fontFamily: FONT, fontSize: 38, fontWeight: 600, color: ink }}>{t.page}</div>
            <div style={{ marginTop: 26, display: "flex", alignItems: "center", justifyContent: "space-between", width: 560, padding: "22px 26px", borderRadius: 18, background: darkOn ? "#23212e" : "#fff", border: `1px solid ${darkOn ? "#34314a" : "#e7e5ef"}` }}>
              <span style={{ fontSize: 24, color: ink }}>{t.toggle}</span>
              <div style={{ width: 64, height: 36, borderRadius: 18, background: darkOn ? C.violet : "#d9d6e8", position: "relative", boxShadow: lit(f, S[3] + 50, S[3] + 80) ? `0 0 0 ${6 * lit(f, S[3] + 50, S[3] + 80)}px #7a5cf244` : undefined }}>
                <div style={{ position: "absolute", top: 4, left: darkOn ? 32 : 4, width: 28, height: 28, borderRadius: 14, background: "#fff" }} />
              </div>
            </div>
            <div style={{ position: "relative", marginTop: 28, width: 240 }}>
              <div style={{ padding: "16px 0", textAlign: "center", borderRadius: 14, fontSize: 22, fontWeight: 600, color: fixed ? "#fff" : "#b9b6c8", background: fixed ? "linear-gradient(135deg,#8063f4,#5a40cc)" : "#efeef4" }}>{t.save}</div>
              {(picking || (f >= S[1] + 70 && f < S[2] + 40)) && (
                <div style={{ position: "absolute", inset: -8, borderRadius: 18, border: `3px dashed ${C.violet}`, background: "#7a5cf214" }}>
                  <span style={{ position: "absolute", left: 0, top: -34, padding: "3px 10px", borderRadius: 8, background: C.violet, color: "#fff", fontFamily: MONO, fontSize: 15 }}>button.save</span>
                </div>
              )}
            </div>
          </div>
          {f >= S[1] + 40 && f < S[2] + 10 && (
            <div style={{ position: "absolute", left: 340, top: 300, width: 460, padding: 20, borderRadius: 18, background: "#fff", border: "1px solid #ddd6f6", boxShadow: "0 24px 50px -24px rgba(60,40,160,.5)", ...enter(f, fps, S[1] + 40, S[2] - 6) }}>
              <div style={{ display: "flex", gap: 12 }}>
                <div style={{ width: 92, height: 56, borderRadius: 10, background: "#efeef4", display: "grid", placeItems: "center", fontSize: 13, color: "#b9b6c8", border: "1px solid #e2def0" }}>{t.save}</div>
                <div style={{ flex: 1, fontSize: 19, color: C.ink, minHeight: 56 }}>{typed(f, t.feedback, S[1] + 48, lang === "zh" ? 14 : 30)}<Caret h={20} /></div>
              </div>
              <div style={{ marginTop: 14, padding: "10px 0", textAlign: "center", borderRadius: 12, background: "linear-gradient(135deg,#8063f4,#5a40cc)", color: "#fff", fontSize: 18, fontWeight: 600, transform: `scale(${1 - lit(f, S[1] + 88, S[1] + 94) * 0.04})` }}>{t.submit}</div>
            </div>
          )}
          {/* Live candidates */}
          {f >= S[4] + 10 && (
            <div style={{ position: "absolute", left: 40, right: 40, bottom: 34, display: "flex", gap: 18 }}>
              {[0, 1, 2].map(i => {
                const pick = i === 1 && f >= chosen;
                const dim = f >= chosen && i !== 1;
                const hue = ["#8063f4", "#1fbf8f", "#f2a33a"][i];
                return (
                  <div key={i} style={{ flex: 1, padding: 16, borderRadius: 18, background: darkOn ? "#23212e" : "#fff", border: `2px solid ${pick ? C.violet : darkOn ? "#34314a" : "#e7e5ef"}`, opacity: dim ? 0.35 : 1, boxShadow: pick ? "0 0 0 6px #7a5cf233" : undefined, ...enter(f, fps, S[4] + 14 + i * 10) }}>
                    <div style={{ fontFamily: MONO, fontSize: 15, color: darkOn ? "#b9b4e6" : C.sub }}>#{i + 1}</div>
                    <div style={{ marginTop: 10, height: 44, borderRadius: 12, background: hue, opacity: 0.9 }} />
                    <div style={{ marginTop: 10, height: 10, width: "70%", borderRadius: 5, background: darkOn ? "#34314a" : "#ecebf3" }} />
                  </div>
                );
              })}
            </div>
          )}
          {f >= chosen + 6 && <Badge style={{ position: "absolute", right: 40, top: 150, ...enter(f, fps, chosen + 6) }} color="#13795b" bg="#dff6ec">✓ {t.picked}</Badge>}
        </div>
      </Window>
      <Cursor show={[S[1] + 2, S[1] + 100]} keys={[{ at: S[1] + 2, x: 1500, y: 600 }, { at: S[1] + 18, x: 1720, y: 400 }, { at: S[1] + 38, x: 940, y: 640 }, { at: S[1] + 86, x: 1350, y: 800 }]} clicks={[S[1] + 20, S[1] + 40, S[1] + 88]} />
      <Cursor show={[S[4] + 50, chosen + 20]} keys={[{ at: S[4] + 50, x: 1500, y: 980 }, { at: chosen - 2, x: 1320, y: 860 }]} clicks={[chosen]} />
      {/* the agent's own pointer while it operates the page */}
      {f >= S[3] + 36 && f < S[3] + 84 && (
        <div style={{ position: "absolute", left: interpolate(ramp(f, S[3] + 36, S[3] + 56, inOut), [0, 1], [1100, 1330]), top: interpolate(ramp(f, S[3] + 36, S[3] + 56, inOut), [0, 1], [620, 515]), zIndex: 40 }}>
          <svg width={34} height={34} viewBox="0 0 24 24"><path d="M4 2.5 19 12l-6.6 1.6L9 20z" fill={C.violet} stroke="#fff" strokeWidth={1.6} /></svg>
          <Badge style={{ fontSize: 14, padding: "3px 10px", marginLeft: 18 }} color="#fff" bg={C.violet}>Agent</Badge>
        </div>
      )}
      <Ripple x={1335} y={520} at={S[3] + 58} />
    </Scene>
  );
};
