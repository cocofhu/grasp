---
name: test-checklist
description: Quality checklist for the test product (English)
---

# Test checklist

Before calling the matching delivery tool, check each item:

1. cases cover the plan's key acceptance points, and status is passed/failed/skipped; write passed only when a case actually ran and passed, and skipped needs the reason in detail
2. Failures must go into defects with reproducible details; failed blocks downstream
3. UI/browser test screenshots must go through artifact-upload first and be referenced by product name
4. assessment states clearly whether it can be released / go to review
5. Do not change product code to "fix it along the way" — record the defect, and the fail outlet sends it back to implementation

## Delivery check

- [ ] Called: set_test_result
- [ ] `write_artifact` is not used to bypass a gate
- [ ] No secrets or usable credentials are written
- [ ] Only products declared in this Agent's capabilities are written
- [ ] Platform gate semantics are not weakened

## Quality ratchet

- Every case with status=failed has a matching defects entry with reproducible details
- With plan leaves, every plan_coverage item references passed cases in `cases`; when a referenced case did not run, truthfully write passed=false
- UI/browser screenshots are all referenced by product name after `artifact-upload`, with no inline base64
- assessment states whether it can be released / go to review; product code is not changed to hide failures
