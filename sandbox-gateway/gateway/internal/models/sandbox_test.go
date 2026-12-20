package models

import "testing"

func TestSetEnvRoundtrip(t *testing.T) {
	s := &Sandbox{}
	if got, err := s.Env(); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v, %v", got, err)
	}
	s.SetEnv(nil)
	if s.EnvJSON != "" {
		t.Fatalf("nil encode: %q", s.EnvJSON)
	}
	s.SetEnv(map[string]string{})
	if s.EnvJSON != "" {
		t.Fatalf("empty encode: %q", s.EnvJSON)
	}
	s.SetEnv(map[string]string{"A": "1", "B": "two"})
	got, err := s.Env()
	if err != nil || got["A"] != "1" || got["B"] != "two" {
		t.Fatalf("%v", got)
	}
}

func TestSetLabelsRoundtrip(t *testing.T) {
	s := &Sandbox{}
	s.SetLabels(map[string]string{"team": "ops", "env": "dev"})
	got, err := s.Labels()
	if err != nil || got["team"] != "ops" || got["env"] != "dev" {
		t.Fatalf("%v", got)
	}
}

func TestInvalidEnvOrLabelsNeverReturnPartialData(t *testing.T) {
	for _, data := range []string{"{", "null", "[]", `{"valid":"yes","invalid":null}`, `{"valid":"yes","invalid":1}`} {
		s := &Sandbox{EnvJSON: data, LabelsJSON: data}
		if got, err := s.Env(); err == nil || got != nil {
			t.Fatalf("decoded invalid env %q: %v", data, got)
		}
		if got, err := s.Labels(); err == nil || got != nil {
			t.Fatalf("decoded invalid labels %q: %v", data, got)
		}
	}
}
