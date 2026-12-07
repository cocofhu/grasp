#!/usr/bin/env node
import fs from "node:fs/promises";
import { readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import zlib from "node:zlib";
import { decodeHTML, decodeHTMLAttribute } from "entities";
import yaml from "js-yaml";
import MarkdownIt from "markdown-it";
import { escape, localized, localizedPair, renderDocumentation, strings } from "./layout.mjs";
import { codingTools, renderHome } from "./home.mjs";
import { comicChapters, comicRoute, renderComicReader } from "./comics.mjs";
import { comicEditionPlan, editionName, readEdition, readEditionIndex } from "./comic-editions.mjs";
import { appendReference } from "./reference.mjs";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const out = path.join(root, "public");
const content = path.join(root, "content");
const requestedBase = process.env.BASE_PATH || "/";
const base = requestedBase === "/approving-pages" && process.env.FORCE_PROJECT_PAGES !== "1"
  ? ""
  : requestedBase.replace(/^\/?/, "/").replace(/\/+$/, "");
if (base && !/^\/[\w/-]+$/.test(base)) throw new Error("Invalid BASE_PATH");
const siteUrl = route => base + route;
const md = new MarkdownIt({ html: false, linkify: true, typographer: false });
const languages = ["zh-CN", "en"];
// A Markdown image whose source is an .mp4 is a looping motion figure with a WebP poster beside it.
const renderImage = md.renderer.rules.image;
md.renderer.rules.image = (tokens, i, options, env, renderer) => {
  const token = tokens[i];
  const src = token.attrGet("src");
  if (!src.endsWith(".mp4")) {
    // Local SVG figures carry their intrinsic size so the page does not jump when they load.
    if (src.startsWith(base + "/") && src.endsWith(".svg")) {
      const svg = readFileSync(path.join(root, "site", src.slice(base.length)), "utf8").slice(0, 600);
      const width = svg.match(/<svg[^>]*\bwidth="(\d+)"/)?.[1], height = svg.match(/<svg[^>]*\bheight="(\d+)"/)?.[1];
      if (width && height) { token.attrSet("width", width); token.attrSet("height", height); }
    }
    return renderImage(tokens, i, options, env, renderer);
  }
  const label = escape(renderer.renderInlineAsText(token.children, options, env));
  return `<video class="doc-motion" src="${escape(src)}" poster="${escape(src.replace(/\.mp4$/, ".webp"))}" width="1920" height="1080" muted loop playsinline controls preload="none" aria-label="${label}" title="${label}"></video>`;
};
md.renderer.rules.table_open = (tokens, i, options, env, renderer) =>
  '<div class="table-scroll" tabindex="0">' + renderer.renderToken(tokens, i, options);
md.renderer.rules.table_close = () => "</table></div>\n";
md.renderer.rules.td_open = (tokens, i, options, env, renderer) => {
  const cell = renderer.renderToken(tokens, i, options);
  return env.reference ? cell + `<span class="reference-label" aria-hidden="true">${escape(tokens[i].meta.columnLabel)}</span><span>` : cell;
};
md.renderer.rules.td_close = (tokens, i, options, env, renderer) =>
  (env.reference ? "</span>" : "") + renderer.renderToken(tokens, i, options);

async function walk(dir) {
  const entries = await fs.readdir(dir, { withFileTypes: true });
  const groups = await Promise.all(entries.map(entry => {
    const full = path.join(dir, entry.name);
    return entry.isDirectory() ? walk(full) : [full];
  }));
  return groups.flat().sort();
}

async function loadPages() {
  const files = (await walk(content)).filter(file => file.endsWith(".md"));
  return Promise.all(files.map(async file => {
    const text = (await fs.readFile(file, "utf8")).replace(/^\uFEFF/, "");
    const match = text.match(/^---\r?\n([\s\S]*?)\r?\n---(?:\r?\n|$)/);
    if (!match) throw new Error(`Missing front matter in ${file}`);
    const meta = yaml.load(match[1]);
    const slug = path.relative(content, file).split(path.sep).join("/").replace(/\.md$/, "");
    const route = `/${slug}/`;
    const locale = slug.startsWith("en/") ? "en" : "zh-CN";
    if (!meta?.title || !meta.description || (meta.kind !== "hub" && !Object.hasOwn(strings[locale].docsNav, meta.section))) {
      throw new Error(`Set title, description and a valid section in ${file}`);
    }
    return {
      ...meta, file, route, locale, navTitle: meta.navTitle || meta.title,
      order: meta.order ?? 0,
      source: `docs/content/${slug}.md`,
      body: text.slice(match[0].length),
    };
  }));
}

function textOf(token) {
  return token.children?.map(child => {
    if (child.type === "text" || child.type === "code_inline") return child.content;
    if (child.type === "softbreak" || child.type === "hardbreak") return " ";
    return "";
  }).join("").trim() || "";
}

function anchorFor(title) {
  return title.normalize("NFKC").toLowerCase().replace(/[^\p{L}\p{N}\p{M}\s-]/gu, "")
    .trim().replace(/\s+/g, "-") || "section";
}

function rewriteLink(href, page, pagesByFile) {
  if (!href || href.startsWith("//") || /^[a-z][a-z\d+.-]*:/i.test(href)) return href;
  const [filename, fragment] = href.split("#", 2);
  if (filename.endsWith(".md") && !filename.startsWith("/")) {
    const other = pagesByFile.get(path.resolve(path.dirname(page.file), decodeURIComponent(filename)));
    if (!other) throw new Error(`Unknown Markdown link ${href} in ${page.source}`);
    return `${siteUrl(other.route)}${fragment ? "#" + fragment : ""}`;
  }
  return href.startsWith("/") ? siteUrl(href) : href;
}

async function renderMarkdown(page, pagesByFile) {
  const body = page.body + "\n\n" + await appendReference(root, page);
  const env = { reference: page.reference };
  const tokens = md.parse(body, env);
  const seen = new Set();
  const toc = [];
  let columns = [];
  let columnIndex = 0;
  let group = "";
  const search = [{ title: page.title, id: "", text: page.description }];
  for (let i = 0; i < tokens.length; i++) {
    const token = tokens[i];
    const inline = tokens[i + 1];
    if (token.type === "heading_open" && inline?.type === "inline") {
      const last = inline.children?.at(-1);
      const marker = last?.type === "text" && last.content.match(/\s+\{#([a-z][\w-]*)\}$/);
      if (marker) last.content = last.content.slice(0, marker.index);
      const level = Number(token.tag.slice(1));
      const title = textOf(inline);
      const candidate = marker ? marker[1] : anchorFor(title);
      let id = candidate;
      for (let n = 2; seen.has(id); n++) {
        if (marker) throw new Error(`Duplicate anchor #${id} in ${page.source}`);
        id = `${candidate}-${n}`;
      }
      seen.add(id);
      group = id;
      token.attrSet("id", id);
      if (level === 2 || level === 3) toc.push({ level, title, id });
      search.push({ title, id, text: "" });
      continue;
    }
    if (page.reference && token.type === "table_open") {
      token.attrSet("class", "reference-table");
      token.attrSet("role", "table");
      columns = [];
    }
    if (page.reference && token.type === "th_open") {
      token.attrSet("scope", "col");
      columns.push(textOf(inline));
    }
    if (page.reference && token.type === "tr_open" && inline?.type === "td_open") {
      columnIndex = 0;
      const first = textOf(tokens[i + 2]);
      const field = first === "—" ? textOf(tokens[i + 5]) : first;
      const backend = ["docker", "kubernetes", "e2b"].includes(group) ? group + "." : "";
      const title = field.split(" / ").map(key => backend + key).join(" / ");
      const slug = field.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");
      const id = "option-" + (group ? group + "-" : "") + slug;
      if (title && !seen.has(id)) {
        token.attrSet("id", id);
        seen.add(id);
        search.push({ title, id, text: "" });
      }
    }
    if (page.reference && token.type === "td_open") token.meta = { columnLabel: columns[columnIndex++] };
    if (token.type !== "inline") continue;
    for (const child of token.children || []) {
      if (child.type === "link_open") child.attrSet("href", rewriteLink(child.attrGet("href"), page, pagesByFile));
      if (child.type === "image") child.attrSet("src", rewriteLink(child.attrGet("src"), page, pagesByFile));
    }
    search.at(-1).text += " " + textOf(token);
  }

  return {
    toc,
    search,
    html: md.renderer.render(tokens, md.options, env),
  };
}

async function write(route, body) {
  const filename = path.join(out, route.endsWith("/") ? route + "index.html" : route);
  await fs.mkdir(path.dirname(filename), { recursive: true });
  await fs.writeFile(filename, body);
}

function indexEntries(pages, locale) {
  return pages.filter(page => page.locale === locale).flatMap(page => page.search.map(section => ({
    title: section.title,
    page: page.title,
    url: siteUrl(page.route) + (section.id ? "#" + encodeURIComponent(section.id) : ""),
    text: section.text.trim(),
    keywords: page.keywords?.join(" ") ?? "",
  })));
}

function readBase128(bytes, at) {
  let value = 0;
  for (let i = 0; i < 5; i++) {
    const byte = bytes[at.offset++];
    value = value * 128 + (byte & 0x7f);
    if (!(byte & 0x80)) return value;
  }
  throw new Error("Bad UIntBase128 in WOFF2 table directory");
}

// Returns the code points mapped by the cmap table of a WOFF2 font.
async function fontCharacters(file) {
  const bytes = await fs.readFile(file);
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const at = { offset: 48 };
  let cmapStart = -1, cmapLength = 0, position = 0;
  for (let i = view.getUint16(12); i > 0; i--) {
    const flags = bytes[at.offset++];
    const known = flags & 0x3f;
    if (known === 0x3f) at.offset += 4;
    const length = readBase128(bytes, at);
    const transform = flags >> 6;
    const transformed = known === 10 || known === 11 ? transform === 0 : transform !== 0;
    const stored = transformed ? readBase128(bytes, at) : length;
    if (known === 0) [cmapStart, cmapLength] = [position, stored];
    position += stored;
  }
  const data = zlib.brotliDecompressSync(bytes.subarray(at.offset, at.offset + view.getUint32(20)));
  const cmap = new DataView(data.buffer, data.byteOffset + cmapStart, cmapLength);
  const chars = new Set();
  for (let i = 0; i < cmap.getUint16(2); i++) {
    const sub = cmap.getUint32(4 + i * 8 + 4);
    const format = cmap.getUint16(sub);
    if (format === 12) {
      for (let g = 0, groups = cmap.getUint32(sub + 12); g < groups; g++) {
        const group = sub + 16 + g * 12;
        for (let c = cmap.getUint32(group); c <= cmap.getUint32(group + 4); c++) chars.add(c);
      }
      continue;
    }
    if (format !== 4) continue;
    const segments = cmap.getUint16(sub + 6) / 2;
    const ends = sub + 14, starts = ends + segments * 2 + 2, deltas = starts + segments * 2, ranges = deltas + segments * 2;
    for (let s = 0; s < segments; s++) {
      const start = cmap.getUint16(starts + s * 2), end = cmap.getUint16(ends + s * 2);
      const delta = cmap.getUint16(deltas + s * 2), range = cmap.getUint16(ranges + s * 2);
      for (let c = start; c <= end && c !== 0xffff; c++) {
        // With a range offset, a non-zero glyphIdArray entry still gets idDelta (OpenType cmap format 4).
        const listed = range ? cmap.getUint16(ranges + s * 2 + range + (c - start) * 2) : 0;
        const glyph = range ? (listed && (listed + delta) & 0xffff) : (c + delta) & 0xffff;
        if (glyph) chars.add(c);
      }
    }
  }
  return chars;
}

const chineseCharacters = /[\u3000-\u303f\u3400-\u9fff\uff00-\uffef]/g;
const headingElements = /<h[1-3]\b[^>]*>([\s\S]*?)<\/h[1-3]>/gi;

function extractTextOutsideTags(markup) {
  let plain = "";
  let inTag = false;
  for (let i = 0; i < markup.length; i++) {
    const ch = markup[i];
    if (ch === "<") { inTag = true; continue; }
    if (ch === ">") { inTag = false; continue; }
    if (!inTag) plain += ch;
  }
  return plain;
}

// Characters outside the subsets fall back to a system font with a different shape and weight.
async function validateChineseFonts(files) {
  const fonts = path.join(out, "assets", "fonts");
  const text = await fontCharacters(path.join(fonts, "grasp-hans-text.woff2"));
  const docs = await fontCharacters(path.join(fonts, "grasp-hans-docs.woff2"));
  const display = await fontCharacters(path.join(fonts, "grasp-hans-display.woff2"));
  const missing = { text: new Set(), docs: new Set(), display: new Set() };
  for (const file of files.filter(file => /\.(html|js|json)$/.test(file))) {
    // Shared scripts can render on the homepage, so their strings count as homepage text (as in subset-chinese-fonts.py).
    const home = file === "/index.html" || file === "/en/index.html" || file.endsWith(".js");
    const raw = await fs.readFile(path.join(out, file), "utf8");
    for (const [char] of raw.matchAll(chineseCharacters)) {
      const code = char.codePointAt(0);
      if (home && !display.has(code)) missing.display.add(char);
      if (home && !text.has(code)) missing.text.add(char);
      else if (!text.has(code) && !docs.has(code)) missing.docs.add(char);
    }
    if (!home && file.endsWith(".html")) {
      for (const match of raw.matchAll(headingElements)) {
        const plain = decodeHTML(extractTextOutsideTags(match[1]));
        for (const [char] of plain.matchAll(chineseCharacters)) {
          if (!display.has(char.codePointAt(0))) missing.display.add(char);
        }
      }
    }
  }
  const report = Object.entries(missing).filter(([, chars]) => chars.size)
    .map(([face, chars]) => `grasp-hans-${face}.woff2 lacks ${[...chars].sort().join("")}`);
  if (report.length) {
    throw new Error(`Chinese font subsets are out of date:\n${report.join("\n")}\nRun scripts/subset-chinese-fonts.py (see docs/README.md) and rebuild.`);
  }
}

async function validateOutput() {
  const files = (await walk(out)).map(file => "/" + path.relative(out, file).split(path.sep).join("/"));
  const outputFiles = new Set(files);
  const pages = new Map();
  for (const file of files.filter(file => file.endsWith(".html"))) {
    const html = await fs.readFile(path.join(out, file), "utf8");
    const ids = new Set([...html.matchAll(/\bid="([^"]+)"/g)].map(match => decodeHTMLAttribute(match[1])));
    pages.set(file, { html, ids });
  }

  const errors = [];
  for (const [file, page] of pages) {
    for (const match of page.html.matchAll(/\b(?:href|src|poster)="([^"]+)"/g)) {
      const href = decodeHTMLAttribute(match[1]);
      if (href.startsWith("//") || /^[a-z][a-z\d+.-]*:/i.test(href)) continue;
      const url = new URL(href, "https://grasp.invalid" + siteUrl(file));
      const local = decodeURIComponent(url.pathname);
      let target = local.slice(base.length);
      if (target.endsWith("/")) target += "index.html";
      else if (!outputFiles.has(target) && outputFiles.has(target + "/index.html")) target += "/index.html";
      if ((base && !local.startsWith(base + "/")) || !outputFiles.has(target)) {
        errors.push(`${file} → ${href} (missing file)`);
      } else if (url.hash && pages.has(target) && !pages.get(target).ids.has(decodeURIComponent(url.hash.slice(1)))) {
        errors.push(`${file} → ${href} (missing anchor)`);
      }
    }
  }
  if (errors.length) throw new Error("Broken site links:\n" + errors.join("\n"));
  await validateChineseFonts(files);
  return pages.size;
}

async function restoreComicEditions() {
  const plan = comicEditionPlan();
  const index = await readEditionIndex();
  const sheets = new Map();
  const assets = path.join(out, "assets/comics");
  await Promise.all(["zh", "en"].map(language => fs.mkdir(path.join(assets, language), { recursive: true })));
  for (const task of plan) {
    const edition = await readEdition(task, index);
    if (!edition) continue;
    const name = editionName(task);
    await fs.writeFile(path.join(assets, name), edition.bytes);
    sheets.set(name, edition.sheet);
  }
  const complete = sheets.size === plan.length;
  if (!complete && process.argv.includes("--require-comics")) {
    throw new Error(`Missing or outdated comic editions (${sheets.size}/${plan.length}). Run npm run comics:fetch or comics:render as needed.`);
  }
  return { sheets, complete };
}

async function main() {
  const pages = await loadPages();
  const byRoute = new Map(pages.map(page => [page.route, page]));
  const byFile = new Map(pages.map(page => [page.file, page]));
  for (const page of pages) {
    for (const route of Object.values(localizedPair(page.route, page.locale))) {
      if (!byRoute.has(route)) throw new Error(`Missing translation for ${page.route}: ${route}`);
    }
    Object.assign(page, await renderMarkdown(page, byFile));
  }
  await fs.rm(out, { recursive: true, force: true });
  await fs.mkdir(out, { recursive: true });
  const previewMarker = path.join(out, ".comics-preview-only");
  await fs.writeFile(previewMarker, "Publish only after a successful build with current comic editions.\n");
  const originalDirs = ["zh", "en"].map(lang => path.join(root, "site", "assets", "comics", lang));
  await fs.cp(path.join(root, "site"), out, { recursive: true, filter: file => !originalDirs.includes(file) });
  const { sheets, complete } = await restoreComicEditions();
  const captures = [["board", "home-board"], ["board-zh", "home-board-zh"], ["solo", "home-solo"], ["visual-clarify", "home-preview"]];
  await Promise.all(captures.map(([source, target]) => fs.copyFile(
    path.join(root, "..", "media", "screenshots", source + ".webp"), path.join(out, "assets", target + ".webp"),
  )));
  const toolIcons = path.join(out, "assets", "coding-tools");
  await fs.mkdir(toolIcons, { recursive: true });
  await Promise.all(codingTools.map(([id]) => fs.copyFile(
    path.join(root, "..", "web", "src", "assets", "provider-logos", id + ".svg"), path.join(toolIcons, id + ".svg"),
  )));
  const fonts = [
    "inter-latin-400-normal.woff2", "inter-latin-500-normal.woff2", "inter-latin-600-normal.woff2",
    "jetbrains-mono-latin-400-normal.woff2", "fredoka-latin-600-normal.woff2", "OFL.txt", "NOTICE.md",
  ];
  await Promise.all(fonts.map(name => fs.copyFile(
    path.join(root, "..", "web", "public", "fonts", name), path.join(out, "assets", "fonts", name),
  )));
  await Promise.all([
    ...pages.map(page => write(page.route, renderDocumentation(page, pages, siteUrl))),
    ...languages.flatMap(locale => [
      write(localized(locale, "/"), renderHome(locale, siteUrl)),
      write(localized(locale, "/help/search-index.json"), JSON.stringify(indexEntries(pages, locale))),
    ]),
  ]);
  for (const chapter of comicChapters) {
    await Promise.all(chapter.episodes.flatMap(episode => languages.map(locale =>
      write(comicRoute(locale, episode.id), renderComicReader(chapter, episode, locale, siteUrl,
        sheets.get(`${locale === "en" ? "en" : "zh"}/${episode.id}.webp`))))));
  }
  const count = await validateOutput();
  if (complete) await fs.unlink(previewMarker);
  else console.log("Lightweight preview. Install or render the comic editions and rebuild for full artwork.");
  console.log(`Built and checked ${count} pages in public/ (BASE_PATH=${base || "/"})`);
}

main().catch(error => {
  console.error(error.message);
  process.exitCode = 1;
});
