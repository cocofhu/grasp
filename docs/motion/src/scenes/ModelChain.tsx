import React from "react";
import { useCurrentFrame, useVideoConfig } from "remotion";
import { Badge, Beam, C, Card, FONT, Hud, Icon, Lang, Logo, MONO, Ripple, Scene, Step, curve, enter, lit } from "../kit";

const T = {
  zh: {
    label: "Grasp · 模型组与智能体", creds: "账号", platform: "Claude Code 平台授权", api: "兼容 API 账号", group: "模型组 · 主力", tool: "编码工具", account: "账号", main: "主模型", aux: "辅助模型", reasoning: "推理",
    agent: "实现 Agent", inherit: "继承默认配置", chosen: "选择模型组", backup: "备选", defaultMark: "默认组", session: "Solo · 本轮", run: "运行信息",
    steps: [
      ["保存账号", "在凭据里保存工具平台授权或兼容的 API 账号，密钥只放在这里。", "账号"],
      ["组成模型组", "模型组把编码工具、账号、主模型、辅助模型和推理参数存成一条配置。", "模型组"],
      ["绑定到 Agent", "Agent 继承默认配置，或选一个或多个组并指定默认组；自动运行用默认组的主模型。", "绑定"],
      ["每轮按选择执行", "会话里切换模型组从下一轮生效，回复旁的运行信息记录实际的工具、模型和用量。", "执行"],
    ],
  },
  en: {
    label: "Grasp · Model groups and agents", creds: "Accounts", platform: "Claude Code platform login", api: "Compatible API account", group: "Model group · Primary", tool: "Coding tool", account: "Account", main: "Main model", aux: "Auxiliary", reasoning: "Reasoning",
    agent: "Implement agent", inherit: "Inherit defaults", chosen: "Choose groups", backup: "Backup", defaultMark: "Default", session: "Solo · this turn", run: "Run info",
    steps: [
      ["Save accounts", "Save tool platform logins or compatible API accounts under Credentials; secrets live only there.", "Accounts"],
      ["Build a model group", "A group stores the coding tool, account, main and auxiliary models, and reasoning settings.", "Group"],
      ["Bind it to an agent", "Agents inherit defaults or pick groups with a default; automatic runs use the default group's main model.", "Bind"],
      ["Each turn follows the choice", "Switching groups takes effect next turn; run info records the actual tool, model and usage.", "Run"],
    ],
  },
};

const S = [0, 110, 230, 350];
export const MODELCHAIN_FRAMES = 480;

