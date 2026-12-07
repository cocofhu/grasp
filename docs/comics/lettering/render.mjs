import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdir, mkdtemp, readFile, rename, rm, writeFile } from "node:fs/promises";
import { availableParallelism } from "node:os";
import path from "node:path";
import { chromium } from "playwright";
import sharp from "sharp";
import layout from "./layout.cjs";
import {
  comicEditionPlan, digest, docsDirectory, editionDirectory, editionName, pendingEditions, readEditionIndex,
} from "../../scripts/comic-editions.mjs";

async function rendererResources() {
  const vendor = new URL("./vendor/", import.meta.url);
  const [html, font, symbols, kimi, qwen] = await Promise.all([
    readFile(new URL("./page.html", import.meta.url), "utf8"),
    ...["grasp-comic-sans.woff2", "grasp-comic-symbols.woff2", "Kimi.webp", "Qwen.webp"]
      .map(file => readFile(new URL(file, vendor), "base64")),
  ]);
  return {
    template: html.replace("__FONT__", "data:font/woff2;base64," + font)
      .replace("__SYMBOLS__", "data:font/woff2;base64," + symbols),
    portraits: { "Kimi-chan": "data:image/webp;base64," + kimi, "Qwen-chan": "data:image/webp;base64," + qwen },
  };
}

async function renderEdition(page, task, art, template, staging) {
  await page.setContent(template, { waitUntil: "domcontentloaded" });
  await layout.compose(page, { task, ...art });
  const main = page.locator("main");
  const snapshot = await main.screenshot({ animations: "disabled" });
  const panels = await main.evaluate(sheet => {
    const origin = sheet.getBoundingClientRect();
    return Array.from(sheet.querySelectorAll(".panel"), panel => {
      const box = panel.getBoundingClientRect();
      return [box.left - origin.left, box.top - origin.top, box.width, box.height].map(Math.round);
    });
  });
  const bytes = await sharp(snapshot).webp({ quality: 89, effort: 4, smartSubsample: true }).toBuffer();
  const { width, height } = await sharp(bytes).metadata();
  assert(width === 1600 && height > 800 && panels.length === 4, "Unexpected edition geometry");
  await writeFile(path.join(staging, editionName(task)), bytes);
  return { input: task.input, width, height, panels, sha256: digest(bytes) };
}

async function renderEpisodes(queue, staging) {
  const resources = await rendererResources();
  const browser = await chromium.launch({
    args: ["--disable-dev-shm-usage"],
  });
  try {
    let next = 0;
    const jobs = Math.min(availableParallelism(), 4, queue.length);
    const workers = await Promise.allSettled(Array.from({ length: jobs }, async () => {
      const page = await browser.newPage({ viewport: { width: 1600, height: 1600 } });
      try {
        while (next < queue.length) {
          const [id, tasks] = queue[next++];
          const input = await readFile(path.join(staging, "art", id + ".png"));
          const raster = await sharp(input).resize({ width: 1536 }).flatten({ background: "#ffffff" })
            .toColourspace("srgb").raw().toBuffer({ resolveWithObject: true });
          const art = {
            uri: "data:image/png;base64," + input.toString("base64"),
            portraits: resources.portraits,
            raster,
            regions: layout.panelRegions(raster),
          };
          for (const task of tasks) {
            try {
              task.sheet = await renderEdition(page, task, art, resources.template, staging);
            } catch (error) {
              throw new Error(`Could not render ${editionName(task)}: ${error.message}`, { cause: error });
            }
          }
        }
      } finally {
        await page.close();
      }
    }));
    const error = workers.find(result => result.status === "rejected");
    if (error) throw error.reason;
  } finally {
    await browser.close();
  }
}

async function main() {
  const all = comicEditionPlan();
  const ids = process.argv.slice(2);
  for (const id of ids) {
    if (!all.some(task => task.id === id)) throw new Error(`Unknown comic ID: ${id}`);
  }
  const index = await readEditionIndex();
  const pending = await pendingEditions(ids.length ? all.filter(task => ids.includes(task.id)) : all, index);
  if (!pending.length) {
    console.log("All selected comic editions are current.");
    return;
  }

  const episodes = Map.groupBy(pending, task => task.id);
  console.log(`Rendering ${pending.length} comic editions across ${episodes.size} episodes.`);
  await mkdir(editionDirectory, { recursive: true });
  const staging = await mkdtemp(path.join(editionDirectory, ".render-"));
  try {
    execFileSync("python3", [path.join(docsDirectory, "scripts/comic-assets.py"), "extract-source",
      staging, ...episodes.keys()], { stdio: "inherit" });
    await Promise.all(["zh", "en"].flatMap(lang => [editionDirectory, staging]
      .map(directory => mkdir(path.join(directory, lang), { recursive: true }))));
    await renderEpisodes([...episodes], staging);
    for (const task of pending) {
      const name = editionName(task);
      await rename(path.join(staging, name), path.join(editionDirectory, name));
      index[task.language][task.id] = task.sheet;
    }
    await writeFile(path.join(staging, "editions.json"), JSON.stringify(index) + "\n");
    await rename(path.join(staging, "editions.json"), path.join(editionDirectory, "editions.json"));
    console.log(`Rendered ${pending.length} WebPs and their crop coordinates.`);
  } finally {
    await rm(staging, { recursive: true, force: true });
  }
}

await main();
