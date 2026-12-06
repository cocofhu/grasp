const normalize = value => value.normalize("NFKC").trim().toLowerCase();

export function mountComicLibrary(library) {
  const form = library.querySelector("form");
  const pageSize = Number(library.dataset.pageSize);
  const search = form.elements.q;
  const tabs = [...library.querySelectorAll(".comic-topics a")];
  const topics = [...library.querySelectorAll(".comic-topic")];
  const chapters = [...library.querySelectorAll(".comic-chapter")].map(element => ({
    element,
    topic: element.closest(".comic-topic"),
    title: element.querySelector("summary strong").textContent,
    items: [...element.querySelectorAll("li")].map(row => ({ row, terms: normalize(row.dataset.comicTerms) })),
  }));
  const results = library.querySelector(".comic-results");
  const resultList = results.querySelector("ul");
  const count = results.querySelector("[data-count]");
  const empty = results.querySelector("[data-empty]");
  const pagination = library.querySelector(".comic-pagination");
  const pageLabel = pagination.querySelector("[data-page]");
  const prev = pagination.querySelector("[data-prev]");
  const next = pagination.querySelector("[data-next]");
  let page = 1;

  function render() {
    const params = new URLSearchParams(location.search);
    const anchor = location.hash.slice(1);
    const chapterNumber = anchor.match(/^comic-chapter-(\d+)$/)?.[1] || params.get("comicChapter");
    const chapter = chapters.find(group => group.element.dataset.chapter === chapterNumber);
    const topic = chapter?.topic || topics.find(section => section.id === anchor) || topics[0];
    const query = params.get("comicQ") || "";
    if (search.value !== query) search.value = query;
    const words = normalize(search.value).split(/\s+/).filter(Boolean);
    const season = params.get("comicSeason");
    const searching = Boolean(words.length || season);
    const requestedPage = Number.parseInt(params.get("comicPage"), 10) || 1;

    for (const section of topics) section.hidden = searching || section !== topic;
    for (const tab of tabs) {
      if (!searching && tab.hash === "#" + topic.id) tab.setAttribute("aria-current", "true");
      else tab.removeAttribute("aria-current");
    }
    for (const group of chapters) group.element.open = !searching && group === chapter;

    results.hidden = !searching;
    const matches = [];
    if (searching) {
      for (const group of chapters) {
        if (season && group.element.dataset.season !== season) continue;
        if (params.has("comicChapter") && chapter && group !== chapter) continue;
        for (const item of group.items) {
          if (words.every(word => item.terms.includes(word))) matches.push({ row: item.row, title: group.title });
        }
      }
    }
    const total = searching ? matches.length : (chapter?.items.length || 0);
    const pages = Math.max(1, Math.ceil(total / pageSize));
    page = Math.max(1, Math.min(pages, requestedPage));
    const start = (page - 1) * pageSize;
    if (searching) {
      resultList.replaceChildren(...matches.slice(start, start + pageSize).map(({ row, title }) => {
        const result = document.createElement("li");
        const link = row.firstElementChild.cloneNode(true);
        const context = document.createElement("small");
        context.textContent = title;
        link.append(context);
        result.append(link);
        return result;
      }));
      empty.hidden = total !== 0;
      count.textContent = count.dataset.count.replace("{count}", total);
    } else if (chapter) {
      chapter.items.forEach(({ row }, i) => { row.hidden = i < start || i >= start + pageSize; });
    }
    pagination.hidden = pages === 1;
    if (pages > 1) {
      const container = searching ? results : chapter.element.querySelector(".comic-chapter-body");
      if (pagination.parentElement !== container) container.append(pagination);
      pageLabel.textContent = pageLabel.dataset.page.replace("{page}", page).replace("{total}", pages);
      prev.disabled = page === 1;
      next.disabled = page === pages;
    }
  }

  function navigate(url, { replace = false, focus } = {}) {
    if (url.href !== location.href) {
      if (replace) history.replaceState(history.state, "", url);
      else history.pushState(null, "", url);
    }
    render();
    focus?.focus({ preventScroll: true });
  }

  function choose(hash, focus) {
    const url = new URL(location.href);
    for (const key of ["comicQ", "comicChapter", "comicSeason", "comicPage"]) url.searchParams.delete(key);
    url.hash = hash;
    navigate(url, { focus });
  }

  function alignLinkedSection() {
    if (!/^#comic-(chapter|topic)-/.test(location.hash)) return;
    const heading = library.querySelector("details[open] summary") || library.querySelector(".comic-library-head");
    const bounds = heading.getBoundingClientRect();
    const headerBottom = document.querySelector(".site-header").getBoundingClientRect().bottom;
    if (bounds.top < headerBottom || bounds.bottom > window.innerHeight) {
      heading.scrollIntoView({ block: "start", behavior: "instant" });
    }
  }

  for (const tab of tabs) {
    tab.addEventListener("click", event => {
      if (event.button || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
      event.preventDefault();
      choose(tab.hash, tab);
    });
  }
  for (const { element, topic } of chapters) {
    const summary = element.querySelector("summary");
    summary.addEventListener("click", event => {
      event.preventDefault();
      const start = summary.getBoundingClientRect().top;
      choose(element.open ? topic.id : "comic-chapter-" + element.dataset.chapter, summary);
      // Keep this heading under the pointer when a previously open chapter above it closes.
      const shift = summary.getBoundingClientRect().top - start;
      if (Math.abs(shift) >= 1) window.scrollBy({ top: shift, behavior: "instant" });
    });
  }

  function updateSearch() {
    const url = new URL(location.href);
    const hadQuery = url.searchParams.has("comicQ");
    if (search.value) url.searchParams.set("comicQ", search.value);
    else url.searchParams.delete("comicQ");
    for (const key of ["comicChapter", "comicSeason", "comicPage"]) url.searchParams.delete(key);
    url.hash = library.id;
    navigate(url, { replace: hadQuery });
  }

  form.hidden = false;
  library.dataset.enhanced = "";
  search.addEventListener("input", event => { if (!event.isComposing) updateSearch(); });
  search.addEventListener("compositionend", updateSearch);
  form.addEventListener("submit", event => { event.preventDefault(); updateSearch(); });
  empty.querySelector("button").addEventListener("click", () => {
    search.value = "";
    updateSearch();
    search.focus();
  });

  for (const [button, delta] of [[prev, -1], [next, 1]]) {
    button.addEventListener("click", () => {
      const url = new URL(location.href);
      if (page + delta === 1) url.searchParams.delete("comicPage");
      else url.searchParams.set("comicPage", page + delta);
      navigate(url);
      const first = pagination.parentElement.querySelector("ul li:not([hidden]) a");
      first?.focus({ preventScroll: true });
      first?.scrollIntoView({ block: "nearest" });
    });
  }
  window.addEventListener("popstate", render);
  window.addEventListener("hashchange", () => { render(); alignLinkedSection(); });
  // A native deep link targets the episode list inside the disclosure. Include its heading.
  window.addEventListener("pageshow", event => {
    if (!event.persisted) requestAnimationFrame(alignLinkedSection);
  });
  render();
}
