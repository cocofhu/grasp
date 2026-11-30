import React from "react";
import {
  AbsoluteFill, Easing, Img, continueRender, delayRender, interpolate, spring, staticFile,
  useCurrentFrame, useVideoConfig,
} from "remotion";

export type Lang = "zh" | "en";

export const C = {
  ink: "#15132f", text: "#26334c", sub: "#5f6a84", faint: "#9aa3b8", line: "#e4e2f0",
  violet: "#7a5cf2", violetDeep: "#5a40cc", blue: "#4f8ff7", mint: "#1fbf8f", amber: "#f2a33a", red: "#ec5b56",
  glass: "rgba(255,255,255,0.86)",
};
export const FONT = "Geist, Inter, 'Noto Sans CJK SC', sans-serif";
export const TEXT_FONT = "Inter, 'Noto Sans CJK SC', sans-serif";
export const MONO = "'JetBrains Mono', 'Noto Sans Mono CJK SC', monospace";

// Fonts must be ready before the first frame is captured.
const fontHandle = delayRender("fonts");
Promise.all([
  ["Inter", "inter-latin-400-normal.woff2", "400"], ["Inter", "inter-latin-500-normal.woff2", "500"],
  ["Inter", "inter-latin-600-normal.woff2", "600"], ["Geist", "geist-latin.woff2", "400 600"],
  ["JetBrains Mono", "jetbrains-mono-latin-400-normal.woff2", "400"], ["JetBrains Mono", "jetbrains-mono-latin-500-normal.woff2", "500"],
].map(([family, file, weight]) => new FontFace(family, `url(${staticFile("fonts/" + file)})`, { weight }).load().then(face => (document.fonts as unknown as Set<FontFace>).add(face))))
  .then(() => document.fonts.load("600 20px 'Noto Sans CJK SC'"))
  .then(() => continueRender(fontHandle), () => continueRender(fontHandle));

export const expo = Easing.bezier(0.16, 1, 0.3, 1);
export const inOut = Easing.bezier(0.65, 0, 0.35, 1);

export const ramp = (f: number, a: number, b: number, ease = expo) =>
  interpolate(f, [a, b], [0, 1], { extrapolateLeft: "clamp", extrapolateRight: "clamp", easing: ease });

export function useSpring(start: number, damping = 18, mass = 0.9) {
  const frame = useCurrentFrame();
  const { fps } = useVideoConfig();
  return spring({ frame: frame - start, fps, config: { damping, mass, stiffness: 120 } });
}

/** Entrance used by every card: rise, scale and unblur on a spring. */
export function enter(frame: number, fps: number, start: number, exit?: number) {
  const s = spring({ frame: frame - start, fps, config: { damping: 17, mass: 0.85, stiffness: 120 } });
  const out = exit === undefined ? 0 : ramp(frame, exit, exit + 14, inOut);
  return {
    opacity: Math.min(1, s * 1.4) * (1 - out),
    transform: `translateY(${(1 - s) * 34 - out * 16}px) scale(${0.94 + s * 0.06 - out * 0.03})`,
    filter: `blur(${(1 - Math.min(1, s * 1.2)) * 10 + out * 8}px)`,
  } as React.CSSProperties;
}

export const Backdrop: React.FC<{ tint?: string }> = ({ tint = C.violet }) => {
  const f = useCurrentFrame();
  const blob = (x: number, y: number, r: number, color: string, speed: number, phase: number) => (
    <div style={{
      position: "absolute", width: r, height: r, borderRadius: "50%",
      left: x + Math.sin(f / speed + phase) * 60 - r / 2, top: y + Math.cos(f / (speed * 1.3) + phase) * 40 - r / 2,
      background: `radial-gradient(closest-side, ${color}, transparent)`,
    }} />
  );
  return (
    <AbsoluteFill style={{ background: "linear-gradient(160deg,#fbfaff 0%,#f1f0fb 55%,#eef3fd 100%)", overflow: "hidden" }}>
      {blob(300, 200, 1100, tint + "26", 90, 0)}
      {blob(1600, 300, 1000, "#4f8ff724", 110, 2)}
      {blob(1100, 1000, 1200, "#f5a5e01a", 130, 4)}
      <AbsoluteFill style={{
        backgroundImage: "radial-gradient(#6d55d61c 1.4px, transparent 1.6px)", backgroundSize: "36px 36px",
        maskImage: "radial-gradient(ellipse 75% 70% at 50% 50%, #000 30%, transparent 85%)",
      }} />
    </AbsoluteFill>
  );
};

