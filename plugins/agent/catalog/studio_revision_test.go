package agentcatalog_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcatalog "github.com/cocofhu/grasp/plugins/agent/catalog"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/httpapi"
)

func TestStudioRejectsStaleSaves(t *testing.T) {
	agents, err := agentcatalog.Open(databasetest.TemporarySQLite(t), agentcatalog.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agents.Close(t.Context()) }()
	if err := agents.Save(agentapi.Agent{Name: "editor", AcpBackend: clicatalog.BackendCodex}); err != nil {
		t.Fatal(err)
	}
	h := httpapi.Handlers{Catalog: agents, Transport: httpapi.Transport{
		Username: func(*gin.Context) string { return "studio" },
		WriteError: func(c *gin.Context, err error) {
			var failure *apperr.Error
			if !errors.As(err, &failure) {
				t.Fatal(err)
			}
			c.AbortWithStatus(failure.Status)
		},
		WriteErrorStatus: func(c *gin.Context, status int, err error) { t.Fatalf("status %d: %v", status, err) },
	}}
	router := gin.New()
	router.GET("/agents", h.ListAgents)
	router.GET("/agents/:name", h.GetAgent)
	router.PUT("/agents/:name", h.SaveAgent)
	type response struct {
		agentapi.Agent
		Revision string `json:"revision,omitempty"`
	}
	request := func(method, path string, body, dst any, want int) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewReader(data)))
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d", method, path, w.Code, want)
		}
		if dst != nil {
			if err := json.Unmarshal(w.Body.Bytes(), dst); err != nil {
				t.Fatal(err)
			}
		}
	}
	const path = "/agents/editor"
	var list []response
	request("GET", "/agents", nil, &list, 200)
	var stale response
	request("GET", path, nil, &stale, 200)
	if stale.Revision == "" || list[0].Revision != stale.Revision {
		t.Fatal("list and detail must return the same revision")
	}
	editor := list[0]
	editor.MCP = []agentapi.MCPServer{{Name: "logs", URL: "https://logs.example.test/mcp"}}
	var saved response
	request("PUT", path, editor, &saved, 200)
	if saved.Revision == "" || saved.Revision == stale.Revision {
		t.Fatal("MCP-only edits must advance the revision")
	}
	stale.Icon = &agentapi.AgentIcon{IconID: "book", Color: "blue"}
	request("PUT", path, stale, nil, 409)
	var fresh response
	request("GET", path, nil, &fresh, 200)
	if fresh.Revision != saved.Revision || len(fresh.MCP) != 1 || fresh.MCP[0].Name != "logs" || fresh.Icon != nil {
		t.Fatal("stale icon update overwrote a newer MCP list")
	}
	fresh.Files = []agentapi.AgentFile{{Path: "AGENTS.md", Content: "updated"}}
	request("PUT", path, fresh, &saved, 200)
	request("PUT", path, fresh, nil, 409)
	fresh.Revision = saved.Revision
	fresh.Icon = stale.Icon
	request("PUT", path, fresh, &saved, 200)
	if err := agents.Delete("editor"); err != nil {
		t.Fatal(err)
	}
	fresh.Revision = saved.Revision
	request("PUT", path, fresh, nil, 409)
	if agents.Exists("editor") {
		t.Fatal("stale save recreated a deleted agent")
	}
}
