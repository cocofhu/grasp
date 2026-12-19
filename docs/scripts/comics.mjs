import { readdirSync, readFileSync } from "node:fs";
import { escape, layout, localized } from "./layout.mjs";
import { arrow } from "./home-graphics.mjs";

const source = new URL("../comics/chapters/", import.meta.url);
export const comicChapters = readdirSync(source).sort().map(file =>
  JSON.parse(readFileSync(new URL(file, source), "utf8")));
const { topics } = JSON.parse(readFileSync(new URL("../directory.json", source), "utf8"));
const chaptersByNumber = new Map(comicChapters.map(chapter => [chapter.number, chapter]));
export const episodes = comicChapters.flatMap(chapter => chapter.episodes);
const pageSize = 10;
// Episode IDs are permanent reader URLs. Retiring a chapter must leave the others intact.
if (!episodes.length || episodes.some(({ id }, i) => !/^[0-9]{3}$/.test(id) || (i > 0 && id <= episodes[i - 1].id))) {
  throw new Error("Comic IDs must be unique, ordered three-digit numbers.");
}
const listed = topics.flatMap(topic => topic.chapters);
if (new Set(listed).size !== comicChapters.length || listed.length !== comicChapters.length ||
    listed.some(number => !chaptersByNumber.has(number))) {
  throw new Error("Every comic chapter must appear in exactly one topic.");
}

const language = {
  "zh-CN": {
    name: "概念漫画", intro: "用四格漫画读懂 Grasp 的项目、沙箱和代码交付。",
    start: "开始阅读", browse: "按主题浏览",
    build: "使用独立的项目沙箱", buildScene: "开发者在沙箱中处理项目任务。",
    review: "在应用预览中验收", reviewScene: "开发者在浏览器中查看应用预览。",
    library: "漫画目录", topics: "漫画主题", feature: "本主题选读",
    search: "搜索漫画", results: "搜索结果", count: "找到 {count} 篇", empty: "换个标题或篇号试试。", reset: "清除搜索",
    page: "第 {page} / {total} 页", prevPage: "上一页", nextPage: "下一页", pages: "篇目翻页",
    episode: "第 {n} 话", previous: "上一篇", next: "下一篇", neighbors: "继续阅读", story: "四格漫画",
    original: "查看原图", download: "下载漫画",
    preview: "要在本地预览漫画原图，请在 docs 目录运行以下命令。",
  },
  en: {
    name: "Concept Comics", intro: "A four-panel guide to projects, sandboxes, and code delivery in Grasp.",
    start: "Start reading", browse: "Browse by topic",
    build: "Use a project sandbox", buildScene: "Developers work on a project in its sandbox.",
    review: "Review the live preview", reviewScene: "Developers inspect the app in a browser.",
    library: "Comic library", topics: "Comic topics", feature: "Featured comic",
    search: "Search comics", results: "Search results", count: "{count} results", empty: "Try another title or episode number.", reset: "Clear search",
    page: "Page {page} of {total}", prevPage: "Previous page", nextPage: "Next page", pages: "Comic list pages",
    episode: "Episode {n}", previous: "Previous comic", next: "Next comic", neighbors: "Continue reading", story: "Four-panel comic",
    original: "View original", download: "Download comic",
    preview: "To preview the comic artwork locally, run these commands in the docs directory.",
  },
};

export const comicRoute = (locale, id) => localized(locale, "/comics/" + id + "/");
const asset = (url, name) => url("/assets/comics/" + name + ".webp");
const topicId = topic => "comic-topic-" + topic.slug;

function chapterListing(chapter, locale, url) {
  const items = chapter.episodes.map(episode => {
    const keywords = new Set([episode.id]);
    for (const lang of ["zh-CN", "en"]) {
      keywords.add(episode[lang].title);
      for (const panel of episode[lang].dialogue) {
        for (const [speaker] of panel) keywords.add(speaker);
      }
    }
    return `<li data-comic-terms="${escape([...keywords].join(" "))}"><a href="${url(comicRoute(locale, episode.id))}"><span>${escape(episode[locale].title)}</span></a></li>`;
  }).join("");
  return `<details class="comic-chapter" data-chapter="${chapter.number}" data-season="${chapter.season}">
    <summary><span><strong>${escape(chapter.title[locale])}</strong><span>${escape(chapter.description[locale])}</span></span><span class="comic-disclosure" aria-hidden="true"></span></summary>
    <div class="comic-chapter-body" id="comic-chapter-${chapter.number}"><ul class="comic-entries">${items}</ul></div>
  </details>`;
}

function topicShelf(topic, locale, url, t) {
  const feature = episodes.find(episode => episode.id === topic.feature);
  if (!feature) throw new Error("Unknown featured comic " + topic.feature);
  return `<section class="comic-topic" id="${topicId(topic)}" aria-labelledby="${topicId(topic)}-title">
    <h4 id="${topicId(topic)}-title" class="comic-topic-name">${escape(topic.title[locale])}</h4>
    <div class="comic-shelf">
      <a class="comic-feature" href="${url(comicRoute(locale, feature.id))}">
        <div class="comic-feature-art"><img src="${asset(url, "feature-" + (topic.artwork ?? feature.id))}" width="720" height="360" alt="" loading="lazy" decoding="async"></div>
        <div class="comic-feature-caption"><span><small>${t.feature}</small><strong>${escape(feature[locale].title)}</strong></span><span class="comic-feature-arrow">${arrow("right")}</span></div>
      </a>
      <div class="comic-chapters">${topic.chapters.map(n => chapterListing(chaptersByNumber.get(n), locale, url)).join("")}</div>
    </div></section>`;
}

