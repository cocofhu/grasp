import React from "react";
import { useCurrentFrame, useVideoConfig, interpolate } from "remotion";
import { Badge, C, Card, Caret, Cursor, FONT, Hud, Icon, Lang, Logo, MONO, Ripple, Scene, Step, TEXT_FONT, Window, enter, lit, ramp, typed, inOut } from "../kit";

const T = {
  zh: {
    label: "Grasp · 会话", title: "Conversation · 设置页深色模式", request: "给设置页加上深色模式。",
    tools: ["读取 src/views/Settings.vue", "编辑 src/styles/theme.ts", "运行测试 · 12 项通过"],
    reply: "已加上主题切换，测试全部通过。默认值想怎么定？",
    question: "深色模式默认怎么选？", options: ["跟随系统（推荐）", "默认浅色", "默认深色"], chosen: "已选择：跟随系统",
    sandbox: "沙箱 · 终端", preview: "预览", changes: "更改", page: "外观", theme: "主题", sys: "跟随系统", light: "浅色", dark: "深色",
    keep: "工作区与未提交的改动保留", next: "下一轮使用",
    steps: [
      ["发送第一条消息", "选好 Agent、模型和仓库就能开始，没有仓库也可以。", "发送"],
      ["Agent 在沙箱里工作", "改代码、跑命令，每一步工具调用都留在对话里。", "执行"],
      ["用卡片提问", "需要你决定时，Agent 给出可点选的选项。", "提问"],
      ["检查预览与改动", "打开预览看效果，「更改」按文件列出增删。", "检查"],
      ["下一轮换模型", "换模型组或编码工具，工作目录和改动都在。", "切换"],
    ],
  },
  en: {
    label: "Grasp · Conversation", title: "Conversation · Dark mode for settings", request: "Add a dark mode setting.",
    tools: ["Read src/views/Settings.vue", "Edit src/styles/theme.ts", "Run tests · 12 passed"],
    reply: "Theme switching is in and all tests pass. Which default do you want?",
    question: "What should dark mode default to?", options: ["Follow system (recommended)", "Light by default", "Dark by default"], chosen: "Selected: follow system",
    sandbox: "Sandbox · terminal", preview: "Preview", changes: "Changes", page: "Appearance", theme: "Theme", sys: "System", light: "Light", dark: "Dark",
    keep: "Workspace and uncommitted changes kept", next: "Next turn uses",
    steps: [
      ["Send the first message", "Pick an agent, a model and repositories; no repository is needed to start.", "Send"],
      ["The agent works in the sandbox", "It edits code and runs commands; every tool call stays in the chat.", "Work"],
      ["Question cards", "When it needs a decision, the agent offers clickable options.", "Ask"],
      ["Check preview and changes", "Open the preview, and Changes lists additions and deletions per file.", "Check"],
      ["Switch models next turn", "Change model group or coding tool; the workspace and edits stay.", "Switch"],
    ],
  },
};

const S = [0, 130, 270, 400, 520];
export const CONVERSATION_FRAMES = 640;

