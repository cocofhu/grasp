import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { readFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { episodes } from "./comics.mjs";

export const docsDirectory = fileURLToPath(new URL("../", import.meta.url));
export const editionDirectory = path.join(docsDirectory, ".comic-assets", "editions");
const lettering = new URL("../comics/lettering/", import.meta.url);
const formats = [["zh", "zh-CN"], ["en", "en"]];
const shaPattern = /^[a-f0-9]{64}$/;
const rendererFiles = [
  "layout.cjs", "render.mjs", "page.html", "package-lock.json",
  "vendor/grasp-comic-sans.woff2", "vendor/grasp-comic-symbols.woff2",
  "vendor/Kimi.webp", "vendor/Qwen.webp",
];

export const digest = bytes => createHash("sha256").update(bytes).digest("hex");
const stableDigest = value => digest(JSON.stringify(value));

export function planEditions(episodes, images, speakers, renderer) {
  return episodes.flatMap(episode => {
    const { id } = episode;
    if (!shaPattern.test(images[id]) || speakers[id]?.length !== 4) {
      throw new Error(`Missing source checksum or four speaker maps for comic ${id}`);
    }
    return formats.map(([language, locale]) => {
      const { title, summary, dialogue } = episode[locale];
      if (!title || !summary || dialogue?.length !== 4) {
        throw new Error(`Missing ${language} title, summary or dialogue for comic ${id}`);
      }
      const panels = dialogue.map((lines, i) => {
        if (!Array.isArray(lines) || lines.length !== speakers[id][i]?.length) {
          throw new Error(`${id}/${language} panel ${i + 1} needs one anchor per line`);
        }
        return lines.map(([, text], j) => {
          if (typeof text !== "string" || !text.trim()) throw new Error(`Empty line for ${id}/${language} panel ${i + 1}`);
          const anchor = speakers[id][i][j];
          if (anchor === null) {
            const portrait = episode.en.dialogue[i][j]?.[0];
            if (portrait !== "Kimi-chan" && portrait !== "Qwen-chan") {
              throw new Error(`Missing portrait for off-panel speaker in ${id} panel ${i + 1}`);
            }
            return { anchor, text, portrait };
          }
          if (!Array.isArray(anchor) || anchor.length !== 2 ||
              !anchor.every(n => Number.isFinite(n) && n >= 0 && n <= 1000)) {
            throw new Error(`Invalid anchor for ${id} panel ${i + 1}`);
          }
          return { anchor, text };
        });
      });
      const spec = { id, language, title, summary, panels };
      return { ...spec, input: stableDigest([renderer, images[id], spec]) };
    });
  });
}

export function comicEditionPlan() {
  const speakers = JSON.parse(readFileSync(new URL("speakers.json", lettering), "utf8"));
  const { images } = JSON.parse(readFileSync(new URL("../comics/source.json", import.meta.url), "utf8"));
  const renderer = stableDigest(rendererFiles.map(file => digest(readFileSync(new URL(file, lettering)))));
  return planEditions(episodes, images, speakers, renderer);
}

export const editionName = task => `${task.language}/${task.id}.webp`;

export async function readEditionIndex(directory = editionDirectory) {
  try {
    const index = JSON.parse(await readFile(path.join(directory, "editions.json"), "utf8"));
    if (!index || !index.zh || !index.en) throw new Error("Missing edition indices");
    return index;
  } catch (error) {
    if (error.code === "ENOENT") return { zh: {}, en: {} };
    throw error;
  }
}

function validSheet(sheet) {
  const { width, height, panels } = sheet;
  return [width, height].every(n => Number.isSafeInteger(n) && n > 0) &&
    Array.isArray(panels) && panels.length === 4 && panels.every(rect => {
      if (!Array.isArray(rect) || rect.length !== 4 || !rect.every(Number.isSafeInteger)) return false;
      const [x, y, w, h] = rect;
      return x >= 0 && y >= 0 && w > 0 && h > 0 && x + w <= width && y + h <= height;
    });
}

export async function readEdition(task, index, directory = editionDirectory) {
  const sheet = index[task.language][task.id];
  if (sheet?.input !== task.input || !shaPattern.test(sheet.sha256) || !validSheet(sheet)) return null;
  const bytes = await readFile(path.join(directory, editionName(task))).catch(error => {
    if (error.code === "ENOENT") return null;
    throw error;
  });
  if (!bytes || bytes.toString("ascii", 0, 4) !== "RIFF" ||
      bytes.toString("ascii", 8, 12) !== "WEBP" || digest(bytes) !== sheet.sha256) return null;
  return { bytes, sheet };
}

export async function pendingEditions(plan, index, directory = editionDirectory) {
  const pending = [];
  for (const task of plan) {
    if (!await readEdition(task, index, directory)) pending.push(task);
  }
  return pending;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const plan = comicEditionPlan();
  switch (process.argv[2]) {
    case "key":
      console.log(stableDigest(plan.map(task => task.input)));
      break;
    case "pending":
      console.log((await pendingEditions(plan, await readEditionIndex())).length);
      break;
    default:
      throw new Error("Choose key or pending.");
  }
}
