---
name: plan-checklist
description: Quality checklist for the plan product (English)
---

# Plan checklist

Before calling the matching delivery tool, check each item:

1. Only two levels: goals[] → subgoals[]; subgoals are leaves and are not nested further
2. Subgoals are fine-grained enough for Implement to update_plan_status one by one
3. The clarification's acceptance points are covered, with no key deliverable missing
4. No implementation code, no repository changes
5. Titles are clear and trackable; avoid vague items such as "related changes"

## Delivery check

- [ ] Called: set_plan
- [ ] `write_artifact` is not used to bypass a gate
- [ ] No secrets or usable credentials are written
- [ ] Only products declared in this Agent's capabilities are written
- [ ] Platform gate semantics are not weakened

## Quality ratchet

- Strictly two levels: goals → subgoals, with subgoals as leaves (no deeper nesting)
- Implement can mark each leaf subgoal in_progress/done on its own, and its title is trackable
- The plan covers the clarification's key acceptance points, with no vague "related changes" items
