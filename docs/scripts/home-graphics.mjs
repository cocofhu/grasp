const shapes = {
  expand: '<path d="M14 4h6v6M10 20H4v-6m15-9-6 6M5 19l6-6"/>',
  focus: '<path d="M8 3H3v5m13-5h5v5M3 16v5h5m13-5v5h-5"/><circle cx="12" cy="12" r="2.6"/>',
};
export function graphicDefs() {
  return `<svg class="graphic-defs" width="0" height="0" aria-hidden="true"><defs>${Object.entries(shapes).map(([name, shape]) =>
    `<symbol viewBox="0 0 24 24" id="graphic-${name}">${shape}</symbol>`).join("")}</defs></svg>`;
}
export function glyph(name) {
  return `<svg class="glyph" viewBox="0 0 24 24" aria-hidden="true" focusable="false"><use href="#graphic-${name}"></use></svg>`;
}

// One route runs from Grasp through the gateway card to the runtime. On a
// phone it turns a corner so the three endpoints retain their scale.
export function gatewayTraces(compact = false) {
  const prefix = compact ? "mobile" : "wide";
  const route = compact ? "M92 134V276H200" : "M236 166H812";
  return `<svg class="gateway-art gateway-art--${prefix}" viewBox="0 0 ${compact ? "420 380" : "1200 358"}" aria-hidden="true" focusable="false">
    <path class="gateway-wire" d="${route}" pathLength="100"/>
    <path class="gateway-pulse" d="${route}" pathLength="100"/><path class="gateway-pulse" d="${route}" pathLength="100"/>
    <path class="gateway-signal" d="${route}" pathLength="100"/>
  </svg>`;
}

// The built-in SSH gateway connects an IDE to the same workspace as the agent.
export function sshDrawing(labels, logo) {
  const route = "M160 125H467";
  return `<figure class="ssh-drawing">
    <svg viewBox="0 0 640 252" aria-hidden="true" focusable="false">
      <path class="ssh-guide" d="${route}"/><path class="ssh-trace" pathLength="1" d="${route}"/>
      <g class="ssh-device"><rect x="36" y="73" width="123" height="84" rx="7"/><path d="M45 82h105v65H45zM36 157l-13 13h149l-13-13"/><path class="ssh-feature" d="m76 103 11 10-11 10m18 0h16"/></g>
      <g class="ssh-device"><rect x="284" y="89" width="72" height="72" rx="15"/><image href="${logo}" x="296" y="100" width="48" height="48"/></g>
      <g class="ssh-device"><rect x="468" y="75" width="133" height="94" rx="7"/><path d="M468 95h133m-99 0v74m-23-83h3m5 0h3"/><path class="ssh-feature" d="M515 110h49m-49 13h32m-32 13h54"/></g>
    </svg><figcaption>${labels.map(label => `<span>${label}</span>`).join("")}</figcaption>
  </figure>`;
}