export type Shot = { at: number; dur?: number; x: number; y: number; s: number };
/** Moves the world so (x, y) sits at the frame centre with scale s. */
export const Camera: React.FC<{ shots: Shot[]; children: React.ReactNode }> = ({ shots, children }) => {
  const f = useCurrentFrame();
  let cur = shots[0];
  let x = cur.x, y = cur.y, s = cur.s;
  for (let i = 1; i < shots.length; i++) {
    const next = shots[i];
    const t = ramp(f, next.at, next.at + (next.dur ?? 36), inOut);
    if (f < next.at) break;
    x = cur.x + (next.x - cur.x) * t; y = cur.y + (next.y - cur.y) * t; s = cur.s + (next.s - cur.s) * t;
    cur = { ...next, x, y, s };
  }
  const drift = Math.sin(f / 70) * 4;
  return (
    <AbsoluteFill style={{ transformOrigin: "0 0", transform: `translate(${960 - x * s}px, ${560 - y * s + drift}px) scale(${s})` }}>
      {children}
    </AbsoluteFill>
  );
};

export const Card: React.FC<{
  x: number; y: number; w: number; h: number; start: number; exit?: number; children?: React.ReactNode;
  tone?: "glass" | "dark" | "violet" | "mint" | "amber"; glow?: number; radius?: number; style?: React.CSSProperties;
}> = ({ x, y, w, h, start, exit, children, tone = "glass", glow = 0, radius = 26, style }) => {
  const f = useCurrentFrame();
  const { fps } = useVideoConfig();
  const tones = {
    glass: { background: C.glass, border: "1px solid rgba(122,92,242,0.14)", color: C.text },
    dark: { background: "linear-gradient(160deg,#1d1946,#15132f)", border: "1px solid #ffffff1c", color: "#e9e7ff" },
    violet: { background: "linear-gradient(160deg,#f7f4ff,#ece6ff)", border: "1px solid #cfc3fb", color: C.text },
    mint: { background: "linear-gradient(160deg,#f2fcf8,#e3f7ef)", border: "1px solid #b6e7d3", color: C.text },
    amber: { background: "linear-gradient(160deg,#fffaf0,#fff0d6)", border: "1px solid #f3d29a", color: C.text },
  }[tone];
  return (
    <div style={{
      position: "absolute", left: x, top: y, width: w, height: h, borderRadius: radius, overflow: "hidden",
      boxShadow: `0 1px 0 #ffffff inset, 0 30px 60px -30px rgba(40,28,120,0.35), 0 8px 18px -10px rgba(40,28,120,0.18)${glow ? `, 0 0 0 ${2 + glow * 3}px rgba(122,92,242,${0.25 * glow}), 0 0 ${40 * glow}px rgba(122,92,242,${0.45 * glow})` : ""}`,
      ...tones, ...enter(f, fps, start, exit), ...style,
    }}>{children}</div>
  );
};

