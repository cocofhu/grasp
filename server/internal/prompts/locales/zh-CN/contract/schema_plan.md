

## 产物:计划 plan
调用 `set_plan` 写入最多两级(大目标→小目标)的结构化计划。
**goals(强制)**:`goals[]` 大目标,每个可含 `subgoals[]` 小目标(叶子,不可再嵌套);每项 `title`(可选 `detail`);状态由平台初始化为 pending。进度与测试覆盖只计 goals 叶子。
**设计区(可选,写则写全)**:`architecture` / `data_design` / `interfaces` / `components` / `interaction` / `test_design` 六节;某节无实质内容时显式写「不涉及」,禁止静默省略导致实现猜测。纯 goals 计划也合法。
**图按需**:`architecture`/`data_design`/`interaction` 可挂 `diagrams[]`;`interfaces`/`components` 项亦可。图对象含 `kind`/`title`/`scope`/`format?`/`source`/`fallback_artifact?`/`caption?`(有对象则 source 必填);一等 kind:activity/flowchart/sequence/er。涉及则尽量提供,缺可选图种不失败。
**实质 data_design 硬门禁**:`data_design.summary` 不是「不涉及」/「N/A」时,必须提供至少一张 ER、至少 1 个 `entities[]`,且每个实体至少 1 个结构化 `fields[]`(每项 `name`+`type` 必填;可选 `pk`/`nullable`/`fk`/`description`)。
