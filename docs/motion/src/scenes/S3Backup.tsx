import React from "react";
import { interpolate, useCurrentFrame, useVideoConfig } from "remotion";
import { Badge, Beam, C, Card, FONT, Hud, Icon, Lang, MONO, Ripple, Scene, Step, curve, enter, inOut, lit, ramp } from "../kit";

const T = {
  zh: {
    label: "Grasp · 工作区备份到 S3", sandbox: "沙箱工作区", archive: "工作区归档", cap: "上限 4 GiB", bucket: "S3 存储桶", points: "恢复点", newest: "刚保存", older: "上一次", removed: "已淘汰", restore: "恢复最新成功版本",
    steps: [
      ["打包工作区", "停止时把工作区打成 gzip 归档，可重建的依赖和缓存目录不打包。", "打包"],
      ["分片上传", "按 8 MiB 分片上传到配置的存储桶，对象键带上 prefix。", "上传"],
      ["成功后再淘汰旧点", "新的恢复点上传并校验成功，才删除超出 keep 的旧点。", "淘汰"],
      ["恢复最新版本", "再次使用时下载最新成功的归档，解压回工作区。", "恢复"],
    ],
  },
  en: {
    label: "Grasp · Workspace backups to S3", sandbox: "Sandbox workspace", archive: "Workspace archive", cap: "Cap 4 GiB", bucket: "S3 bucket", points: "Restore points", newest: "Just saved", older: "Previous", removed: "Pruned", restore: "Restore latest good archive",
    steps: [
      ["Pack the workspace", "On stop the workspace becomes a gzip archive; rebuildable dependency and cache folders are skipped.", "Pack"],
      ["Multipart upload", "Parts of 8 MiB go to the configured bucket under the key prefix.", "Upload"],
      ["Prune only after success", "Older points beyond keep are deleted only after the new one uploads and verifies.", "Prune"],
      ["Restore the latest", "On next use the latest good archive downloads and unpacks into the workspace.", "Restore"],
    ],
  },
};

const S = [0, 140, 290, 410];
export const S3BACKUP_FRAMES = 550;
const FILES: [string, boolean][] = [["src/", true], ["package.json", true], ["node_modules/", false], ["README.md", true], [".venv/", false], ["__pycache__/", false], [".cache/", false]];