function library(locale, url, t) {
  return `<section id="comic-directory" class="comic-library" aria-labelledby="comic-library-title" data-comic-library data-page-size="${pageSize}">
    <div class="comic-library-head"><h3 id="comic-library-title">${t.library}</h3>
      <form role="search" aria-label="${t.search}" hidden><label class="comic-search"><span class="search-icon" aria-hidden="true"></span>
        <input type="search" name="q" aria-label="${t.search}" placeholder="${t.search}" autocomplete="off"></label></form>
    </div>
    <nav class="comic-topics" aria-label="${t.topics}">${topics.map(topic => {
      const title = topic.title[locale], short = topic.shortTitle[locale];
      return `<a href="#${topicId(topic)}" aria-label="${escape(title)}"><span>${escape(short)}<span class="comic-topic-qualifier">${escape(title.slice(short.length))}</span></span></a>`;
    }).join("")}</nav>
    ${topics.map(topic => topicShelf(topic, locale, url, t)).join("")}
    <section class="comic-results" aria-labelledby="comic-results-title" hidden>
      <div class="comic-results-head"><h4 id="comic-results-title">${t.results}</h4><span data-count="${t.count}" role="status"></span></div>
      <ul class="comic-entries"></ul><div data-empty hidden><p>${t.empty}</p><button type="button" class="comic-clear">${t.reset}</button></div>
    </section>
    <nav class="comic-pagination" aria-label="${t.pages}" hidden><button type="button" data-prev aria-label="${t.prevPage}">${arrow("right")}</button>
      <span data-page="${t.page}" aria-live="polite"></span><button type="button" data-next aria-label="${t.nextPage}">${arrow("right")}</button></nav>
  </section>`;
}

export function renderComicSection(locale, url) {
  const t = language[locale];
  return `<section id="comics" class="home-comics" aria-labelledby="comics-title"><div class="home-wrap">
    <header class="comic-cover">
      <div class="comic-intro"><h2 id="comics-title">${t.name}</h2><p class="comic-description">${escape(t.intro)}</p>
        <div class="comic-actions"><a class="button home-deploy" href="${url(comicRoute(locale, episodes[0].id))}">${t.start} ${arrow("right")}</a>
          <a class="text-link" href="#comic-directory">${t.browse} ${arrow("down")}</a></div>
      </div>
      <div class="comic-cover-strip">
        <figure><img src="${asset(url, "feature-085")}" width="720" height="360" alt="${escape(t.buildScene)}" loading="lazy" decoding="async"><figcaption>${t.build}</figcaption></figure>
        <figure><img src="${asset(url, "feature-161")}" width="720" height="360" alt="${escape(t.reviewScene)}" loading="lazy" decoding="async"><figcaption>${t.review}</figcaption></figure>
      </div>
    </header>
    ${library(locale, url, t)}
  </div></section>`;
}

export function renderComicReader(chapter, episode, locale, url, sheet) {
  const t = language[locale];
  const item = episode[locale];
  const image = asset(url, (locale === "en" ? "en/" : "zh/") + episode.id);
  const home = url(localized(locale, "/"));
  const chapterPage = Math.floor(chapter.episodes.indexOf(episode) / pageSize) + 1;
  const chapterHref = home + (chapterPage > 1 ? "?comicPage=" + chapterPage : "") + "#comic-chapter-" + chapter.number;
  const episodeNumber = Number(episode.id);
  const frames = sheet?.panels.map(([x, y, w, h], i) => {
    const { width, height } = sheet;
    const lines = item.dialogue[i].map(([speaker, line]) =>
      speaker + (locale === "en" ? ": " : "：") + line.replaceAll("\x60", "")).join(" ");
    return `<li style="aspect-ratio:${w}/${h}"><img src="${image}" width="${width}" height="${height}" alt="${escape(lines)}"
      style="width:${100 * width / w}%;left:${-100 * x / w}%;top:${-100 * y / h}%"></li>`;
  }).join("");
  const index = episodes.indexOf(episode);
  const neighbors = [[episodes[index - 1], "prev", t.previous], [episodes[index + 1], "next", t.next]]
    .filter(([other]) => other).map(([other, rel, label]) =>
      `<a rel="${rel}" href="${url(comicRoute(locale, other.id))}"><small>${label}</small><strong>${escape(other[locale].title)}</strong>${arrow("right")}</a>`).join("");
  const main = `<main class="comic-reader" id="main">
    <nav class="comic-crumb" aria-label="${t.name}"><a href="${home}#comics">${t.name}</a><span aria-hidden="true">/</span><a href="${chapterHref}">${escape(chapter.title[locale])}</a></nav>
    <header class="comic-reader-head"><div><p class="comic-issue">${t.episode.replace("{n}", episodeNumber)}</p><h1>${escape(item.title)}</h1></div>
      ${sheet ? `<div class="comic-reader-actions"><a href="${image}">${t.original} ${arrow("out")}</a><a href="${image}" download="${episode.id}.webp">${t.download} ${arrow("down")}</a></div>` : ""}
    </header>
    ${sheet ? `<ol class="comic-panels" aria-label="${t.story}">${frames}</ol>` :
      `<aside class="comic-local-preview"><p>${t.preview}</p><pre><code>npm run comics:fetch
npm run comics:fetch-source
npm ci --prefix comics/lettering
npm exec --prefix comics/lettering -- playwright install --only-shell chromium
npm run comics:render
npm run build -- --require-comics</code></pre></aside>`}
    <nav class="comic-neighbors" aria-label="${t.neighbors}">${neighbors}</nav>
  </main>`;
  return layout({ locale, route: comicRoute(locale, episode.id), kind: "comic", title: item.title, description: item.summary }, url, main);
}
