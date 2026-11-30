import React from "react";
import { useCurrentFrame, useVideoConfig } from "remotion";
import { Badge, Beam, C, Card, FONT, Hud, Icon, Lang, Logo, MONO, Ripple, Scene, Step, Window, curve, enter, lit } from "../kit";

const T = {
  zh: {
    label: "Grasp · 仓库与 Git 授权", creds: "工作区凭据", repos: "仓库", sandbox: "沙箱 · 工作目录", pr: "设置页支持深色模式", prMeta: "已创建 PR",
    token: "GitHub Token", tokenScope: "github.com", ssh: "SSH 密钥", sshScope: "git.example.com · known_hosts",
    steps: [
      ["登记凭据和仓库", "凭据按主机或仓库地址生效，每个仓库选用与协议、主机匹配的凭据。", "登记"],
      ["注入沙箱", "Token、SSH 私钥和 known_hosts 写入仅 root 可读的凭据目录，Git 和 gh 按仓库地址各选一个身份。", "注入"],
      ["克隆到工作区", "每个仓库克隆到工作区下的同名目录，分支和提交身份按仓库设置。", "克隆"],
      ["推送并创建 PR", "Agent 用 git 推送分支，再用 gh 或 glab 创建 PR / MR。", "交付"],
    ],
  },
  en: {
    label: "Grasp · Repositories and Git access", creds: "Workspace credentials", repos: "Repositories", sandbox: "Sandbox · workspace", pr: "Dark mode for settings", prMeta: "PR opened",
    token: "GitHub token", tokenScope: "github.com", ssh: "SSH key", sshScope: "git.example.com · known_hosts",
    steps: [
      ["Register credentials and repos", "Credentials apply per host or repository URL; each repo picks one matching its protocol and host.", "Register"],
      ["Inject into the sandbox", "Tokens, SSH keys and known_hosts go to a root-only directory; Git and gh pick one identity per repository URL.", "Inject"],
      ["Clone into the workspace", "Each repository clones into its own folder with its branch and commit identity.", "Clone"],
      ["Push and open a PR", "The agent pushes the branch with git, then opens a PR / MR with gh or glab.", "Deliver"],
    ],
  },
};

const S = [0, 120, 240, 360];
export const GITAUTH_FRAMES = 490;

