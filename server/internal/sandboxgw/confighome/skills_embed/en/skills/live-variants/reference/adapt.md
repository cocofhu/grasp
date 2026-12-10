# adapt — fit different screens

Goal: make the selected element work well on narrow screens, wide screens and touch screens.

Required:
- Every variant covers the three ranges ≤ 480px, 481–1024px and > 1024px, using the project's existing breakpoints.
- Touch targets ≥ 40×40px, with ≥ 8px between neighboring clickable elements.
- The three variants use different fallback strategies on narrow screens: single-column stack / horizontal swipe / collapse and expand.
- Long text, long words and numbers do not overflow their containers.

Available directions: layout, density, structure.
Avoid: "adapting" by only hiding content; hard-coded widths.
Suggested parameters: column count per breakpoint (steps), collapse on narrow screens (toggle).
