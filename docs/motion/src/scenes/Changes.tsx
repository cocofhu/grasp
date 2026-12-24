import React from "react";
import { useCurrentFrame, useVideoConfig } from "remotion";
import { Badge, C, Card, Cursor, FONT, Hud, Icon, Lang, Logo, MONO, Scene, Step, Window, enter, lit } from "../kit";

const T = {
  zh: {
    label: "Grasp · 查看工作区改动", title: "Conversation · 设置页深色模式", changes: "更改", total: "累计改动 · 自首次检出", files: "文件", turn: "本轮改动", turnSub: "最近一轮前后对比",
    workspace: "工作区", current: "当前沙箱", archived: "归档 · 11-29 18:40", reply: "已把开关移到外观页，并补了对比度测试。",
    steps: [
      ["打开「更改」", "在会话右上角打开，按仓库看分支和累计增删。", "更改"],
      ["逐文件看差异", "点进仓库看每个文件的差异，带语法高亮和增删标记。", "差异"],
      ["只看本轮改动", "输入框上方的「本轮改动」对比最近一轮开始前后的文件。", "本轮"],
      ["切换工作区", "有多个工作区时切换查看；沙箱释放后仍能看最近的归档。", "工作区"],
    ],
  },
  en: {
    label: "Grasp · Workspace changes", title: "Conversation · Dark mode for settings", changes: "Changes", total: "Total · since first checkout", files: "Files", turn: "This turn", turnSub: "Before and after the last turn",
    workspace: "Workspace", current: "Current sandbox", archived: "Archive · 11-29 18:40", reply: "Moved the toggle to Appearance and added a contrast test.",
    steps: [
      ["Open Changes", "Open it at the top right of your session to see branches and totals per repository.", "Changes"],
      ["Diff each file", "Open a repository to see each file's diff with syntax highlighting.", "Diff"],
      ["Only this turn", "This turn above the composer compares files before and after the last turn.", "Turn"],
      ["Switch workspaces", "Switch between workspaces; the latest archive stays viewable after release.", "Workspace"],
    ],
  },
};

const S = [0, 120, 260, 380];
export const CHANGES_FRAMES = 520;
const DIFF: [string, string][] = [
  [" ", "export const themes = {"], ["-", "  light,"], ["+", "  light: lightTokens,"], ["+", "  dark: darkTokens,"], [" ", "}"], [" ", ""],
  ["+", "export function resolveTheme(mode: Mode) {"], ["+", "  return mode === 'system' ? systemTheme() : mode"], ["+", "}"],
];

