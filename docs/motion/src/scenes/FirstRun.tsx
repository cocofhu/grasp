import React from "react";
import { useCurrentFrame, useVideoConfig } from "remotion";
import { Badge, Beam, C, Card, FONT, Hud, Icon, Lang, Logo, MONO, Ripple, Scene, Step, Window, curve, enter, lit } from "../kit";

const T = {
  zh: {
    label: "Grasp · 首次运行", wizard: "首次引导", stages: ["偏好", "凭据", "工具与模型", "Git", "Agent 团队", "发布"],
    cred: "Claude Code 平台授权", group: "模型组 · 主力", repo: "github.com/acme/web.git", skip: "可跳过",
    agents: ["需求澄清", "代码实现", "测试评审", "交付"], solo: "Solo Agent", flow: "默认工作流", published: "已发布",
    steps: [
      ["保存凭据", "选编码工具授权或通用模型 API，保存账号。", "凭据"],
      ["选工具和模型", "把编码工具、账号和主模型保存为模型组。", "模型"],
      ["登记仓库", "可以登记一个 Git 仓库；只验证对话时跳过。", "仓库"],
      ["生成 Agent 团队", "按参考编制创建四个角色，并给 Solo 准备一个空白 Agent。", "团队"],
      ["发布默认工作流", "预览后发布：需求澄清 → 实现 → 测试评审 → 交付。", "发布"],
    ],
  },
  en: {
    label: "Grasp · First run", wizard: "Setup wizard", stages: ["Preferences", "Credentials", "Tools and models", "Git", "Agent team", "Publish"],
    cred: "Claude Code platform login", group: "Model group · Primary", repo: "github.com/acme/web.git", skip: "Optional",
    agents: ["Clarify", "Implement", "Test review", "Deliver"], solo: "Solo agent", flow: "Default workflow", published: "Published",
    steps: [
      ["Save a credential", "Choose a coding tool login or a generic model API and save the account.", "Credential"],
      ["Choose tool and model", "Save the coding tool, account and main model as a model group.", "Model"],
      ["Register a repository", "Optionally register one Git repository; skip it to test chat only.", "Repo"],
      ["Create the agent team", "Four roles are created from the reference roster, plus a blank agent for Solo.", "Team"],
      ["Publish the default workflow", "Preview and publish: clarify → implement → test review → deliver.", "Publish"],
    ],
  },
};

const S = [0, 90, 180, 270, 380];
export const FIRSTRUN_FRAMES = 520;

