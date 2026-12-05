package models

import (
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
)

func TestGraphLanguages(t *testing.T) {
	english := Graph{Nodes: []Node{
		{ID: "in", Type: "input"},
		{ID: "a", Type: "agent", Language: "en"},
		{ID: "b", Type: "agent", Language: "en"},
		{ID: "gate", Type: "human_gate"},
	}}
	mixed := Graph{Nodes: append([]Node{{ID: "c", Type: "agent", Language: "zh-CN"}}, english.Nodes...)}
	legacy := Graph{Nodes: []Node{{ID: "old", Type: "agent"}, {ID: "gate", Type: "human_gate"}}}
	for name, tc := range map[string]struct {
		got, want lang.Tag
	}{
		"agreed":                {english.AgreedLanguage(), lang.EN},
		"disagreeing":           {mixed.AgreedLanguage(), lang.Default},
		"unset is the default":  {legacy.AgreedLanguage(), lang.Default},
		"no agents":             {Graph{}.AgreedLanguage(), lang.Default},
		"agent node":            {mixed.NodeLanguage("c"), lang.ZH},
		"gate follows the run":  {english.NodeLanguage("gate"), lang.EN},
		"gate in a mixed run":   {mixed.NodeLanguage("gate"), lang.Default},
		"missing node":          {english.NodeLanguage("gone"), lang.Default},
		"input follows the run": {english.LanguageOf(&english.Nodes[0]), lang.EN},
		"agent keeps its own":   {mixed.LanguageOf(&mixed.Nodes[2]), lang.EN},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: %q, want %q", name, tc.got, tc.want)
		}
	}
}
