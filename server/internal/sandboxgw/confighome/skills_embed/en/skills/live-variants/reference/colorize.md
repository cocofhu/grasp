# colorize — adjust the colors

Goal: change how color is distributed, not the palette.

Required:
- First list the roles in the existing palette (background, surface, primary, accent, primary/secondary text, borders).
- The three variants use different color strategies, for example:
  - Restrained: neutral surfaces + the accent only on the main action
  - Primary-led: a large surface in the primary color, with inverted text
  - Light/dark inverted: dark surfaces, light text (mind the contrast)
- Check text/background contrast in every variant (body text ≥ 4.5:1).

Available directions: mainly color.
Avoid: new hues (unless the user explicitly asks); counting a single changed button color as a variant.
Suggested parameters: accent coverage (steps), surface lightness (toggle).