type P = [number, number];
const bez = (p: P[], t: number): P => {
  const u = 1 - t;
  return [0, 1].map(k => u * u * u * p[0][k] + 3 * u * u * t * p[1][k] + 3 * u * t * t * p[2][k] + t * t * t * p[3][k]) as P;
};
/** Cubic beam between two points; bend sets how far the handles lean along x (or y when vertical). */
export function curve(a: P, b: P, vertical = false, bend = 0.5): P[] {
  if (vertical) { const m = (b[1] - a[1]) * bend; return [a, [a[0], a[1] + m], [b[0], b[1] - m], b]; }
  const m = (b[0] - a[0]) * bend; return [a, [a[0] + m, a[1]], [b[0] - m, b[1]], b];
}
export const Beam: React.FC<{
  pts: P[]; start: number; dur?: number; color?: string; color2?: string; width?: number; comets?: number;
  cometEvery?: number; until?: number; track?: boolean; dashed?: boolean;
}> = ({ pts, start, dur = 26, color = C.violet, color2 = C.blue, width = 4, comets = 1, cometEvery = 22, until, track = true, dashed }) => {
  const f = useCurrentFrame();
  const id = React.useId().replace(/:/g, "");
  const samples = Array.from({ length: 48 }, (_, i) => bez(pts, i / 47));
  let len = 0;
  for (let i = 1; i < samples.length; i++) len += Math.hypot(samples[i][0] - samples[i - 1][0], samples[i][1] - samples[i - 1][1]);
  const d = `M${pts[0][0]} ${pts[0][1]}C${pts[1][0]} ${pts[1][1]} ${pts[2][0]} ${pts[2][1]} ${pts[3][0]} ${pts[3][1]}`;
  const draw = ramp(f, start, start + dur, expo);
  const fade = until === undefined ? 1 : 1 - ramp(f, until, until + 16, inOut);
  const heads = [] as React.ReactNode[];
  for (let c = 0; c < comets; c++) {
    const t0 = start + c * cometEvery;
    const t = ramp(f, t0, t0 + dur + 10, inOut);
    if (f < t0 || t >= 1) continue;
    for (let k = 7; k >= 0; k--) {
      const [px, py] = bez(pts, Math.max(0, t - k * 0.022));
      heads.push(<circle key={`${c}-${k}`} cx={px} cy={py} r={k ? 7 - k * 0.6 : 9} fill={k ? color : "#fff"} opacity={k ? (1 - k / 8) * 0.55 : 1} filter={k ? undefined : `url(#g${id})`} />);
    }
  }
  return (
    <svg style={{ position: "absolute", left: 0, top: 0, overflow: "visible", opacity: fade }} width={1920} height={1080}>
      <defs>
        <linearGradient id={`l${id}`} gradientUnits="userSpaceOnUse" x1={pts[0][0]} y1={pts[0][1]} x2={pts[3][0]} y2={pts[3][1]}>
          <stop stopColor={color} /><stop offset="1" stopColor={color2} />
        </linearGradient>
        <filter id={`g${id}`} x="-200%" y="-200%" width="500%" height="500%"><feGaussianBlur stdDeviation="3" result="b" /><feMerge><feMergeNode in="b" /><feMergeNode in="SourceGraphic" /></feMerge></filter>
      </defs>
      {track && <path d={d} fill="none" stroke="#c9c4e4" strokeWidth={2} strokeDasharray="4 9" opacity={0.7} />}
      <path d={d} fill="none" stroke={`url(#l${id})`} strokeWidth={width} strokeLinecap="round" strokeDasharray={dashed ? "10 10" : `${len} ${len}`} strokeDashoffset={dashed ? -f * 1.4 : len * (1 - draw)} opacity={dashed ? draw : 1} />
      <path d={d} fill="none" stroke={color} strokeWidth={width * 4} strokeLinecap="round" strokeDasharray={`${len} ${len}`} strokeDashoffset={len * (1 - draw)} opacity={0.08} />
      {heads}
    </svg>
  );
};

export const Ripple: React.FC<{ x: number; y: number; at: number; color?: string; size?: number }> = ({ x, y, at, color = C.violet, size = 180 }) => {
  const f = useCurrentFrame();
  return (
    <>
      {[0, 8].map(delay => {
        const t = ramp(f, at + delay, at + delay + 34, expo);
        if (f < at + delay || t >= 1) return null;
        return <div key={delay} style={{ position: "absolute", left: x - size / 2, top: y - size / 2, width: size, height: size, borderRadius: "50%", border: `3px solid ${color}`, opacity: (1 - t) * 0.7, transform: `scale(${0.2 + t})` }} />;
      })}
    </>
  );
};

export const Cursor: React.FC<{ keys: { at: number; x: number; y: number }[]; clicks?: number[]; show?: [number, number] }> = ({ keys, clicks = [], show }) => {
  const f = useCurrentFrame();
  if (show && (f < show[0] || f > show[1])) return null;
  let x = keys[0].x, y = keys[0].y;
  for (let i = 1; i < keys.length; i++) {
    const t = ramp(f, keys[i - 1].at, keys[i].at, inOut);
    if (f >= keys[i - 1].at) { x = keys[i - 1].x + (keys[i].x - keys[i - 1].x) * t; y = keys[i - 1].y + (keys[i].y - keys[i - 1].y) * t; }
  }
  const press = clicks.reduce((m, c) => Math.max(m, 1 - Math.abs(f - c - 3) / 5), 0);
  const fadeIn = show ? ramp(f, show[0], show[0] + 10) : 1;
  return (
    <div style={{ position: "absolute", left: x, top: y, zIndex: 50, opacity: fadeIn }}>
      {clicks.map(c => <Ripple key={c} x={4} y={4} at={c + 2} size={70} />)}
      <svg width={36} height={36} viewBox="0 0 24 24" style={{ transform: `scale(${1 - Math.max(0, press) * 0.15})`, filter: "drop-shadow(0 4px 6px rgba(20,16,60,.35))" }}>
        <path d="M4 2.5 19 12l-6.6 1.6L9 20z" fill="#15132f" stroke="#fff" strokeWidth={1.6} strokeLinejoin="round" />
      </svg>
    </div>
  );
};

