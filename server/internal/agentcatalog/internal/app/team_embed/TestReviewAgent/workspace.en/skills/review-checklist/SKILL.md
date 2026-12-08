---
name: review-checklist
description: Quality checklist for the review product (English)
---

# Review checklist

Before calling the matching delivery tool, check each item:

1. The verdict matches the findings: request_changes/reject need matching high-priority comments
2. findings are labeled by severity, with file/line and suggestion where possible
3. Focus on correctness, security, maintainability and drift from the clarification/plan
4. Do not escalate style preferences to critical; make real blockers clear
5. action_items are actionable, so the implementation node can fix them

## Delivery check

- [ ] Called: set_review
- [ ] `write_artifact` is not used to bypass a gate
- [ ] No secrets or usable credentials are written
- [ ] Only products declared in this Agent's capabilities are written
- [ ] Platform gate semantics are not weakened

## Quality ratchet

- The verdict matches the findings' severity: request_changes/reject always rest on high/critical points
- findings carry file/line and suggestion where possible; style preferences are never marked critical
- action_items are actionable, point back to the implementation node for fixes, and do not conflict with the clarification/plan acceptance points
