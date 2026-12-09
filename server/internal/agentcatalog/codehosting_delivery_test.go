package agentcatalog_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/lang"
)

func TestDeliveryRoleWorkspaceBytes(t *testing.T) {
	const (
		chineseFiles = "9ae12865df8936c3d270bbb8261a1bc69ecca7d4368da57890d3b0648675a191"
		englishFiles = "58398014188c2ab152e3efbd8b7cb7d0e053a834052b2bfce0b4538e1e11ab3c"
		skillPath    = "skills/git-mr/SKILL.md"
	)
	for _, tc := range []struct {
		name     string
		language string
		filesSHA string
	}{
		{"default", "", chineseFiles},
		{"Chinese", string(lang.ZH), chineseFiles},
		{"English", string(lang.EN), englishFiles},
	} {
		t.Run(tc.name, func(t *testing.T) {
			agent := agentapi.Agent{Language: tc.language}
			if err := agentcatalog.ApplyCreateTemplate("deliver", &agent); err != nil {
				t.Fatal(err)
			}
			wire, err := json.Marshal(agent.Files)
			if err != nil {
				t.Fatal(err)
			}
			if got := fmt.Sprintf("%x", sha256.Sum256(wire)); got != tc.filesSHA {
				t.Fatalf("delivery workspace SHA-256 = %s, want %s", got, tc.filesSHA)
			}

			custom := agentapi.Agent{Language: tc.language, Files: []agentapi.AgentFile{{Path: skillPath, Content: "custom delivery instructions\n"}}}
			if err := agentcatalog.ApplyCreateTemplate("deliver", &custom); err != nil {
				t.Fatal(err)
			}
			if len(custom.Files) != 2 || custom.Files[1] != (agentapi.AgentFile{Path: skillPath, Content: "custom delivery instructions\n"}) {
				t.Fatalf("custom skill was not delivered at its original path: %v", custom.Files)
			}
		})
	}
}