export const typed = (f: number, text: string, start: number, cps = 26) => {
  const n = Math.max(0, Math.floor((f - start) / 30 * cps));
  return Array.from(text).slice(0, n).join("");
};
export const Caret: React.FC<{ color?: string; h?: number }> = ({ color = C.violet, h = 30 }) => {
  const f = useCurrentFrame();
  return <span style={{ display: "inline-block", width: 3, height: h, marginLeft: 3, verticalAlign: "-4px", background: color, opacity: Math.floor(f / 15) % 2 ? 0.15 : 1 }} />;
};

export const Window: React.FC<{ x: number; y: number; w: number; h: number; start: number; title?: string; dark?: boolean; exit?: number; glow?: number; children?: React.ReactNode }> =
  ({ x, y, w, h, start, title, dark, exit, glow, children }) => (
    <Card x={x} y={y} w={w} h={h} start={start} exit={exit} tone={dark ? "dark" : "glass"} glow={glow} radius={22}>
      <div style={{ height: 52, display: "flex", alignItems: "center", gap: 10, padding: "0 20px", borderBottom: `1px solid ${dark ? "#ffffff14" : C.line}`, background: dark ? "#ffffff08" : "#fbfaffcc" }}>
        {["#ff5f57", "#febc2e", "#28c840"].map(c => <span key={c} style={{ width: 13, height: 13, borderRadius: 7, background: c }} />)}
        <span style={{ marginLeft: 14, fontFamily: TEXT_FONT, fontSize: 18, fontWeight: 500, color: dark ? "#b9b4e6" : C.sub }}>{title}</span>
      </div>
      <div style={{ position: "absolute", inset: "52px 0 0 0" }}>{children}</div>
    </Card>
  );

export const Logo: React.FC<{ name: string; size?: number; style?: React.CSSProperties }> = ({ name, size = 48, style }) =>
  <Img src={staticFile(`logos/${name}.svg`)} style={{ width: size, height: size, ...style }} />;

const icons: Record<string, React.ReactNode> = {
  browser: <><rect x="2.5" y="4" width="19" height="16" rx="3" /><path d="M2.5 8.5h19M6 6.3h.01M8.5 6.3h.01" /></>,
  gateway: <><rect x="3" y="4" width="18" height="5" rx="1.6" /><rect x="3" y="10" width="18" height="5" rx="1.6" /><path d="M7 6.5h.01M7 12.5h.01M12 15v4M8 19h8" /></>,
  cube: <><path d="M12 2.8 20.5 7.5v9L12 21.2 3.5 16.5v-9z" /><path d="M3.5 7.5 12 12.2l8.5-4.7M12 12.2v9" /></>,
  terminal: <><rect x="2.5" y="4" width="19" height="16" rx="3" /><path d="m7 10 3 2.5L7 15M12.5 15H17" /></>,
  key: <><circle cx="8" cy="12" r="4" /><path d="M12 12h9M18 12v3M15.5 12v2" /></>,
  lock: <><rect x="4.5" y="10.5" width="15" height="10" rx="2.5" /><path d="M8 10.5V7.8a4 4 0 0 1 8 0v2.7" /></>,
  check: <path d="m5 12.5 4.5 4.5L19 7.5" />,
  x: <path d="M6.5 6.5l11 11M17.5 6.5l-11 11" />,
  doc: <><path d="M6 2.8h8l4.5 4.5v13.9H6z" /><path d="M14 2.8v4.5h4.5M9 12h6M9 15.5h6" /></>,
  archive: <><rect x="3" y="4" width="18" height="5" rx="1.5" /><path d="M4.5 9v10.5h15V9M10 13h4" /></>,
  clock: <><circle cx="12" cy="12" r="9" /><path d="M12 7v5l3.5 2" /></>,
  shield: <><path d="M12 2.8 19.5 6v5.5c0 4.6-3.2 8.3-7.5 9.7-4.3-1.4-7.5-5.1-7.5-9.7V6z" /><path d="m8.7 12 2.3 2.3 4.4-4.6" /></>,
  code: <path d="m8.5 7-5 5 5 5M15.5 7l5 5-5 5M13.5 4.5l-3 15" />,
  chip: <><rect x="6" y="6" width="12" height="12" rx="2" /><path d="M9 2.5v3.5M15 2.5v3.5M9 18v3.5M15 18v3.5M2.5 9H6M2.5 15H6M18 9h3.5M18 15h3.5" /></>,
  pr: <><circle cx="6.5" cy="5.5" r="2.3" /><circle cx="6.5" cy="18.5" r="2.3" /><circle cx="17.5" cy="18.5" r="2.3" /><path d="M6.5 7.8v8.4M17.5 16.2V9.5a3 3 0 0 0-3-3H11M13 4l-2.3 2.5L13 9" /></>,
  user: <><circle cx="12" cy="8" r="4" /><path d="M4.5 20.5c1.2-4 4.2-6 7.5-6s6.3 2 7.5 6" /></>,
  spark: <path d="M12 3v4M12 17v4M3 12h4M17 12h4M6 6l2.5 2.5M15.5 15.5 18 18M18 6l-2.5 2.5M8.5 15.5 6 18" />,
};
export const Icon: React.FC<{ name: keyof typeof icons | string; size?: number; color?: string; stroke?: number }> = ({ name, size = 40, color = C.violet, stroke = 1.8 }) => (
  <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke={color} strokeWidth={stroke} strokeLinecap="round" strokeLinejoin="round">{icons[name]}</svg>
);

