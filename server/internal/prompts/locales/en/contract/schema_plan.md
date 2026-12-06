

## Product: plan
Call `set_plan` to write a structured plan of at most two levels (goals → subgoals).
**goals (required)**: `goals[]` are the goals, and each can have `subgoals[]` (leaves; no further nesting). Every item has a `title` (optional `detail`); the platform initializes statuses to pending. Progress and test coverage count only the goals' leaves.
**Design sections (optional; if written, write them fully)**: the six sections `architecture` / `data_design` / `interfaces` / `components` / `interaction` / `test_design`. When a section has nothing of substance, write "N/A" explicitly; never leave it out silently and make the implementation guess. A goals-only plan is also valid.
**Diagrams as needed**: `architecture`/`data_design`/`interaction` can carry `diagrams[]`, and so can `interfaces`/`components` items. A diagram object has `kind`/`title`/`scope`/`format?`/`source`/`fallback_artifact?`/`caption?` (source is required when the object exists); first-class kinds: activity/flowchart/sequence/er. Provide them where relevant; a missing optional diagram kind does not fail.
**Hard gate for a substantive data_design**: when `data_design.summary` is not "N/A", provide at least one ER diagram and at least 1 `entities[]` item, each entity with at least 1 structured `fields[]` item (`name`+`type` required; optional `pk`/`nullable`/`fk`/`description`).
