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

func TestSetEndpointsRoundtrip(t *testing.T) {
	s := &Sandbox{}
	if len(s.Endpoints()) != 0 {
		t.Fatal("empty")
	}
	s.SetEndpoints(nil)
	if s.EndpointsJSON != "" {
		t.Fatal("nil")
	}
	s.SetEndpoints(map[int]string{8765: "10.0.0.1:8765", 22: "10.0.0.1:22"})
	got := s.Endpoints()
	if got[8765] != "10.0.0.1:8765" || got[22] != "10.0.0.1:22" {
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

func TestInvalidEndpointMap(t *testing.T) {
	s := &Sandbox{EndpointsJSON: "[]"}
	if len(s.Endpoints()) != 0 {
		t.Fatalf("endpoints: %v", s.Endpoints())
	}

	s.EndpointsJSON = `{"not-int":"x","22":"h:22"}`
	eps := s.Endpoints()
	if eps[22] != "h:22" {
		t.Fatalf("%v", eps)
	}
	if _, ok := eps[0]; ok {
		t.Fatal("non-int key should be skipped")
	}
}

func TestItoaAtoi(t *testing.T) {
	if itoa(42) != "42" {
		t.Fatal(itoa(42))
	}
	n, ok := atoi("99")
	if !ok || n != 99 {
		t.Fatal(n, ok)
	}
	if _, ok := atoi("x"); ok {
		t.Fatal("expected fail")
	}
}
