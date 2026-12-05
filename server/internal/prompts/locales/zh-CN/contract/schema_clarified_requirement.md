

## 产物:需求规格 clarified_requirement
调用 `set_clarified_requirement` 写入完整需求规格(对齐 ISO/IEC/IEEE 29148 / PRD 子集)。
**必填字段**:`title`、`summary`、`background`、`goals[]`(≥1)、`in_scope[]`(≥1)、`out_of_scope[]`(≥1)、`functional_requirements[]`(≥1;每条含 `title`+`detail`+≥1 `acceptance_criteria`;`priority` 取 must|should|could,缺省 must)、`assumptions[]`/`dependencies[]`/`constraints[]`(各≥1;无实质内容时写明确「无额外…(已与用户确认)」,禁止省略键)。
**可选字段**(有则写):`work_kind`(bug|feature|other)、`success_metrics`、`personas`、`user_scenarios`、`non_functional_requirements`(category: performance|security|usability|reliability|compatibility|other;可含 metric)、`external_interfaces`、`data_entities`、`business_rules`、`edge_cases`、`limitations`、`risks`、`glossary`。
**禁止**:排期/里程碑/交付日期。需求规格只能用 `set_clarified_requirement`。写入时 `open_questions` 必须为空,未定的点先向用户确认。