export const ModelChain: React.FC<{ lang: Lang }> = ({ lang }) => {
  const t = T[lang];
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const steps: Step[] = t.steps.map(([title, body, short], i) => ({ at: S[i], title, body, short }));
  const shots = [
    { at: 0, x: 420, y: 650, s: 1.08 },
    { at: S[1], dur: 40, x: 800, y: 650, s: 1.0 },
    { at: S[2], dur: 40, x: 1200, y: 650, s: 1.0 },
    { at: S[3], dur: 40, x: 1500, y: 650, s: 1.04 },
    { at: 450, dur: 30, x: 960, y: 650, s: 0.8 },
  ];
  const row = (label: string, value: React.ReactNode, at: number) => (
    <div key={label} style={{ display: "flex", alignItems: "center", justifyContent: "space-between", padding: "11px 0", borderBottom: `1px solid ${C.line}`, fontSize: 18, ...enter(f, fps, at) }}>
      <span style={{ color: C.sub }}>{label}</span><span style={{ fontWeight: 600, color: C.ink, display: "flex", alignItems: "center", gap: 8 }}>{value}</span>
    </div>
  );
  const pickDefault = f >= S[2] + 70;
  return (
    <Scene shots={shots} hud={<Hud label={t.label} steps={steps} end={MODELCHAIN_FRAMES} />}>
      <Card x={90} y={400} w={420} h={440} start={4} glow={lit(f, 0, S[1])}>
        <div style={{ padding: "22px 24px 8px", fontSize: 16, fontWeight: 600, letterSpacing: "0.08em", color: C.faint }}>{t.creds.toUpperCase()}</div>
        {[["claude", t.platform, "oauth"], ["", t.api, "https://api.example.com/v1"]].map(([logo, name, sub], i) => (
          <div key={name} style={{ margin: "10px 24px", padding: "16px 18px", borderRadius: 16, background: "#faf9ff", border: "1px solid #ebe7f8", ...enter(f, fps, 10 + i * 12) }}>
            <div style={{ display: "flex", alignItems: "center", gap: 12 }}>{logo ? <Logo name={logo} size={26} /> : <Icon name="key" size={26} />}<span style={{ fontSize: 20, fontWeight: 600, color: C.ink }}>{name}</span></div>
            <div style={{ marginTop: 6, fontFamily: MONO, fontSize: 15, color: C.sub }}>{sub}</div>
          </div>
        ))}
        <div style={{ margin: "14px 24px", display: "flex", alignItems: "center", gap: 10, fontSize: 16, color: C.sub, ...enter(f, fps, 40) }}><Icon name="lock" size={20} color={C.faint} />API Key · Token</div>
      </Card>
      <Beam pts={curve([510, 560], [600, 560])} start={S[1] + 4} dur={20} comets={2} />
      <Card x={600} y={380} w={440} h={480} start={S[1] + 2} tone="violet" glow={lit(f, S[1], S[2])}>
        <div style={{ display: "flex", alignItems: "center", gap: 12, padding: "22px 24px 8px" }}><Icon name="chip" size={30} /><span style={{ fontFamily: FONT, fontSize: 26, fontWeight: 600, color: C.ink }}>{t.group}</span></div>
        <div style={{ padding: "4px 24px" }}>
          {row(t.tool, <><Logo name="claude" size={20} />Claude Code</>, S[1] + 14)}
          {row(t.account, t.platform, S[1] + 22)}
          {row(t.main, <span style={{ fontFamily: MONO, fontSize: 17 }}>claude-sonnet-4</span>, S[1] + 30)}
          {row(t.aux, <span style={{ fontFamily: MONO, fontSize: 17 }}>claude-haiku</span>, S[1] + 38)}
          {row(t.reasoning, "high", S[1] + 46)}
        </div>
      </Card>
      <Beam pts={curve([1040, 600], [1130, 600])} start={S[2] + 4} dur={20} comets={2} />
      <Card x={1130} y={400} w={400} h={440} start={S[2]} glow={lit(f, S[2], S[3])}>
        <div style={{ display: "flex", alignItems: "center", gap: 12, padding: "22px 24px 8px" }}><Icon name="user" size={30} /><span style={{ fontFamily: FONT, fontSize: 26, fontWeight: 600, color: C.ink }}>{t.agent}</span></div>
        <div style={{ padding: "8px 24px" }}>
          {[t.inherit, t.chosen].map((opt, i) => {
            const on = i === 1 ? f >= S[2] + 30 : f < S[2] + 30;
            return (
              <div key={opt} style={{ display: "flex", alignItems: "center", gap: 12, marginBottom: 10, padding: "12px 14px", borderRadius: 14, border: `1.5px solid ${on ? C.violet : "#ebe7f8"}`, background: on ? "#f3efff" : "#fff", fontSize: 19, fontWeight: 600, color: on ? C.violetDeep : C.text }}>
                <span style={{ width: 20, height: 20, borderRadius: 10, border: `2px solid ${on ? C.violet : "#cfc9e6"}`, display: "grid", placeItems: "center" }}>{on && <span style={{ width: 10, height: 10, borderRadius: 5, background: C.violet }} />}</span>{opt}
              </div>
            );
          })}
          {f >= S[2] + 40 && [t.group.split(" · ")[1] ?? "Primary", t.backup].map((g, i) => (
            <div key={g} style={{ display: "flex", alignItems: "center", gap: 10, margin: "8px 0 0 32px", padding: "10px 14px", borderRadius: 12, background: "#faf9ff", border: "1px solid #ebe7f8", fontSize: 18, color: C.text, ...enter(f, fps, S[2] + 40 + i * 10) }}>
              <Icon name="chip" size={20} />{g}
              {i === 0 && pickDefault && <Badge style={{ marginLeft: "auto", fontSize: 14, padding: "3px 10px", ...enter(f, fps, S[2] + 70) }} color="#9a5a06" bg="#fff1d6">★ {t.defaultMark}</Badge>}
            </div>
          ))}
        </div>
      </Card>
      <Beam pts={curve([1530, 600], [1620, 600])} start={S[3] + 4} dur={20} comets={2} />
      <Card x={1620} y={400} w={420} h={440} start={S[3]} glow={lit(f, S[3], 480)}>
        <div style={{ padding: "22px 24px 10px", fontFamily: FONT, fontSize: 24, fontWeight: 600, color: C.ink }}>{t.session}</div>
        <div style={{ margin: "4px 24px", display: "flex", alignItems: "center", gap: 10, padding: "10px 14px", borderRadius: 999, background: "#fff", border: "1px solid #e2ddf5", fontSize: 18, fontWeight: 600, width: "fit-content", ...enter(f, fps, S[3] + 10) }}><Logo name="claude" size={20} />{t.group.split(" · ")[1] ?? "Primary"} ▾</div>
        <div style={{ margin: "18px 24px", padding: "16px 18px", borderRadius: 16, background: "#faf9ff", border: "1px solid #ebe7f8", ...enter(f, fps, S[3] + 40) }}>
          <div style={{ fontSize: 16, fontWeight: 600, letterSpacing: "0.06em", color: C.faint }}>{t.run.toUpperCase()}</div>
          {["Claude Code", "claude-sonnet-4", `${t.reasoning}: high`, "12.4k tokens"].map((v, i) => <div key={v} style={{ marginTop: 8, fontFamily: MONO, fontSize: 17, color: C.text, ...enter(f, fps, S[3] + 50 + i * 8) }}>{v}</div>)}
        </div>
      </Card>
      <Ripple x={1830} y={720} at={S[3] + 48} />
    </Scene>
  );
};
