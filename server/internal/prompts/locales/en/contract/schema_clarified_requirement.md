

## Product: requirement specification clarified_requirement
Call `set_clarified_requirement` to write the complete requirement specification (aligned with ISO/IEC/IEEE 29148 / a PRD subset).
**Required fields**: `title`, `summary`, `background`, `goals[]` (≥1), `in_scope[]` (≥1), `out_of_scope[]` (≥1), `functional_requirements[]` (≥1; each with `title`+`detail`+≥1 `acceptance_criteria`; `priority` is must|should|could, default must), `assumptions[]`/`dependencies[]`/`constraints[]` (≥1 each; when there is nothing of substance, write an explicit "No additional … (confirmed with the user)"; never omit the keys).
**Optional fields** (write them when they apply): `work_kind` (bug|feature|other), `success_metrics`, `personas`, `user_scenarios`, `non_functional_requirements` (category: performance|security|usability|reliability|compatibility|other; may include metric), `external_interfaces`, `data_entities`, `business_rules`, `edge_cases`, `limitations`, `risks`, `glossary`.
**Not allowed**: schedules, milestones or delivery dates. The requirement specification can only be written with `set_clarified_requirement`. `open_questions` must be empty when writing; confirm undecided points with the user first.
