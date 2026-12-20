package api

import (
	"encoding/json"
	"reflect"
	"testing"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/service"
)

func TestCreateSandboxBodyToServiceRequest(t *testing.T) {
	var body createSandboxBody
	if err := json.Unmarshal([]byte(`{
		"image":"agent", "provider":"opencode", "workspaceDir":"/project",
		"env":{"MODE":"test"}, "labels":{"team":"dev"},
		"ports":[5000,5001], "mounts":["/tmp/src:/src"],
		"config":{"configRoot":"/home/agent","hostPath":"/tmp/config","bundleUrl":"https://example.org/config","headers":"X-Test: config"},
		"resources":{"cpuCores":0.5,"memoryMB":1024,"diskGi":8}
	}`), &body); err != nil {
		t.Fatal(err)
	}
	want := service.CreateRequest{
		Image: "agent", Provider: "opencode", WorkspaceDir: "/project",
		Env: map[string]string{"MODE": "test"}, Labels: map[string]string{"team": "dev"},
		Ports: []int{5000, 5001}, Mounts: []string{"/tmp/src:/src"},
		Config: &driver.ConfigInject{
			ConfigRoot: "/home/agent", HostPath: "/tmp/config",
			BundleURL: "https://example.org/config", Headers: "X-Test: config",
		},
		CPUCores: 0.5, MemoryMB: 1024, DiskGi: 8,
	}
	if got := body.serviceRequest(); !reflect.DeepEqual(got, want) {
		t.Fatalf("mapped request = %+v, want %+v", got, want)
	}
	if got := (createSandboxBody{}).serviceRequest(); !reflect.DeepEqual(got, service.CreateRequest{}) {
		t.Fatalf("empty request should leave defaults to the service, got %+v", got)
	}
}
