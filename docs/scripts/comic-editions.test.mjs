import assert from "node:assert/strict";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { comicChapters, comicRoute, episodes, renderComicReader } from "./comics.mjs";
import { test } from "node:test";
import { comicEditionPlan, digest, pendingEditions, planEditions, readEdition } from "./comic-editions.mjs";

function editionFixture() {
  const text = { title: "Title", summary: "Summary", dialogue: [[["Speaker", "Hello"]], [], [], []] };
  const ids = ["001", "002"];
  return {
    episodes: ids.map(id => ({ id, "zh-CN": structuredClone(text), en: structuredClone(text) })),
    images: Object.fromEntries(ids.map(id => [id, digest(id)])),
    anchors: Object.fromEntries(ids.map(id => [id, [[[400, 350]], [], [], []]])),
  };
}

test("only the edited language is redrawn for dialogue changes", () => {
  const { episodes, images, anchors } = editionFixture();
  const before = planEditions(episodes, images, anchors, "renderer");
  episodes[0]["zh-CN"].dialogue[0][0][1] = "你好";
  const after = planEditions(episodes, images, anchors, "renderer");
  assert.deepEqual(after.filter((task, i) => task.input !== before[i].input)
    .map(task => [task.id, task.language]), [["001", "zh"]]);

  images["002"] = digest("new master");
  const changedImage = planEditions(episodes, images, anchors, "renderer");
  assert.deepEqual(changedImage.filter((task, i) => task.input !== after[i].input)
    .map(task => [task.id, task.language]), [["002", "zh"], ["002", "en"]]);
});

test("a reusable edition requires its current key, valid geometry and unmodified image", async t => {
  const dir = await mkdtemp(path.join(tmpdir(), "grasp-editions-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const task = { id: "001", language: "zh", input: digest("inputs") };
  const file = path.join(dir, "zh", "001.webp");
  const bytes = await readFile(new URL("../site/assets/comics/feature-085.webp", import.meta.url));
  const sheet = { input: task.input, sha256: digest(bytes), width: 720, height: 360,
    panels: [[0, 0, 360, 180], [360, 0, 360, 180], [0, 180, 360, 180], [360, 180, 360, 180]] };
  const index = { zh: { "001": sheet }, en: {} };
  await mkdir(path.dirname(file), { recursive: true });
  await writeFile(file, bytes);
  assert.deepEqual(await readEdition(task, index, dir), { bytes, sheet });
  assert.deepEqual(await pendingEditions([task], index, dir), []);
  assert.equal(await readEdition({ ...task, input: digest("other inputs") }, index, dir), null);

  sheet.panels[0][2] = sheet.width + 1;
  assert.equal(await readEdition(task, index, dir), null);
  sheet.panels[0][2] = 360;
  await writeFile(file, Buffer.concat([bytes, Buffer.from("corrupt")]));
  assert.deepEqual(await pendingEditions([task], index, dir), [task]);
});

test("all catalogued episodes have both editions and speaker anchors", () => {
  const plan = comicEditionPlan();
  assert.equal(new Set(plan.map(task => `${task.language}/${task.id}`)).size, episodes.length * 2);
});

test("reader navigation follows the published order across missing episode numbers", () => {
  const index = episodes.findIndex((episode, i) => i > 0 && Number(episode.id) > Number(episodes[i - 1].id) + 1);
  assert.ok(index > 0);
  for (const [current, neighbor, rel] of [[index - 1, index, "next"], [index, index - 1, "prev"]]) {
    const episode = episodes[current];
    const chapter = comicChapters.find(item => item.episodes.includes(episode));
    const html = renderComicReader(chapter, episode, "en", url => url);
    assert.ok(html.includes('rel="' + rel + '" href="' + comicRoute("en", episodes[neighbor].id) + '"'));
  }
});