export const Conversation: React.FC<{ lang: Lang }> = ({ lang }) => {
  const t = T[lang];
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const steps: Step[] = t.steps.map(([title, body, short], i) => ({ at: S[i], title, body, short }));
  const sent = 92;
  const switched = 590;
  const dark = ramp(f, 455, 485, inOut);
  const shots = [
    { at: 0, x: 690, y: 820, s: 1.32 },
    { at: 100, dur: 40, x: 985, y: 640, s: 0.96 },
    { at: 262, dur: 34, x: 690, y: 640, s: 1.24 },
    { at: 392, dur: 40, x: 1450, y: 620, s: 1.12 },
    { at: 515, dur: 34, x: 1010, y: 470, s: 1.3 },
    { at: 600, dur: 30, x: 985, y: 620, s: 0.96 },
  ];
  const rowAt = [150, 182, 214];
  const toolDone = (i: number) => f > rowAt[i] + 26;
  const choose = 330;
  return (
    <Scene shots={shots} hud={<Hud label={t.label} steps={steps} end={CONVERSATION_FRAMES} />}>
      <Window x={170} y={300} w={1020} h={660} start={4} title={t.title}>
        {/* model pill */}
        <div style={{ position: "absolute", right: 22, top: -44, display: "flex", alignItems: "center", gap: 10, padding: "6px 14px 6px 8px", borderRadius: 999, background: "#fff", border: "1px solid #e2ddf5", boxShadow: lit(f, 520, 640) ? `0 0 0 ${4 * lit(f, 520, 640)}px #7a5cf233` : undefined }}>
          <div style={{ width: 30, height: 30, borderRadius: 9, display: "grid", placeItems: "center", background: "#f5f3ff" }}><Logo name={f < switched ? "claude" : "codex"} size={20} /></div>
          <span style={{ fontFamily: TEXT_FONT, fontSize: 18, fontWeight: 600, color: C.text }}>{f < switched ? "Claude Code" : "Codex"}</span>
          <span style={{ color: C.faint, fontSize: 14 }}>▾</span>
        </div>
        <div style={{ position: "absolute", inset: "0 0 150px 0", overflow: "hidden" }}>
        <div style={{ position: "absolute", inset: 0, transform: `translateY(${-270 * ramp(f, 262, 294, inOut) - 80 * ramp(f, choose + 10, choose + 34, inOut)}px)` }}>
        {/* user bubble */}
        {f >= sent && (
          <div style={{ position: "absolute", right: 36, top: 30, padding: "16px 22px", borderRadius: "22px 22px 6px 22px", background: "linear-gradient(135deg,#8063f4,#5a40cc)", color: "#fff", fontSize: 24, fontWeight: 500, ...enter(f, fps, sent) }}>{t.request}</div>
        )}
        {/* agent tool rows */}
        <div style={{ position: "absolute", left: 36, top: 112, width: 640 }}>
          {t.tools.map((row, i) => f >= rowAt[i] && (
            <div key={i} style={{ display: "flex", alignItems: "center", gap: 14, marginBottom: 14, padding: "13px 18px", borderRadius: 16, background: "#faf9ff", border: "1px solid #ebe7f8", ...enter(f, fps, rowAt[i]) }}>
              <div style={{ width: 30, height: 30, borderRadius: 15, display: "grid", placeItems: "center", background: toolDone(i) ? "#e3f7ef" : "#efeaff" }}>
                {toolDone(i) ? <Icon name="check" size={20} color={C.mint} stroke={2.6} /> :
                  <div style={{ width: 16, height: 16, borderRadius: 8, border: `3px solid ${C.violet}`, borderRightColor: "transparent", transform: `rotate(${f * 14}deg)` }} />}
              </div>
              <span style={{ fontFamily: MONO, fontSize: 19, color: C.text }}>{row}</span>
            </div>
          ))}
          {f >= 246 && <div style={{ marginTop: 8, fontSize: 23, lineHeight: 1.5, color: C.text, ...enter(f, fps, 246) }}>{t.reply}</div>}
        </div>
        {/* question card */}
        {f >= 276 && (
          <div style={{ position: "absolute", left: 36, top: 420, width: 640, padding: 22, borderRadius: 20, background: "#fff", border: "1px solid #d9d0fb", boxShadow: "0 24px 50px -28px rgba(70,50,180,.5)", ...enter(f, fps, 276) }}>
            <div style={{ display: "flex", alignItems: "center", gap: 10, fontFamily: FONT, fontSize: 24, fontWeight: 600, color: C.ink }}><Icon name="spark" size={24} />{t.question}</div>
            <div style={{ display: "grid", gap: 10, marginTop: 16 }}>
              {t.options.map((o, i) => {
                const on = i === 0 && f >= choose + 4;
                return (
                  <div key={o} style={{ display: "flex", alignItems: "center", gap: 12, padding: "12px 16px", borderRadius: 14, border: `1.5px solid ${on ? C.violet : "#e6e2f5"}`, background: on ? "#f3efff" : "#fbfbfe", fontSize: 20, fontWeight: on ? 600 : 500, color: on ? C.violetDeep : C.text, ...enter(f, fps, 286 + i * 6) }}>
                    <span style={{ width: 22, height: 22, borderRadius: 11, border: `2px solid ${on ? C.violet : "#cfc9e6"}`, display: "grid", placeItems: "center" }}>{on && <span style={{ width: 11, height: 11, borderRadius: 6, background: C.violet }} />}</span>{o}
                  </div>
                );
              })}
            </div>
          </div>
        )}
        {f >= choose + 20 && <Badge style={{ position: "absolute", left: 36, top: 744, ...enter(f, fps, choose + 20) }} color="#13795b" bg="#dff6ec"><Icon name="check" size={20} color={C.mint} stroke={2.6} />{t.chosen}</Badge>}
        </div>
        </div>
        {/* composer */}
        <div style={{ position: "absolute", left: 36, right: 36, bottom: 30, height: 112, padding: "20px 24px", borderRadius: 22, background: "#fff", border: `1.5px solid ${f < sent ? "#cfc3fb" : "#e8e4f6"}`, boxShadow: f < sent ? "0 0 0 6px #7a5cf214, 0 20px 40px -26px rgba(70,50,180,.5)" : "none" }}>
          <div style={{ fontSize: 25, color: C.ink }}>{f < sent ? <>{typed(f, t.request, 18, lang === "zh" ? 14 : 30)}<Caret /></> : <span style={{ color: C.faint }}>…</span>}</div>
          <div style={{ position: "absolute", right: 18, bottom: 16, width: 50, height: 50, borderRadius: 15, display: "grid", placeItems: "center", background: "linear-gradient(135deg,#8063f4,#5a40cc)", color: "#fff", fontSize: 26, transform: `scale(${1 + 0.08 * lit(f, 70, 96)})`, boxShadow: `0 10px 22px -10px #6247e0, 0 0 0 ${8 * lit(f, 70, 96)}px #7a5cf22a` }}>↑</div>
        </div>
      </Window>
      <Cursor show={[60, 106]} keys={[{ at: 60, x: 1260, y: 1010 }, { at: 86, x: 1140, y: 905 }]} clicks={[88]} />
      <Cursor show={[296, 360]} keys={[{ at: 296, x: 820, y: 900 }, { at: 326, x: 330, y: 596 }]} clicks={[328]} />
      <Cursor show={[528, 600]} keys={[{ at: 528, x: 1250, y: 520 }, { at: 552, x: 1110, y: 322 }, { at: 576, x: 1000, y: 446 }]} clicks={[554, 580]} />

      {/* right panel: terminal, then preview and changes */}
      <Window x={1240} y={300} w={540} h={660} start={122} title={f < 410 ? t.sandbox : t.preview} dark={f < 410} glow={lit(f, 140, 260) * 0.6 + lit(f, 410, 515) * 0.6}>
        {f < 410 ? (
          <div style={{ padding: "22px 24px", fontFamily: MONO, fontSize: 18, lineHeight: 1.9, color: "#cfcaf5" }}>
            {[["$ rg -n theme src/views", 150], ["src/views/Settings.vue:42  <ThemeCard/>", 162], ["$ apply_patch theme.ts", 186], ["+ export const themes = { light, dark }", 198], ["$ npm test", 218], ["✓ 12 passed  (1.8s)", 236]].map(([l, at]) =>
              f >= (at as number) && <div key={l as string} style={{ color: (l as string).startsWith("✓") ? "#8ee6b5" : (l as string).startsWith("+") ? "#b8a6ff" : undefined, ...enter(f, fps, at as number) }}>{l}</div>)}
          </div>
        ) : (
          <div style={{ position: "absolute", inset: 0, background: interpolate(dark, [0, 1], [0, 1]) > 0.5 ? "#17161f" : "#f7f7fa", transition: "none" }}>
            <div style={{ position: "absolute", inset: 0, background: "#f7f7fa", opacity: 1 - dark }} />
            <div style={{ position: "absolute", inset: 0, background: "#17161f", opacity: dark }} />
            <div style={{ position: "relative", padding: 30 }}>
              <div style={{ fontFamily: FONT, fontSize: 34, fontWeight: 600, color: dark > 0.5 ? "#f1f0ff" : C.ink }}>{t.page}</div>
              <div style={{ marginTop: 18, padding: 22, borderRadius: 18, background: dark > 0.5 ? "#23212e" : "#fff", border: `1px solid ${dark > 0.5 ? "#34314a" : "#e7e5ef"}` }}>
                <div style={{ fontSize: 22, fontWeight: 600, color: dark > 0.5 ? "#e9e7ff" : C.ink }}>{t.theme}</div>
                <div style={{ display: "flex", gap: 14, marginTop: 16 }}>
                  {[t.sys, t.light, t.dark].map((n, i) => {
                    const on = (i === 2 && dark > 0.5) || (i === 0 && dark <= 0.5);
                    return (
                      <div key={n} style={{ flex: 1, padding: 10, borderRadius: 14, border: `2px solid ${on ? C.violet : dark > 0.5 ? "#34314a" : "#e5e3ee"}`, textAlign: "center", fontSize: 18, color: dark > 0.5 ? "#d9d6f0" : C.text }}>
                        <div style={{ height: 58, borderRadius: 9, marginBottom: 8, background: i === 0 ? "linear-gradient(90deg,#fff 50%,#1b1a22 50%)" : i === 1 ? "#eceaf3" : "#1b1a22", border: "1px solid #0000001a" }} />{n}
                      </div>
                    );
                  })}
                </div>
              </div>
            </div>
            <div style={{ position: "absolute", left: 24, right: 24, bottom: 24, padding: "18px 20px", borderRadius: 18, background: "#ffffffee", border: "1px solid #e4e0f5", ...enter(f, fps, 430) }}>
              <div style={{ fontSize: 20, fontWeight: 600, color: C.ink, marginBottom: 10 }}>{t.changes}</div>
              {[["src/styles/theme.ts", "+31", "−2"], ["src/views/Settings.vue", "+11", "−5"]].map(([file, add, del], i) => (
                <div key={file} style={{ display: "flex", justifyContent: "space-between", fontFamily: MONO, fontSize: 17, padding: "6px 0", ...enter(f, fps, 440 + i * 8) }}>
                  <span style={{ color: C.text }}>{file}</span><span><span style={{ color: C.mint }}>{add}</span>  <span style={{ color: C.red }}>{del}</span></span>
                </div>
              ))}
            </div>
          </div>
        )}
      </Window>

      {/* model switch dropdown */}
      {f >= 556 && f < 600 && (
        <Card x={890} y={356} w={290} h={136} start={556} exit={584} radius={18}>
          {[["claude", "Claude Code"], ["codex", "Codex"]].map(([logo, name], i) => (
            <div key={name} style={{ display: "flex", alignItems: "center", gap: 12, padding: "16px 20px", background: i === 1 && f > 576 ? "#f1edff" : undefined, fontSize: 20, fontWeight: 600, color: C.text }}>
              <Logo name={logo} size={24} />{name}
            </div>
          ))}
        </Card>
      )}
      {f >= switched && <Badge style={{ position: "absolute", left: 846, top: 368, ...enter(f, fps, switched) }} color="#13795b" bg="#dff6ec"><Icon name="check" size={20} color={C.mint} stroke={2.6} />{t.keep}</Badge>}
      <Ripple x={1160} y={950} at={sent - 2} />
    </Scene>
  );
};