export const GitAuth: React.FC<{ lang: Lang }> = ({ lang }) => {
  const t = T[lang];
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const steps: Step[] = t.steps.map(([title, body, short], i) => ({ at: S[i], title, body, short }));
  const shots = [
    { at: 0, x: 560, y: 650, s: 1.04 },
    { at: S[1], dur: 40, x: 960, y: 650, s: 0.92 },
    { at: S[2], dur: 40, x: 1380, y: 650, s: 1.04 },
    { at: S[3], dur: 40, x: 1380, y: 660, s: 1.04 },
    { at: 460, dur: 30, x: 960, y: 650, s: 0.9 },
  ];
  const repo = (i: number) => [
    { name: "web", url: "github.com/acme/web.git", cred: t.token, logo: "github", branch: "main", author: "alice · alice@acme.dev" },
    { name: "infra", url: "git@git.example.com:ops/infra.git", cred: t.ssh, logo: "", branch: "release", author: "deploy-bot · bot@acme.dev" },
  ][i];
  const line = (at: number, text: string, color = "#e9e7ff") => f >= at && <div key={text} style={{ color, ...enter(f, fps, at) }}>{text}</div>;
  return (
    <Scene shots={shots} hud={<Hud label={t.label} steps={steps} end={GITAUTH_FRAMES} />}>
      <Card x={100} y={340} w={680} h={250} start={4} glow={lit(f, 0, S[1]) * 0.6}>
        <div style={{ padding: "20px 24px 6px", fontSize: 16, fontWeight: 600, letterSpacing: "0.08em", color: C.faint }}>{t.creds.toUpperCase()}</div>
        {[[t.token, t.tokenScope, "github"], [t.ssh, t.sshScope, "key"]].map(([name, scope, icon], i) => (
          <div key={name} style={{ display: "flex", alignItems: "center", gap: 14, margin: "8px 24px", padding: "14px 16px", borderRadius: 14, background: "#faf9ff", border: "1px solid #ebe7f8", ...enter(f, fps, 10 + i * 10) }}>
            {icon === "github" ? <Logo name="github" size={28} /> : <Icon name="key" size={28} />}
            <div><div style={{ fontSize: 20, fontWeight: 600, color: C.ink }}>{name}</div><div style={{ fontFamily: MONO, fontSize: 15, color: C.sub }}>{scope}</div></div>
            <Icon name="lock" size={22} color={C.faint} />
          </div>
        ))}
      </Card>
      <Card x={100} y={620} w={680} h={330} start={30} glow={lit(f, 30, S[1]) * 0.6}>
        <div style={{ padding: "20px 24px 6px", fontSize: 16, fontWeight: 600, letterSpacing: "0.08em", color: C.faint }}>{t.repos.toUpperCase()}</div>
        {[0, 1].map(i => {
          const r = repo(i);
          return (
            <div key={r.name} style={{ margin: "8px 24px", padding: "14px 16px", borderRadius: 14, background: "#fff", border: "1px solid #ebe7f8", ...enter(f, fps, 40 + i * 12) }}>
              <div style={{ display: "flex", alignItems: "center", gap: 12 }}>
                <span style={{ fontSize: 21, fontWeight: 600, color: C.ink }}>{r.name}</span>
                <span style={{ fontFamily: MONO, fontSize: 15, color: C.sub }}>{r.url}</span>
              </div>
              <div style={{ display: "flex", gap: 8, marginTop: 10 }}>
                <Badge style={{ fontSize: 15, padding: "4px 10px" }}>{r.cred}</Badge>
                <Badge style={{ fontSize: 15, padding: "4px 10px", fontFamily: MONO }} bg="#f3f1fa" color={C.sub}>{r.branch}</Badge>
              </div>
            </div>
          );
        })}
      </Card>

      <Beam pts={curve([780, 450], [1000, 470])} start={S[1] + 6} dur={26} comets={3} cometEvery={14} />
      <Beam pts={curve([780, 780], [1000, 700])} start={S[1] + 20} dur={26} comets={3} cometEvery={14} color={C.blue} color2="#6fd3ff" />

      <Window x={1000} y={340} w={840} h={610} start={S[1] - 6} title={t.sandbox} dark glow={lit(f, S[1], 480) * 0.6}>
        <div style={{ padding: "20px 26px", fontFamily: MONO, fontSize: 18, lineHeight: 1.85 }}>
          {line(S[1] + 20, "~/.grasp/git-credentials/           700", "#b8a6ff")}
          {line(S[1] + 34, "  0.secret  github.com            600", "#b8a6ff")}
          {line(S[1] + 46, "  1.secret  git.example.com       600", "#b8a6ff")}
          {line(S[1] + 62, "✓ credential.helper · sshCommand · gh", "#8ee6b5")}
          {line(S[2] + 6, "$ git clone … workspace/web     (main)")}
          {line(S[2] + 22, "$ git clone … workspace/infra   (release)")}
          {line(S[2] + 40, "  web    user.name  alice", "#cfcaf5")}
          {line(S[2] + 52, "  infra  user.name  deploy-bot", "#cfcaf5")}
          {line(S[3] + 6, "$ git push -u origin feat/dark-mode")}
          {line(S[3] + 26, "$ gh pr create --fill")}
          {line(S[3] + 44, "✓ https://github.com/acme/web/pull/128", "#8ee6b5")}
        </div>
      </Window>
      {f >= S[3] + 50 && (
        <Card x={1380} y={760} w={420} h={150} start={S[3] + 50}>
          <div style={{ display: "flex", alignItems: "center", gap: 16, padding: "24px 24px" }}>
            <Logo name="github" size={40} />
            <div><div style={{ fontSize: 21, fontWeight: 600, color: C.ink }}>#128 {t.pr}</div><Badge style={{ marginTop: 8, fontSize: 15, padding: "4px 10px" }} color="#13795b" bg="#dff6ec">{t.prMeta}</Badge></div>
          </div>
        </Card>
      )}
      <Ripple x={1590} y={835} at={S[3] + 52} color={C.mint} size={280} />
      <div style={{ position: "absolute", left: 1000, top: 300, fontFamily: FONT, fontSize: 1, color: "transparent" }}>.</div>
    </Scene>
  );
};