export const Badge: React.FC<{ children: React.ReactNode; color?: string; bg?: string; style?: React.CSSProperties }> = ({ children, color = C.violetDeep, bg = "#ede8ff", style }) => (
  <span style={{ display: "inline-flex", alignItems: "center", gap: 8, padding: "7px 16px", borderRadius: 999, background: bg, color, fontFamily: TEXT_FONT, fontSize: 19, fontWeight: 600, whiteSpace: "nowrap", ...style }}>{children}</span>
);

/** Icon tile plus title used for system nodes. */
export const Node: React.FC<{ x: number; y: number; w: number; h: number; start: number; icon?: string; logo?: string; title: string; sub?: string; tone?: "glass" | "violet" | "mint" | "amber" | "dark"; glow?: number; children?: React.ReactNode }> =
  ({ x, y, w, h, start, icon, logo, title, sub, tone = "glass", glow = 0, children }) => (
    <Card x={x} y={y} w={w} h={h} start={start} tone={tone} glow={glow}>
      <div style={{ display: "flex", alignItems: "center", gap: 20, padding: "26px 28px" }}>
        <div style={{ width: 68, height: 68, borderRadius: 20, display: "grid", placeItems: "center", background: "#ffffffcc", border: "1px solid #e6e1f8", boxShadow: "0 8px 18px -10px rgba(60,40,160,.35)", flex: "none" }}>
          {logo ? <Logo name={logo} size={46} /> : <Icon name={icon!} size={38} />}
        </div>
        <div style={{ minWidth: 0 }}>
          <div style={{ fontFamily: FONT, fontSize: 30, fontWeight: 600, color: C.ink, letterSpacing: "-0.01em", whiteSpace: "nowrap" }}>{title}</div>
          {sub && <div style={{ marginTop: 4, fontFamily: TEXT_FONT, fontSize: 19, color: C.sub, whiteSpace: "nowrap" }}>{sub}</div>}
        </div>
      </div>
      {children}
    </Card>
  );

/** How strongly a node is lit: rises at `on`, falls at `off`. */
export const lit = (f: number, on: number, off: number) => ramp(f, on, on + 12) * (1 - ramp(f, off, off + 14, inOut));

export type Step = { at: number; title: string; body: string; short: string };