export const Changes: React.FC<{ lang: Lang }> = ({ lang }) => {
  const t = T[lang];
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const steps: Step[] = t.steps.map(([title, body, short], i) => ({ at: S[i], title, body, short }));
  const shots = [
    { at: 0, x: 900, y: 640, s: 0.98 },
    { at: S[1], dur: 40, x: 1380, y: 650, s: 1.08 },
    { at: S[2], dur: 40, x: 1000, y: 660, s: 0.98 },
    { at: S[3], dur: 40, x: 1400, y: 600, s: 1.06 },
    { at: 490, dur: 30, x: 960, y: 640, s: 0.9 },
  ];
  const openAt = 60;
  const mode = f < S[1] + 30 ? "repos" : f < S[2] + 40 ? "diff" : f < S[3] ? "turn" : "repos";
  const diffLines = mode === "turn" ? DIFF.slice(6) : DIFF;
  return (
    <Scene shots={shots} hud={<Hud label={t.label} steps={steps} end={CHANGES_FRAMES} />}>
      <Window x={120} y={330} w={900} h={640} start={4} title={t.title}>
        <div style={{ position: "absolute", right: 22, top: -44, display: "flex", alignItems: "center", gap: 8, padding: "7px 16px", borderRadius: 999, background: f >= openAt ? "#efeaff" : "#fff", border: `1.5px solid ${f >= openAt ? C.violet : "#e2ddf5"}`, fontSize: 18, fontWeight: 600, color: f >= openAt ? C.violetDeep : C.text }}>
          <Icon name="code" size={20} />{t.changes}<span style={{ fontFamily: MONO, fontSize: 15 }}><span style={{ color: C.mint }}>+45</span> <span style={{ color: C.red }}>−8</span></span>
        </div>
        <div style={{ position: "absolute", left: 34, top: 40, width: 760 }}>
          {["read src/styles/theme.ts", "edit src/styles/theme.ts", "edit src/views/Settings.vue", "npm test · 13 passed"].map((l, i) => (
            <div key={l} style={{ display: "flex", alignItems: "center", gap: 12, marginBottom: 12, padding: "12px 16px", borderRadius: 14, background: "#faf9ff", border: "1px solid #ebe7f8", fontFamily: MONO, fontSize: 18, color: C.text, ...enter(f, fps, 8 + i * 6) }}>
              <Icon name="check" size={20} color={C.mint} stroke={2.6} />{l}
            </div>
          ))}
          <div style={{ marginTop: 10, fontSize: 22, color: C.text, ...enter(f, fps, 34) }}>{t.reply}</div>
        </div>
        <div style={{ position: "absolute", left: 34, right: 34, bottom: 28, height: 150, borderRadius: 22, background: "#fff", border: "1.5px solid #e8e4f6" }}>
          <div style={{ position: "absolute", left: 18, top: 16, display: "flex", alignItems: "center", gap: 10, padding: "8px 14px", borderRadius: 12, background: lit(f, S[2], S[3]) > 0.3 ? "#efeaff" : "#f7f6fb", border: `1.5px solid ${lit(f, S[2], S[3]) > 0.3 ? C.violet : "#ebe8f4"}`, fontSize: 18, fontWeight: 600, color: C.text }}>
            <Icon name="doc" size={18} />{t.turn}<span style={{ fontFamily: MONO, fontSize: 15 }}><span style={{ color: C.mint }}>+3</span> <span style={{ color: C.red }}>0</span></span>
          </div>
        </div>
      </Window>
      <Cursor show={[24, 110]} keys={[{ at: 24, x: 780, y: 700 }, { at: openAt - 4, x: 920, y: 305 }]} clicks={[openAt - 2]} />
      <Cursor show={[S[1] + 4, S[1] + 70]} keys={[{ at: S[1] + 4, x: 1500, y: 860 }, { at: S[1] + 26, x: 1300, y: 525 }, { at: S[1] + 50, x: 1260, y: 640 }]} clicks={[S[1] + 28, S[1] + 52]} />
      <Cursor show={[S[2] + 4, S[2] + 60]} keys={[{ at: S[2] + 4, x: 600, y: 760 }, { at: S[2] + 32, x: 260, y: 860 }]} clicks={[S[2] + 34]} />
      <Cursor show={[S[3] + 4, S[3] + 80]} keys={[{ at: S[3] + 4, x: 1600, y: 760 }, { at: S[3] + 26, x: 1560, y: 405 }, { at: S[3] + 52, x: 1520, y: 520 }]} clicks={[S[3] + 28, S[3] + 54]} />

      <Card x={1060} y={330} w={760} h={640} start={openAt} radius={24}>
        <div style={{ display: "flex", alignItems: "center", gap: 12, padding: "20px 24px", borderBottom: `1px solid ${C.line}` }}>
          <span style={{ fontFamily: FONT, fontSize: 26, fontWeight: 600, color: C.ink }}>{mode === "turn" ? t.turn : t.changes}</span>
          <span style={{ fontSize: 17, color: C.sub }}>{mode === "turn" ? t.turnSub : t.total}</span>
          <div style={{ marginLeft: "auto", display: "flex", alignItems: "center", gap: 8, padding: "7px 12px", borderRadius: 12, border: "1px solid #e2ddf5", fontSize: 17, color: C.text }}>
            {t.workspace}: <b>{f < S[3] + 56 ? t.current : t.archived}</b> ▾
          </div>
        </div>
        {f >= S[3] + 30 && f < S[3] + 60 && (
          <div style={{ position: "absolute", right: 22, top: 70, zIndex: 3, width: 300, borderRadius: 16, background: "#fff", border: "1px solid #e2ddf5", boxShadow: "0 20px 40px -20px rgba(60,40,160,.4)", ...enter(f, fps, S[3] + 30) }}>
            {[t.current, t.archived].map((w, i) => <div key={w} style={{ padding: "14px 18px", fontSize: 18, background: i === 1 && f > S[3] + 50 ? "#f1edff" : undefined }}>{w}</div>)}
          </div>
        )}
        {mode === "repos" ? (
          <div style={{ padding: 22 }}>
            {[["web", "feat/dark-mode", "+42", "−7"], ["api", "main", "+3", "−1"]].map(([repo, branch, add, del], i) => (
              <div key={repo} style={{ display: "flex", alignItems: "center", gap: 16, marginBottom: 14, padding: "18px 20px", borderRadius: 18, background: i === 0 && lit(f, S[1], S[1] + 40) > 0.3 ? "#f3efff" : "#fbfbfe", border: `1.5px solid ${i === 0 && lit(f, S[1], S[1] + 40) > 0.3 ? C.violet : "#eeebf7"}`, ...enter(f, fps, openAt + 10 + i * 8) }}>
                <Logo name="github" size={30} />
                <div><div style={{ fontSize: 23, fontWeight: 600, color: C.ink }}>{repo}</div><div style={{ fontFamily: MONO, fontSize: 17, color: C.sub }}>{branch}</div></div>
                <span style={{ marginLeft: "auto", fontFamily: MONO, fontSize: 20 }}><span style={{ color: C.mint }}>{add}</span>  <span style={{ color: C.red }}>{del}</span></span>
              </div>
            ))}
          </div>
        ) : (
          <div style={{ display: "flex", height: 560 }}>
            <div style={{ width: 260, borderRight: `1px solid ${C.line}`, padding: "16px 14px" }}>
              <div style={{ fontSize: 15, fontWeight: 600, letterSpacing: "0.08em", color: C.faint, marginBottom: 10 }}>{t.files.toUpperCase()}</div>
              {(mode === "turn" ? [["theme.ts", "+3", "0"]] : [["theme.ts", "+31", "−2"], ["Settings.vue", "+11", "−5"]]).map(([file, add, del], i) => (
                <div key={file} style={{ display: "flex", justifyContent: "space-between", padding: "10px 12px", borderRadius: 10, background: i === 0 ? "#f3efff" : undefined, fontFamily: MONO, fontSize: 16, color: C.text }}>
                  <span>{file}</span><span><span style={{ color: C.mint }}>{add}</span> <span style={{ color: C.red }}>{del}</span></span>
                </div>
              ))}
            </div>
            <div style={{ flex: 1, minWidth: 0, overflow: "hidden", padding: "16px 0", fontFamily: MONO, fontSize: 16, lineHeight: 1.9 }}>
              {diffLines.map(([kind, code], i) => (
                <div key={`${mode}${i}`} style={{ display: "flex", padding: "0 18px", background: kind === "+" ? "#e7f8f0" : kind === "-" ? "#fdeceb" : undefined, color: C.text, ...enter(f, fps, (mode === "turn" ? S[2] + 44 : S[1] + 56) + i * 4) }}>
                  <span style={{ width: 22, color: kind === "+" ? C.mint : kind === "-" ? C.red : C.faint }}>{kind}</span>
                  <span style={{ whiteSpace: "pre" }}>{code.split(/(\bexport\b|\bconst\b|\bfunction\b|\breturn\b)/).map((part, j) => <span key={j} style={{ color: /^(export|const|function|return)$/.test(part) ? C.violet : undefined }}>{part}</span>)}</span>
                </div>
              ))}
            </div>
          </div>
        )}
      </Card>
    </Scene>
  );
};
