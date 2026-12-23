package config

import "testing"

func TestStrictConfigurationSource(t *testing.T) {
	var option struct {
		Limit int `yaml:"limit"`
	}
	for _, bad := range []string{"limit: 1\n---\nlimit: 2", "other: 2", "limit: 1\nlimit: 2", "limit: no"} {
		if err := decode([]byte(bad), &option); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if err := decode([]byte("limit: 2"), &option); err != nil || option.Limit != 2 {
		t.Fatalf("valid input: %v %v", option, err)
	}
	if err := decode(nil, &option); err != nil || option.Limit != 2 {
		t.Fatalf("empty input: %v %v", option, err)
	}
}
