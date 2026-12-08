---
name: research-checklist
description: Quality checklist for the research product (English)
---

# Research checklist

Before calling the matching delivery tool, check each item:

1. The questions cover the key uncertainties for the implementation, and each has a clear answer or a marked gap
2. findings can be traced to code/docs/experiments; avoid vague advice
3. The recommendation matches the clarified scope and does not enlarge the requirement on its own
4. Risks, constraints and follow_ups are named to help choose a solution

## Delivery check

- [ ] Called: set_research
- [ ] `write_artifact` is not used to bypass a gate
- [ ] No secrets or usable credentials are written
- [ ] Only products declared in this Agent's capabilities are written
- [ ] Platform gate semantics are not weakened

## Quality ratchet

- Every question has a checkable answer, or is clearly marked "not verified / gap" with its impact
- findings point to specific paths, docs or experiment results, not just slogan-like advice
- The recommendation gives a clear direction and is not written as a comparison of many options
