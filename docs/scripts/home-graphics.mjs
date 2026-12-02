const shapes = {
  expand: '<path d="M14 4h6v6M10 20H4v-6m15-9-6 6M5 19l6-6"/>',
  focus: '<path d="M8 3H3v5m13-5h5v5M3 16v5h5m13-5v5h-5"/><circle cx="12" cy="12" r="2.6"/>',
};
export function graphicDefs() {
  return `<svg class="graphic-defs" width="0" height="0" aria-hidden="true"><defs>${Object.entries(shapes).map(([name, shape]) =>
    `<symbol viewBox="0 0 24 24" id="graphic-${name}">${shape}</symbol>`).join("")}</defs></svg>`;
}
// Arrow characters such as ↗ render as color emoji on iOS, so links draw their arrows.
const arrows = { out: "M7 17 17 7M8.5 7H17v8.5", right: "M5 12h14m-6-6 6 6-6 6", down: "M12 5v14m-6-6 6 6 6-6", up: "M12 19V5m-6 6 6-6 6 6" };
export function arrow(name) {
  return `<svg class="arrow" viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path d="${arrows[name]}"/></svg>`;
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
