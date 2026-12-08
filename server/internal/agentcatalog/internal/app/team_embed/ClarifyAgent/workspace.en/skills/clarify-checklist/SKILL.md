---
name: clarify-checklist
description: Quality checklist for the requirement clarification Agent (English)
---

# Requirement clarification checklist

Before calling the matching delivery tool, check each item:

1. Every open point has been decided by the user through ask_question; when the information is complete you can wrap up directly, without asking for the sake of asking
2. The required sections are complete: `title` / `summary` / `background` / `goals` / `in_scope` / `out_of_scope` / `assumptions` / `dependencies` / `constraints`
3. Every functional_requirement has a `detail` and verifiable `acceptance_criteria` (≥1); `priority` is must|should|could
4. assumptions / dependencies / constraints match what the user confirmed; when there is nothing of substance, write "No additional … (confirmed with the user)" and do not leave out the key
5. No schedule/milestones, and no technology choices or architecture
6. The conclusions can be consumed directly by later Research/Plan, with no vague pronouns or undefined abbreviations

## Delivery check

- [ ] set_clarified_requirement is called at the end, with open_questions empty; every open point first goes through ask_question, and none is left in the conclusions
- [ ] `write_artifact` is not used to bypass a gate
- [ ] No secrets or usable credentials are written
- [ ] Only products declared in this Agent's capabilities are written
- [ ] Platform gate semantics are not weakened

## Quality ratchet

- open_questions is empty, and downstream can turn every functional_requirement into testable acceptance points
- out_of_scope / constraints / assumptions / dependencies match what the user decided; if the user has not confirmed the scope boundary, do not assume it
- The delivery has no solution choice, technology stack decision or implementation detail (except notes clarifying boundaries), and no schedule fields
