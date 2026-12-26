package main

import (
	"io"
	"sandbox-gateway/internal/cluster"
	"testing"

	"sandbox-gateway/internal/config"
	e2bdriver "sandbox-gateway/internal/driver/e2b"
)

func TestBuildDriverPassesE2BDialect(t *testing.T) {
	if config.E2BDialectTencentAGS != e2bdriver.DialectTencentAGS {
		t.Fatal("config and driver disagree on the tencent-ags dialect name")
	}
	cfg, err := config.DefaultForDriver("e2b")
	if err != nil {
		t.Fatal(err)
	}
	cfg.E2B.Dialect = config.E2BDialectTencentAGS
	cfg.E2B.APIURL = "https://api.ap-guangzhou.tencentags.com"
	cfg.E2B.APIKey = "synthetic-provider-key"
	cfg.E2B.DefaultTemplate = "standard"
	cfg.E2B.Templates = map[string]config.E2BTemplateConfig{"standard": {TemplateID: "sdt-example", CPUCores: 4, MemoryMB: 8192, DiskGi: 19}}
	d, err := buildDriver(cfg, "grasp-installation", &cluster.Cluster{})
	if err != nil {
		t.Fatalf("tencent-ags E2B driver was not constructed: %v", err)
	}
	if closer, ok := d.(io.Closer); ok {
		_ = closer.Close()
	}
	cfg.E2B.Dialect = "unknown"
	if _, err = buildDriver(cfg, "grasp-installation", &cluster.Cluster{}); err == nil {
		t.Fatal("unknown dialect reached a running driver")
	}
}