export const S3Backup: React.FC<{ lang: Lang }> = ({ lang }) => {
  const t = T[lang];
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const steps: Step[] = t.steps.map(([title, body, short], i) => ({ at: S[i], title, body, short }));
  const shots = [
    { at: 0, x: 620, y: 660, s: 1.08 },
    { at: S[1], dur: 40, x: 1100, y: 640, s: 0.98 },
    { at: S[2], dur: 40, x: 1480, y: 640, s: 1.08 },
    { at: S[3], dur: 40, x: 960, y: 640, s: 0.92 },
    { at: 520, dur: 30, x: 960, y: 640, s: 0.9 },
  ];
  const size = interpolate(ramp(f, 20, S[1] - 10, inOut), [0, 1], [0, 0.94]);
  const uploaded = ramp(f, S[1] + 20, S[2] - 20, (x: number) => x);
  const parts = 12;
  return (
    <Scene shots={shots} hud={<Hud label={t.label} steps={steps} end={S3BACKUP_FRAMES} />}>
      <Card x={120} y={360} w={440} h={600} start={4} tone="mint" glow={lit(f, 0, S[1]) + lit(f, S[3] + 40, 560)}>
        <div style={{ display: "flex", alignItems: "center", gap: 14, padding: "24px 26px" }}><Icon name="cube" size={40} color={C.mint} /><span style={{ fontFamily: FONT, fontSize: 28, fontWeight: 600, color: C.ink }}>{t.sandbox}</span></div>
        <div style={{ padding: "0 26px" }}>
          {FILES.map(([name, kept], i) => {
            const struck = !kept && f > 30 + i * 8;
            return (
              <div key={name} style={{ display: "flex", alignItems: "center", gap: 12, marginBottom: 10, padding: "10px 14px", borderRadius: 12, background: "#fff", border: "1px solid #cfeadf", fontFamily: MONO, fontSize: 19, color: struck ? C.faint : C.text, textDecoration: struck ? "line-through" : undefined, opacity: struck ? 0.55 : 1, ...enter(f, fps, 6 + i * 4) }}>
                <Icon name={name.endsWith("/") ? "archive" : "doc"} size={20} color={struck ? C.faint : C.mint} />{name}
                {struck && <span style={{ marginLeft: "auto", fontSize: 14, color: C.faint }}>skip</span>}
              </div>
            );
          })}
        </div>
      </Card>
      <Beam pts={curve([560, 620], [700, 620])} start={20} dur={24} comets={4} cometEvery={18} color={C.mint} color2={C.violet} until={S[1] + 10} />
      <Card x={700} y={470} w={420} h={250} start={20} glow={lit(f, 20, S[2])}>
        <div style={{ display: "flex", alignItems: "center", gap: 16, padding: "24px 26px" }}>
          <Icon name="archive" size={44} />
          <div><div style={{ fontFamily: FONT, fontSize: 26, fontWeight: 600, color: C.ink }}>{t.archive}</div><div style={{ fontFamily: MONO, fontSize: 17, color: C.sub }}>workspace.tar.gz · gzip</div></div>
        </div>
        <div style={{ margin: "4px 26px", height: 12, borderRadius: 6, background: "#ece8fb", overflow: "hidden" }}><div style={{ width: `${(size / 4) * 100}%`, height: "100%", background: "linear-gradient(90deg,#8b6cff,#4f8ff7)" }} /></div>
        <div style={{ display: "flex", justifyContent: "space-between", margin: "10px 26px", fontFamily: MONO, fontSize: 18, color: C.text }}><span>{size.toFixed(2)} GiB</span><span style={{ color: C.sub }}>{t.cap}</span></div>
        {f >= S[1] - 6 && <Badge style={{ margin: "4px 26px", fontSize: 16, padding: "4px 12px", fontFamily: MONO, ...enter(f, fps, S[1] - 6) }} bg="#f3f1fa" color={C.sub}>sha256 9f3a…c41e</Badge>}
      </Card>
      {/* multipart lanes */}
      <Beam pts={curve([1120, 560], [1300, 520])} start={S[1] + 10} dur={24} comets={6} cometEvery={22} until={S[2] - 10} />
      <Beam pts={curve([1120, 640], [1300, 600])} start={S[1] + 20} dur={24} comets={6} cometEvery={22} color={C.blue} color2="#6fd3ff" until={S[2] - 10} />
      {Array.from({ length: parts }, (_, i) => {
        const a = S[1] + 14 + i * 10;
        const p = ramp(f, a, a + 30, inOut);
        if (f < a || p >= 1) return null;
        const lane = i % 2;
        return <div key={i} style={{ position: "absolute", left: interpolate(p, [0, 1], [1110, 1290]), top: (lane ? 612 : 532) - Math.sin(p * Math.PI) * 30, padding: "4px 10px", borderRadius: 8, background: "#fff", border: "1px solid #ddd6f6", fontFamily: MONO, fontSize: 14, color: C.violetDeep, boxShadow: "0 8px 16px -10px rgba(60,40,160,.5)" }}>8 MiB</div>;
      })}
      {/* bucket */}
      <Card x={1300} y={360} w={540} h={600} start={S[1] - 10} glow={lit(f, S[1] + 10, S[3] + 10)}>
        <div style={{ display: "flex", alignItems: "center", gap: 16, padding: "24px 26px 12px" }}>
          <div style={{ width: 64, height: 64, borderRadius: 18, display: "grid", placeItems: "center", background: "#fff4e0" }}><Icon name="archive" size={36} color={C.amber} /></div>
          <div><div style={{ fontFamily: FONT, fontSize: 28, fontWeight: 600, color: C.ink }}>{t.bucket}</div><div style={{ fontFamily: MONO, fontSize: 16, color: C.sub }}>grasp-backups · path_style</div></div>
        </div>
        <div style={{ margin: "6px 26px 18px", padding: "10px 14px", borderRadius: 12, background: "#f7f6fb", fontFamily: MONO, fontSize: 15, color: C.sub }}>prod/conversation/…/archive.tar.gz</div>
        <div style={{ margin: "0 26px", height: 10, borderRadius: 5, background: "#f3ecdd", overflow: "hidden" }}><div style={{ width: `${uploaded * 100}%`, height: "100%", background: `linear-gradient(90deg,${C.amber},#f7c56b)` }} /></div>
        <div style={{ margin: "22px 26px 10px", fontSize: 16, fontWeight: 600, letterSpacing: "0.08em", color: C.faint }}>{t.points.toUpperCase()} · keep: 1</div>
        {[
          { label: t.newest, at: S[2] - 16, date: "11-30 21:40", fresh: true },
          { label: t.older, at: 0, date: "11-29 18:12", fresh: false },
        ].map((p, i) => {
          const gone = !p.fresh && f > S[2] + 50;
          const ok = p.fresh && f > S[2] + 14;
          return f >= p.at && (
            <div key={p.label} style={{ display: "flex", alignItems: "center", gap: 14, margin: "0 26px 12px", padding: "14px 16px", borderRadius: 14, background: "#fff", border: `1.5px solid ${ok ? "#b6e7d3" : "#ebe7f4"}`, opacity: gone ? 0.45 : 1, textDecoration: gone ? "line-through" : undefined, ...enter(f, fps, p.at) }}>
              <Icon name={ok ? "check" : gone ? "x" : "clock"} size={22} color={ok ? C.mint : gone ? C.red : C.faint} stroke={2.4} />
              <span style={{ fontSize: 19, fontWeight: 600, color: C.text }}>{p.label}</span>
              <span style={{ marginLeft: "auto", fontFamily: MONO, fontSize: 16, color: C.sub }}>{gone ? t.removed : p.date}</span>
            </div>
          );
        })}
      </Card>
      <Ripple x={1570} y={780} at={S[2] + 14} color={C.mint} size={260} />
      {/* restore */}
      <Beam pts={[[1300, 880], [1000, 920], [720, 920], [560, 880]]} start={S[3] + 10} dur={34} comets={4} cometEvery={14} color={C.amber} color2={C.mint} />
      {f >= S[3] + 30 && <Badge style={{ position: "absolute", left: 740, top: 880, ...enter(f, fps, S[3] + 30) }} color="#13795b" bg="#dff6ec"><Icon name="check" size={18} color={C.mint} stroke={2.6} />{t.restore}</Badge>}
      <Ripple x={340} y={660} at={S[3] + 50} color={C.mint} size={360} />
    </Scene>
  );
};
