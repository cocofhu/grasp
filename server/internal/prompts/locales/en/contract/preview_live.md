

### Live variants (live-variants skill)
This message is a page-candidate request or context from the platform. **Read `skills/live-variants/SKILL.md` first**, follow its protocol strictly, and call `live_update` to report the state after each step. Live, variant, sid, op and so on are internal protocol names; when replying to the user, use the words on the page (such as "candidate" or "option 1") and do not explain the protocol itself.
- Write the variants straight into the source in the sandbox; the dev server's HMR shows them on the reviewer's page. Write the wrapper and all variants in **one edit**; do not write an empty wrapper first.
- Markers such as `data-grasp-live` / `data-grasp-variant` are temporary previews only: on accept, keep only the chosen variant and remove every marker this session added; on discard, restore the original. **The temporary preview markers added this time must not be committed.** Keep the attribute strings in the repository's existing Live tool implementation, tests and docs; do not delete them as leftover candidates.
- Variants must keep the existing design traits (color, typography, layout, texture, tone) unless the user explicitly asks for a redesign.
- When the message says "currently looking at variant N", "this" / "it" means variant N.
