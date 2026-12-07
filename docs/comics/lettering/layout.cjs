const assert = require('node:assert/strict');

const clamp = (n, low, high) => Math.min(high, Math.max(low, n));

function rgb(raster, x, y) {
  const first = (y * raster.info.width + x) * 3;
  return raster.data.subarray(first, first + 3);
}

function isPaper(p) {
  return Math.min(...p) > 235 && Math.max(...p) - Math.min(...p) < 22;
}

function locateGutter(raster, axis) {
  const vertical = axis === 'x';
  const size = vertical ? raster.info.width : raster.info.height;
  const length = vertical ? raster.info.height : raster.info.width;
  const midpoint = Math.floor(size / 2);
  const radius = Math.round(size * 0.05);
  const possible = [];
  for (let line = midpoint - radius; line <= midpoint + radius; line++) {
    let hits = 0;
    let samples = 0;
    for (let off = 12; off < length - 12; off += 7) {
      if (isPaper(vertical ? rgb(raster, line, off) : rgb(raster, off, line))) hits++;
      samples++;
    }
    if (hits / samples >= 0.96) possible.push(line);
  }
  const seams = [];
  for (const line of possible) {
    const seam = seams.at(-1);
    if (seam?.end === line - 1) seam.end = line;
    else seams.push({ start: line, end: line });
  }
  const centers = seams
    .filter(seam => seam.end > seam.start)
    .map(seam => Math.round((seam.start + seam.end) / 2));
  return centers.sort((a, b) => Math.abs(a - midpoint) - Math.abs(b - midpoint))[0] ?? midpoint;
}

function panelRegions(raster) {
  const { width, height, channels } = raster.info;
  assert.equal(channels, 3);
  const xs = [0, locateGutter(raster, 'x'), width];
  const ys = [0, locateGutter(raster, 'y'), height];
  return [0, 1, 2, 3].map(index => {
    const row = Math.floor(index / 2);
    const col = index % 2;
    const region = { x: xs[col], y: ys[row], width: xs[col + 1] - xs[col], height: ys[row + 1] - ys[row] };
    return region;
  });
}

// Sample ink under a candidate balloon. Extend above a busy panel when a screen
// label or a second character occupies the space above the speaker.
function clearForText(raster, region, left, top, width, height) {
  let marked = 0;
  const step = 5;
  const area = width * height / (step * step);
  const bottom = Math.min(region.height - step, top + height);
  for (let y = Math.max(7, Math.round(top)); y < bottom; y += step) {
    for (let x = Math.round(left + 6); x < left + width - 6; x += step) {
      const at = ((region.y + y) * raster.info.width + region.x + x) * 3;
      const data = raster.data;
      const below = at + step * raster.info.width * 3;
      const beside = at + step * 3;
      const ink = Math.max(data[at], data[at + 1], data[at + 2]) < 116;
      const edge = Math.abs(data[at + 1] - data[below + 1]) > 33
        || Math.abs(data[at + 1] - data[beside + 1]) > 33;
      if (ink || edge) marked++;
    }
  }
  return marked <= area * .042;
}

function place(raster, region, line) {
  const { x, y, min, max, width, height } = line;
  const preferred = clamp(x - width / 2, min, max - width);
  // Vary the text box independently of its tail. Try both shoulders before
  // moving higher, so a nearby prop doesn't send the line to a distant corner.
  let left = preferred;
  let top = y - 29 - height;
  for (let lift = 0; top + height > 0; lift += 10) {
    top = y - 29 - height - lift;
    const candidate = [0, -28, 28, -56, 56].map(dx => clamp(preferred + dx, min, max - width))
      .find(at => clearForText(raster, region, at, top, width, height));
    if (candidate !== undefined) {
      left = candidate;
      break;
    }
  }
  return { left, top, width, height, x, y, portrait: line.portrait };
}

