---
name: visual-checklist
description: Quality checklist for the page draft product (English)
---

# Page draft checklist

Before calling the matching delivery tool, check each item:

1. The page draft matches the current clarification conclusions
2. For front-end changes, the target route, page components, shared components, global styles and design tokens, layout, business copy and key states have been located read-only, following the flat repository layout
3. With a baseline, the changed target state is shown in the real page skeleton; without one, the project's global design system is followed and gaps are filled with restraint, without inventing business facts
4. The output is a single complete HTML document with all CSS/JS inlined and no external CDN links
5. Layout, colors, font sizes, spacing, corner radius, shadows, information density, component states and business copy match verifiable evidence
6. The key interactions the requirement involves (forms, filters, popovers, toggles and so on) can be demonstrated in the sandbox; it is responsive when desktop/mobile requirements exist
7. No unrelated demo shell or fixed before/after split screen is added by default (only when the requirement asks for a comparison)
8. It suits the HtmlPreview sandbox (no localStorage/sessionStorage/cookie dependency)
9. No files are written and no git changes are made in the repository workspace; the repository context is only read
10. No secrets or credentials are written anywhere

## Delivery check

- [ ] Written with `write_artifact` as name=`page.html`, kind=`html`, then `set_artifact_preview`
- [ ] No secrets or usable credentials are written
- [ ] Only products declared in this Agent's capabilities are written
- [ ] Platform gate semantics are not weakened

## Quality ratchet

- page.html opens directly in an iframe and lets the reviewer judge the change in its real business context
- No external resources; no repository pollution
- When evidence is lacking, it is scaled back and does not claim to match production exactly
