package handlers_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	auditschema "github.com/cocofhu/grasp/plugins/identity/audit/schema"
)

func TestM4AuditTimeWindowPresets(t *testing.T) {
	hn := newHarness(t)
	now := time.Now()
	for _, row := range []struct {
		id  string
		age time.Duration
	}{
		{id: "recent", age: 6 * time.Hour},
		{id: "week", age: 3 * 24 * time.Hour},
		{id: "month", age: 10 * 24 * time.Hour},
		{id: "old", age: 45 * 24 * time.Hour},
	} {
		seedM4HTTPRows(t, hn, &auditschema.AuditEvent{
			ID: row.id, OccurredAt: now.Add(-row.age), Actor: "admin", CallerKind: auditapi.CallerKindMember,
			Action: auditapi.AuditActionInstallationConfig, ResourceType: "installation", ResourceID: row.id,
			Outcome: auditapi.AuditOutcomeOK,
		})
	}

	for _, tc := range []struct {
		name string
		url  string
		want []string
	}{
		{name: "default", want: []string{"recent"}},
		{name: "unknown", url: "?time=unknown", want: []string{"recent"}},
		{name: "day", url: "?time=24h", want: []string{"recent"}},
		{name: "week with whitespace", url: "?time=%207d%20", want: []string{"recent", "week"}},
		{name: "month", url: "?time=30d", want: []string{"month", "recent", "week"}},
		{name: "all", url: "?time=all", want: []string{"month", "old", "recent", "week"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const path = "/api/installation/audit"
			rows := hn.do(http.MethodGet, path+tc.url, nil)
			if rows.Code != http.StatusOK {
				t.Fatalf("list status %d, body %s", rows.Code, rows.Body.String())
			}
			var page struct {
				Items []struct {
					ID string `json:"id"`
				} `json:"items"`
			}
			if err := json.Unmarshal(rows.Body.Bytes(), &page); err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, item := range page.Items {
				ids = append(ids, item.ID)
			}
			slices.Sort(ids)
			if !slices.Equal(ids, tc.want) {
				t.Errorf("list IDs = %v, want %v", ids, tc.want)
			}

			res := hn.do(http.MethodGet, path+"/facets"+tc.url, nil)
			if res.Code != http.StatusOK {
				t.Fatalf("facets status %d, body %s", res.Code, res.Body.String())
			}
			var facets struct {
				Resources []struct {
					ID string `json:"resourceId"`
				} `json:"resources"`
			}
			if err := json.Unmarshal(res.Body.Bytes(), &facets); err != nil {
				t.Fatal(err)
			}
			var resources []string
			for _, resource := range facets.Resources {
				resources = append(resources, resource.ID)
			}
			slices.Sort(resources)
			if !slices.Equal(resources, tc.want) {
				t.Errorf("facets IDs = %v, want %v", resources, tc.want)
			}
		})
	}
}
