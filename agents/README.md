# agents

The built-in role packs (`ClarifyAgent`, `ImplementAgent`, `TestReviewAgent`,
`DeliverAgent`) live in
[`server/internal/agentcatalog/internal/app/team_embed/`](../server/internal/agentcatalog/internal/app/team_embed/):
`workspace/` holds the Chinese pack and `workspace.en/` the English one. The
server embeds them for onboarding and "new Agent from template"; this directory
only holds the script that packs them for manual import.

```bash
./agents/pack.sh                         # every role, Chinese
./agents/pack.sh --lang en               # every role, English
./agents/pack.sh --lang en ClarifyAgent  # one role
```

ZIPs land in `agents/dist/` (`<Role>.zip`, `<Role>.en.zip`); import them in
Agent Studio, then pick a coding tool and model group.