export const FirstRun: React.FC<{ lang: Lang }> = ({ lang }) => {
  const t = T[lang];
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const steps: Step[] = t.steps.map(([title, body, short], i) => ({ at: S[i], title, body, short }));
  const stage = f < S[1] ? 1 : f < S[2] ? 2 : f < S[3] ? 3 : f < S[4] ? 4 : 5;
  const shots = [
    { at: 0, x: 960, y: 650, s: 0.96 },
    { at: S[4], dur: 40, x: 960, y: 640, s: 0.94 },
    { at: 490, dur: 30, x: 960, y: 650, s: 0.9 },
  ];
  const panel = (at: number, until: number, children: React.ReactNode) => f >= at && f < until && <div key={at} style={{ position: "absolute", inset: "30px 34px", ...enter(f, fps, at, until - 12) }}>{children}</div>;
  const field = (label: string, value: React.ReactNode, at: number) => (
    <div key={label} style={{ marginBottom: 16, ...enter(f, fps, at) }}>
      <div style={{ fontSize: 17, color: C.sub, marginBottom: 6 }}>{label}</div>
      <div style={{ height: 54, borderRadius: 14, border: "1.5px solid #e2ddf5", background: "#fff", padding: "0 18px", display: "flex", alignItems: "center", gap: 10, fontSize: 20, color: C.ink }}>{value}</div>
    </div>
  );
  return (
    <Scene shots={shots} hud={<Hud label={t.label} steps={steps} end={FIRSTRUN_FRAMES} />}>
      <Window x={180} y={330} w={1560} h={630} start={4} title={t.wizard}>
        <div style={{ position: "absolute", left: 0, top: 0, bottom: 0, width: 320, borderRight: `1px solid ${C.line}`, padding: "26px 22px" }}>
          {t.stages.map((name, i) => {
            const done = i < stage, on = i === stage;
            return (
              <div key={name} style={{ display: "flex", alignItems: "center", gap: 14, marginBottom: 10, padding: "13px 14px", borderRadius: 14, background: on ? "#f3efff" : undefined, color: on ? C.violetDeep : done ? C.text : C.faint, fontSize: 19, fontWeight: on ? 600 : 500 }}>
                <span style={{ width: 30, height: 30, borderRadius: 15, display: "grid", placeItems: "center", background: done ? C.mint : on ? C.violet : "#ecebf3", color: "#fff", fontSize: 15, fontWeight: 700 }}>{done ? "✓" : i + 1}</span>{name}
              </div>
            );
          })}
        </div>
        <div style={{ position: "absolute", left: 320, right: 0, top: 0, bottom: 0 }}>
          {panel(0, S[1], <>{field(t.stages[1], <><Logo name="claude" size={22} />{t.cred}</>, 10)}{field("API Key", "••••••••••••••••", 24)}</>)}
          {panel(S[1], S[2], <>{field(t.stages[2], <><Logo name="claude" size={22} />Claude Code</>, S[1] + 8)}{field(t.group, <span style={{ fontFamily: MONO }}>claude-sonnet-4</span>, S[1] + 20)}</>)}
          {panel(S[2], S[3], <>{field("Git", <><Logo name="github" size={22} /><span style={{ fontFamily: MONO, fontSize: 18 }}>{t.repo}</span></>, S[2] + 8)}<Badge style={enter(f, fps, S[2] + 24)} bg="#f3f1fa" color={C.sub}>{t.skip}</Badge></>)}
          {panel(S[3], S[4], (
            <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 16 }}>
              {[...t.agents, t.solo].map((a, i) => (
                <div key={a} style={{ display: "flex", alignItems: "center", gap: 14, padding: "18px 20px", borderRadius: 18, background: i === 4 ? "#fff" : "#f7f5ff", border: "1px solid #e4def8", ...enter(f, fps, S[3] + 8 + i * 10) }}>
                  <Icon name={i === 4 ? "spark" : "user"} size={28} /><span style={{ fontFamily: FONT, fontSize: 22, fontWeight: 600, color: C.ink }}>{a}</span>
                  {f >= S[3] + 20 + i * 10 && <Icon name="check" size={22} color={C.mint} stroke={2.6} />}
                </div>
              ))}
            </div>
          ))}
          {f >= S[4] && (
            <div style={{ position: "absolute", inset: "30px 34px", ...enter(f, fps, S[4]) }}>
              <div style={{ display: "flex", alignItems: "center", gap: 14 }}>
                <span style={{ fontFamily: FONT, fontSize: 28, fontWeight: 600, color: C.ink }}>{t.flow}</span>
                {f >= S[4] + 70 && <Badge style={enter(f, fps, S[4] + 70)} color="#13795b" bg="#dff6ec">✓ {t.published}</Badge>}
              </div>
              <div style={{ position: "relative", height: 300, marginTop: 30 }}>
                {t.agents.map((a, i) => (
                  <div key={a} style={{ position: "absolute", left: i * 290, top: 80, width: 230, padding: "22px 20px", borderRadius: 18, background: "#f7f5ff", border: "1.5px solid #cfc3fb", fontFamily: FONT, fontSize: 22, fontWeight: 600, color: C.ink, textAlign: "center", ...enter(f, fps, S[4] + 10 + i * 8) }}>{a}</div>
                ))}
              </div>
            </div>
          )}
        </div>
      </Window>
      {[0, 1, 2].map(i => <Beam key={i} pts={curve([534 + 230 + i * 290, 598], [534 + (i + 1) * 290, 598])} start={S[4] + 30 + i * 8} dur={18} comets={1} track={false} />)}
      <Ripple x={1500} y={430} at={S[4] + 70} color={C.mint} size={260} />
    </Scene>
  );
};
