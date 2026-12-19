// Keep each example complete in the document. Wide screens share a sticky
// viewing area; small screens and reduced-motion layouts keep the images inline.
export function mountStory(root, motion) {
  const wide = matchMedia("(min-width: 56rem) and (min-height: 38rem) and (prefers-reduced-motion: no-preference)");
  const screen = root.querySelector("[data-screen]");
  const viewport = screen.querySelector("[data-window]");
  const steps = [...root.querySelectorAll("[data-interface]")];
  const visuals = steps.map(step => step.querySelector("[data-visual]"));
  const links = [...screen.querySelectorAll("a")];
  const header = document.querySelector(".site-header");
  const nav = [...header.querySelectorAll("[data-section]")].map(link => ({
    link, section: document.getElementById(link.dataset.section),
  }));
  const reference = document.getElementById("reference");
  const typed = root.querySelector("[data-typed]");
  const request = typed.textContent;
  const handover = .64;
  let active = -1;
  let frame = 0;
  let lastBlend;

  // Two neighboring screenshots share the same sticky window during a
  // transition. Its clipping edge is tied directly to scroll position.
  function show(from, to, progress) {
    const index = progress < .5 ? from : to;
    const blending = from !== to;
    const key = from + "/" + to + "/" + Math.round(progress * 1000);
    if (key === lastBlend) return;
    lastBlend = key;
    visuals.forEach((visual, i) => {
      visual.hidden = i !== from && i !== to;
      visual.inert = i !== index;
      visual.toggleAttribute("data-incoming", blending && i === to);
      visual.toggleAttribute("data-outgoing", blending && i === from);
    });
    if (blending) viewport.style.setProperty("--blend", progress.toFixed(3));
    if (active !== index) {
      steps.forEach((step, i) => step.toggleAttribute("data-current", i === index));
      links.forEach((link, i) => {
        if (i === index) link.setAttribute("aria-current", "step");
        else link.removeAttribute("aria-current");
      });
      active = index;
    }
  }

  // The Conversation request types itself out over the first part of its chapter.
  function setProgress(visual, progress) {
    visual.style.setProperty("--scene-progress", progress.toFixed(3));
    if (visual !== visuals[0]) return;
    const length = Math.round(Math.min(1, progress / .34) * request.length);
    if (typed.textContent.length !== length) typed.textContent = request.slice(0, length);
    typed.parentElement.toggleAttribute("data-typing", length < request.length);
  }

  function update() {
    frame = 0;
    const headerBottom = header.getBoundingClientRect().bottom;
    const marker = headerBottom + (innerHeight - headerBottom) * .44;
    if (wide.matches) {
      // The stage stays pinned while the section scrolls past. Each chapter
      // owns an equal share of that distance and hands over in its last part.
      const box = root.getBoundingClientRect();
      const runway = box.height - (innerHeight - headerBottom);
      const position = Math.max(0, Math.min(.9999, (headerBottom - box.top) / runway)) * steps.length;
      const index = Math.floor(position);
      const local = position - index;
      if (index < steps.length - 1 && local > handover) show(index, index + 1, (local - handover) / (1 - handover));
      else show(index, index, 1);
      screen.style.setProperty("--chapter-fill", Math.max(.12, Math.min(1, local / handover)).toFixed(3));
      // The composer types and runs, the preview moves closer, and the SSH
      // route draws from the IDE to the workspace. Scrolling back retraces it.
      visuals.forEach((visual, i) => {
        if (visual.hidden) return;
        setProgress(visual, i < index ? 1 : i > index ? 0 : Math.min(1, local / (handover * .9)));
      });
    } else if (!motion.matches) {
      for (const visual of visuals) {
        const box = visual.getBoundingClientRect();
        if (box.bottom < 0 || box.top > innerHeight) continue;
        setProgress(visual, Math.min(1, Math.max(0, (innerHeight - box.top) / (box.height + innerHeight * .26))));
      }
    }
    const current = reference.getBoundingClientRect().top <= marker ? null :
      nav.filter(({ section }) => section.getBoundingClientRect().top <= marker).at(-1);
    for (const item of nav) {
      if (item === current) item.link.setAttribute("aria-current", "location");
      else item.link.removeAttribute("aria-current");
    }
  }

  function schedule() {
    if (!frame) frame = requestAnimationFrame(update);
  }

  function layout() {
    lastBlend = null;
    active = -1;
    if (wide.matches) {
      visuals.forEach(visual => viewport.append(visual));
      screen.hidden = false;
      root.setAttribute("data-pinned", "");
    } else {
      root.removeAttribute("data-pinned");
      visuals.forEach((visual, i) => {
        visual.style.removeProperty("--scene-progress");
        typed.textContent = request;
        typed.parentElement.removeAttribute("data-typing");
        visual.hidden = false;
        visual.inert = false;
        visual.removeAttribute("data-incoming");
        visual.removeAttribute("data-outgoing");
        steps[i].querySelector(".case-detail").before(visual);
      });
      screen.hidden = true;
    }
    update();
  }

  // Chapters share one place on the pinned stage, so their anchors scroll to
  // the chapter's share of the section instead.
  root.addEventListener("click", event => {
    const link = event.target.closest('a[href^="#case-"]');
    if (!wide.matches || !link) return;
    const index = steps.findIndex(step => "#" + step.id === link.getAttribute("href"));
    if (index < 0) return;
    event.preventDefault();
    const headerBottom = header.getBoundingClientRect().bottom;
    const box = root.getBoundingClientRect();
    const runway = box.height - (innerHeight - headerBottom);
    scrollTo({ top: scrollY + box.top - headerBottom + runway * (index + .3) / steps.length });
    history.replaceState(null, "", link.getAttribute("href"));
  });
  root.addEventListener("focusin", event => {
    const step = event.target.closest(".story-step");
    if (wide.matches && step) {
      const index = steps.indexOf(step);
      show(index, index, 1);
    }
  });
  wide.addEventListener("change", layout);
  motion.addEventListener("change", layout);
  window.addEventListener("scroll", schedule, { passive: true });
  window.addEventListener("hashchange", schedule);
  document.addEventListener("focusin", schedule);
  window.addEventListener("resize", schedule);
  window.addEventListener("pageshow", schedule);
  const observer = new ResizeObserver(schedule);
  for (const element of [root, header, document.getElementById("deploy")]) observer.observe(element);
  layout();
}