/** Fixed overlay: chapter label, kinetic step title, and a chapter progress bar. */
export const Hud: React.FC<{ label: string; steps: Step[]; end: number }> = ({ label, steps, end }) => {
  const f = useCurrentFrame();
  const idx = Math.max(0, steps.findLastIndex(s => f >= s.at));
  return (
    <AbsoluteFill style={{ pointerEvents: "none" }}>
      <div style={{ position: "absolute", inset: "0 0 auto 0", height: 330, background: "linear-gradient(180deg, rgba(249,248,255,.97) 0%, rgba(249,248,255,.9) 62%, rgba(249,248,255,0) 100%)" }} />
      <div style={{ position: "absolute", inset: "auto 0 0 0", height: 170, background: "linear-gradient(0deg, rgba(246,246,253,.96) 0%, rgba(246,246,253,.8) 55%, rgba(246,246,253,0) 100%)" }} />
      <div style={{ position: "absolute", left: 96, top: 70, fontFamily: TEXT_FONT, fontSize: 20, fontWeight: 600, letterSpacing: "0.14em", textTransform: "uppercase", color: C.violet, opacity: ramp(f, 0, 16) }}>{label}</div>
      {steps.map((s, i) => {
        const next = steps[i + 1]?.at ?? end + 30;
        if (f < s.at - 2 || f > next + 2) return null;
        const inn = ramp(f, s.at, s.at + 22);
        const out = ramp(f, next - 12, next, inOut);
        const line = (txt: string, size: number, weight: number, color: string, delay: number, font = FONT) => {
          const t = ramp(f, s.at + delay, s.at + delay + 24);
          return (
            <div style={{ overflow: "hidden", paddingBottom: 6 }}>
              <div style={{ fontFamily: font, fontSize: size, fontWeight: weight, color, letterSpacing: size > 40 ? "-0.02em" : 0, transform: `translateY(${(1 - t) * 110 - out * 40}%)`, opacity: t * (1 - out), filter: `blur(${(1 - t) * 8 + out * 6}px)`, whiteSpace: "nowrap" }}>{txt}</div>
            </div>
          );
        };
        return (
          <div key={i} style={{ position: "absolute", left: 96, top: 112, display: "flex", gap: 28, alignItems: "flex-start" }}>
            <div style={{ fontFamily: MONO, fontSize: 64, fontWeight: 500, lineHeight: 1.05, background: "linear-gradient(135deg,#8b6cff,#4f8ff7)", WebkitBackgroundClip: "text", color: "transparent", opacity: inn * (1 - out), transform: `translateY(${(1 - inn) * 30}px)` }}>{String(i + 1).padStart(2, "0")}</div>
            <div>
              {line(s.title, 54, 600, C.ink, 2)}
              {line(s.body, 25, 400, C.sub, 8, TEXT_FONT)}
            </div>
          </div>
        );
      })}
      <div style={{ position: "absolute", left: 96, right: 96, bottom: 54, display: "flex", gap: 14, opacity: ramp(f, 4, 24) }}>
        {steps.map((s, i) => {
          const next = steps[i + 1]?.at ?? end;
          const p = i < idx ? 1 : i > idx ? 0 : ramp(f, s.at, next, (t: number) => t);
          return (
            <div key={i} style={{ flex: 1 }}>
              <div style={{ height: 6, borderRadius: 3, background: "#e4e0f4", overflow: "hidden" }}>
                <div style={{ width: `${p * 100}%`, height: "100%", borderRadius: 3, background: "linear-gradient(90deg,#8b6cff,#4f8ff7)" }} />
              </div>
              <div style={{ marginTop: 12, fontFamily: TEXT_FONT, fontSize: 19, fontWeight: i === idx ? 600 : 500, color: i === idx ? C.ink : C.faint, whiteSpace: "nowrap" }}>{s.short}</div>
            </div>
          );
        })}
      </div>
    </AbsoluteFill>
  );
};

/** Wraps a scene: backdrop, moving world and fixed HUD; fades at both ends so the loop is seamless. */
export const Scene: React.FC<{ hud: React.ReactNode; shots: Shot[]; children: React.ReactNode; tint?: string }> = ({ hud, shots, children, tint }) => {
  const f = useCurrentFrame();
  const { durationInFrames } = useVideoConfig();
  const fade = ramp(f, 0, 12) * (1 - ramp(f, durationInFrames - 16, durationInFrames - 1, inOut));
  return (
    <AbsoluteFill style={{ fontFamily: TEXT_FONT }}>
      <Backdrop tint={tint} />
      <AbsoluteFill style={{ opacity: fade }}>
        <Camera shots={shots}>{children}</Camera>
        {hud}
      </AbsoluteFill>
    </AbsoluteFill>
  );
};
