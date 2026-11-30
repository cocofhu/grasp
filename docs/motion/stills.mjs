// Renders a few frames of one composition into a contact sheet for review.
// Usage: node stills.mjs <composition-id> <frame,frame,...> [out.png]
import { bundle } from "@remotion/bundler";
import { renderStill, selectComposition } from "@remotion/renderer";
import { execFileSync } from "node:child_process";
import path from "node:path";

const [id, list, out = `/tmp/${id}-sheet.png`] = process.argv.slice(2);
const frames = list.split(",").map(Number);
const serveUrl = await bundle({ entryPoint: path.resolve("src/index.ts"), publicDir: path.resolve("public") });
const composition = await selectComposition({ serveUrl, id });
const files = [];
for (const frame of frames) {
  const output = `/tmp/${id}-${frame}.png`;
  await renderStill({ serveUrl, composition, frame, output, scale: 0.5 });
  files.push(output);
}
if (files.length === 1) { execFileSync("cp", [files[0], out]); console.log(out); process.exit(0); }
const cols = Math.min(2, files.length);
execFileSync("ffmpeg", ["-y", "-loglevel", "error", ...files.flatMap(f => ["-i", f]), "-filter_complex",
  `xstack=inputs=${files.length}:layout=${files.map((_, i) => `${(i % cols) ? "w0" : "0"}_${Math.floor(i / cols) ? Array(Math.floor(i / cols)).fill("h0").join("+") : "0"}`).join("|")}:fill=white`, out]);
console.log(out);
