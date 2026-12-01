// Renders every composition to MP4 plus a WebP poster for the help center.
// Usage: node render.mjs [id-prefix]
import { bundle } from "@remotion/bundler";
import { renderMedia, renderStill, selectComposition } from "@remotion/renderer";
import { execFileSync } from "node:child_process";
import { mkdirSync, rmSync } from "node:fs";
import path from "node:path";

const OUT = path.resolve("../site/assets/help/video");
// Scenes are timed at 30 fps; the final encode plays them at 40 fps, a 4/3 speed-up with every frame kept.
const PLAYBACK_FPS = 40;
const POSTER = { quickstart: 300, workflow: 520, solo: 470, turn: 520, transport: 420, lifecycle: 400, ssh: 430, references: 300, changes: 230, s3backup: 250, api: 340, preview: 300, gitauth: 300, modelchain: 330, firstrun: 350, "deploy-docker": 370, "deploy-k8s": 370, "deploy-e2b": 370, "deploy-ags": 370, "deploy-cloud": 370 };
const only = process.argv[2] ?? "";
mkdirSync(OUT, { recursive: true });
const serveUrl = await bundle({ entryPoint: path.resolve("src/index.ts"), publicDir: path.resolve("public") });
for (const [scene, posterFrame] of Object.entries(POSTER)) {
  for (const lang of ["zh", "en"]) {
    const id = `${scene}-${lang}`;
    if (!id.startsWith(only)) continue;
    const composition = await selectComposition({ serveUrl, id });
    const started = Date.now();
    const master = `/tmp/${id}-master.mp4`;
    await renderMedia({
      serveUrl, composition, codec: "h264", crf: 14, pixelFormat: "yuv420p", imageFormat: "jpeg", jpegQuality: 95,
      outputLocation: master, concurrency: 8, x264Preset: "fast",
    });
    execFileSync("ffmpeg", ["-y", "-loglevel", "error", "-i", master, "-filter:v", `setpts=PTS*${composition.fps}/${PLAYBACK_FPS}`, "-r", String(PLAYBACK_FPS),
      "-c:v", "libx264", "-preset", "slow", "-crf", "22", "-pix_fmt", "yuv420p", "-movflags", "+faststart", "-an", `${OUT}/${id}.mp4`]);
    rmSync(master);
    const png = `/tmp/${id}-poster.png`;
    await renderStill({ serveUrl, composition, frame: posterFrame, output: png });
    execFileSync("ffmpeg", ["-y", "-loglevel", "error", "-i", png, "-vf", "scale=1600:-1", "-c:v", "libwebp", "-quality", "82", `${OUT}/${id}.webp`]);
    rmSync(png);
    console.log(`${id} ${((Date.now() - started) / 1000).toFixed(0)}s`);
  }
}
