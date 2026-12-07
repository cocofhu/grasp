# layout — adjust the layout

Goal: change how the content inside the element is organized in space.

Required:
- The three variants use three different layout shapes, any three of: vertical stack / side-by-side columns / grid / asymmetric / layered.
- On narrow screens (≤ 480px) every variant falls back naturally to a single column, with no horizontal scrolling.
- No content or interaction is lost; any reordering follows the reading logic.

Available directions: mainly layout, with structure and density as support.
Avoid: counting a spacing change alone as a layout; changing the parent container (it affects sibling elements).
Suggested parameters: column ratio (steps), spacing (range), alignment (steps).