async function compose(page, { task, uri, regions, raster, portraits }) {
  const { id, language: edition, title, summary: footer } = task;
  const panels = task.panels.map((panel, i) => {
    const region = regions[i];
    return panel.map(({ anchor, text, portrait }) => {
      if (anchor) {
        return { x: anchor[0] * region.width / 1000, y: anchor[1] * region.height / 1000 - 4, text };
      }
      assert(portraits[portrait], 'Missing off-panel speaker artwork for ' + portrait);
      return { x: region.width * .77, y: -34, portrait: portraits[portrait], text };
    });
  });
  const frame = { width: raster.info.width, height: raster.info.height };
  const measured = await page.evaluate(async ({ comic, edition, uri, regions, panels, frame }) => {
    document.documentElement.lang = edition === 'zh' ? 'zh-CN' : 'en';
    document.querySelector('h1').textContent = comic.title;
    document.querySelector('.series').textContent = 'Grasp × AI-chan　/　' + comic.id;
    document.querySelector('.takeaway').textContent = comic.footer;
    document.querySelector('.credit').textContent = edition === 'zh'
      ? '角色设定 · ZipZipPipe / 胖次狐 · AI-chan Sheets · CC BY-NC-SA 4.0'
      : 'Character designs · ZipZipPipe / 胖次狐 · AI-chan Sheets · CC BY-NC-SA 4.0';
    const holder = document.querySelector('figure');
    holder.style.gridTemplateColumns = regions[0].width + 'px ' + regions[1].width + 'px';
    for (const [i, lines] of panels.entries()) {
      const region = regions[i];
      const panel = document.createElement('section');
      panel.className = 'panel';
      const scene = document.createElement('div');
      scene.className = 'scene';
      scene.style.height = region.height + 'px';
      const image = new Image(frame.width, frame.height);
      image.alt = '';
      image.src = uri;
      image.style.left = -region.x + 'px';
      image.style.top = -region.y + 'px';
      scene.append(image);
      panel.append(scene);
      holder.append(panel);
      for (const line of lines) {
        const bubble = document.createElement('p');
        bubble.className = 'balloon';
        bubble.textContent = line.text;
        panel.append(bubble);
        if (line.portrait) {
          const portrait = new Image(70, 70);
          portrait.className = 'portrait';
          portrait.alt = '';
          portrait.src = line.portrait;
          panel.append(portrait);
        }
      }
    }
    await Promise.all([document.fonts.ready, ...Array.from(holder.querySelectorAll('img'), img => img.decode())]);
    const ctx = document.createElement('canvas').getContext('2d');
    const segmenter = new Intl.Segmenter(edition === 'zh' ? 'zh-CN' : 'en', { granularity: 'word' });
    function wrapDialogue(bubble, maxWidth) {
      const text = bubble.textContent;
      const css = getComputedStyle(bubble);
      ctx.font = css.fontWeight + ' ' + css.fontSize + ' ' + css.fontFamily;
      const available = maxWidth - parseFloat(css.paddingLeft) - parseFloat(css.paddingRight) - 2;
      const measure = value => ctx.measureText(value.trim()).width;
      const natural = measure(text);
      if (natural <= available) return;
      // Keep identifiers, numbers with units, and closing punctuation together.
      const keep = [...text.matchAll(/\w+(?:[-./:@]\w+)+|\d+(?:\.\d+)?\s*(?:分钟|小时|秒钟|秒|天|GB|MB|%)/gu)];
      const breaks = [0, ...Array.from(segmenter.segment(text), s => s.index + s.segment.length)
        .filter(i => !keep.some(m => m.index < i && i < m.index + m[0].length)
          && !/^[\s，。、；？！：」』）…,.!?;:’]/u.test(text.slice(i))
          && !/[「『（(]$/u.test(text.slice(0, i)))];
      const goal = natural / Math.ceil(natural / available);
      const best = new Map([[0, { cost: 0, parts: [] }]]);
      for (const end of breaks.slice(1)) {
        for (const [start, prior] of best) {
          if (start >= end) continue;
          const part = text.slice(start, end);
          const width = measure(part);
          if (width > available || !part.trim()) continue;
          const ragged = (width - goal) / goal;
          const midClause = end < text.length && !/[，。、；？！：…,.!?;:]\s*$/u.test(part);
          const cost = prior.cost + 10 + ragged * ragged + (midClause ? .46 : 0);
          if (!best.has(end) || cost < best.get(end).cost) best.set(end, { cost, parts: [...prior.parts, part] });
        }
      }
      const result = best.get(text.length);
      if (result) {
        bubble.replaceChildren(...result.parts.map(part => {
          const span = document.createElement('span');
          span.className = 'line';
          span.textContent = part;
          return span;
        }));
      }
    }
    return Array.from(holder.children, (panel, i) => {
      const lines = panels[i];
      const width = regions[i].width;
      const split = lines.length === 2 ? Math.min(width * .62, Math.max(width * .38, (lines[0].x + lines[1].x) / 2)) : 0;
      const leftIndex = lines.length === 2 && lines[0].x > lines[1].x ? 1 : 0;
      return Array.from(panel.querySelectorAll('.balloon'), (bubble, j) => {
        const min = !split || j === leftIndex ? 16 : split + 8;
        const max = !split || j !== leftIndex ? width - 16 : split - 8;
        const fit = Math.min(max - min, width * (edition === 'zh' ? .56 : .65));
        bubble.style.maxWidth = fit + 'px';
        wrapDialogue(bubble, fit);
        const box = bubble.getBoundingClientRect();
        if (bubble.scrollWidth > bubble.clientWidth + 1 || box.width > max - min + 1) {
          throw new Error('Dialogue overflow in ' + comic.id);
        }
        return { x: lines[j].x, y: lines[j].y, portrait: Boolean(lines[j].portrait),
          min, max, width: box.width, height: box.height };
      });
    });
  }, { comic: { id, title, footer }, edition, uri, regions, panels, frame });

  const positions = measured.map((lines, i) => lines.map(line => place(raster, regions[i], line)));
  const padding = [0, 1].map(row => Math.max(0, ...positions.slice(row * 2, row * 2 + 2).flat().map(b => Math.ceil(12 - b.top))));
  await page.evaluate(({ positions, padding, regions }) => {
    const ns = 'http://www.w3.org/2000/svg';
    document.querySelectorAll('.panel').forEach((panel, i) => {
      const extra = padding[Math.floor(i / 2)];
      panel.style.paddingTop = extra + 'px';
      if (extra) {
        const region = regions[i];
        const wall = document.createElement('canvas');
        wall.className = 'extended-wall';
        wall.width = region.width;
        wall.height = extra + 6;
        const canvas = wall.getContext('2d');
        canvas.drawImage(panel.querySelector('.scene img'), region.x, region.y + 7, region.width, 1, 0, 0, wall.width, wall.height);
        panel.append(wall);
      }
      const bubbles = panel.querySelectorAll('.balloon');
      positions[i].forEach(({ left, top, width, height, x, y, portrait }, j) => {
        const bubble = bubbles[j];
        bubble.style.left = left + 'px';
        bubble.style.top = (top + extra) + 'px';
        // One closed outline keeps the tail and the body seamlessly joined, even
        // when the text must wrap or the speaker stands at the edge of the frame.
        const radius = Math.min(27, height * .45, width / 3);
        const half = Math.min(13, (width - radius * 2) / 4);
        const mid = Math.max(radius + half, Math.min(width - radius - half, x - left + (x < regions[i].width / 2 ? 11 : -11)));
        const tip = x - left;
        const end = y - top;
        const path = document.createElementNS(ns, 'path');
        path.setAttribute('d', [
          'M', radius, 0, 'H', width - radius, 'Q', width, 0, width, radius,
          'V', height - radius, 'Q', width, height, width - radius, height,
          'H', mid + half, 'Q', mid + half * .45, height + 8, tip, end,
          'Q', mid - half * .35, height + 9, mid - half, height,
          'H', radius, 'Q', 0, height, 0, height - radius, 'V', radius,
          'Q', 0, 0, radius, 0, 'Z'
        ].join(' '));
        const outline = document.createElementNS(ns, 'svg');
        outline.classList.add('outline');
        outline.setAttribute('aria-hidden', 'true');
        outline.setAttribute('width', width);
        outline.setAttribute('height', height);
        outline.append(path);
        bubble.prepend(outline);
        if (portrait) {
          const avatar = panel.querySelector('.portrait');
          avatar.style.left = (x - 35) + 'px';
          avatar.style.top = (y + extra + 3) + 'px';
        }
      });
    });
  }, { positions, padding, regions });
  return padding.filter(Boolean).length;
}

module.exports = { compose, panelRegions };
