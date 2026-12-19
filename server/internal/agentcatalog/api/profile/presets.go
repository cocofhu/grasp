package profile

import (
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// Built-in MCP preset ids. The MCP tab offers each preset as a quick-add
// entry. Onboarding reads the same definitions.
const (
	MCPPresetGraspTool = "grasp-tool"
	MCPPresetBrowser   = "browser"
	MCPPresetDesktop   = "desktop"
	MCPPresetBlender   = "blender"
)

// GraspDesktopBin is where the runtime bundle installs grasp-desktop inside a
// sandbox.
const GraspDesktopBin = sandbox.GraspDesktopBin

// BlenderMCPPort is the Blender MCP add-on port inside the desktop image
// (reserved desktop range 6090–6099).
const BlenderMCPPort = "6092"

// MCPPresets returns fresh copies of every built-in MCP template.
func MCPPresets() []agentapi.MCPPreset {
	return []agentapi.MCPPreset{
		{
			ID: MCPPresetGraspTool,
			Server: agentapi.MCPServer{
				Name:    sandbox.GraspToolMCP,
				URL:     "${GRASP_ARTIFACT_URL}",
				Headers: map[string]string{"Authorization": "Bearer ${GRASP_ARTIFACT_TOKEN}"},
			},
		},
		{
			ID: MCPPresetBrowser,
			Server: agentapi.MCPServer{
				Name:    "chrome-devtools",
				Command: "chrome-devtools-mcp",
				Args:    []string{"--browser-url=http://127.0.0.1:9222"},
			},
		},
		{
			ID:              MCPPresetDesktop,
			RequiresDesktop: true,
			Server: agentapi.MCPServer{
				Name:    "desktop",
				Command: GraspDesktopBin,
				Args:    []string{"mcp"},
			},
		},
		{
			ID:              MCPPresetBlender,
			RequiresDesktop: true,
			Server: agentapi.MCPServer{
				Name:    "blender",
				Command: "/usr/local/bin/blender-mcp",
				Env:     map[string]string{"BLENDER_MCP_HOST": "127.0.0.1", "BLENDER_MCP_PORT": BlenderMCPPort},
			},
		},
	}
}

// MCPPresetServer returns the server of the preset with this id.
func MCPPresetServer(id string) (agentapi.MCPServer, bool) {
	for _, p := range MCPPresets() {
		if p.ID == id {
			return p.Server, true
		}
	}
	return agentapi.MCPServer{}, false
}
