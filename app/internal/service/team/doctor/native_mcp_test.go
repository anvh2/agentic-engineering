package doctor

import (
	"testing"

	doctorapi "github.com/anvh2/agentic-engineering/app/api/team"
)

func TestMergeMCP(t *testing.T) {
	native := []doctorapi.MCPServer{
		{Name: "both", Enabled: "enabled", Connection: "connected", Origin: "native"},
		{Name: "native-only", Enabled: "enabled", Connection: "connected", Origin: "native"},
	}
	declared := []doctorapi.MCPServer{
		declaredMCP("both", "Project", "Local"),
		declaredMCP("both", "User", "Global"),
		declaredMCP("file-only", "User", "Global"),
	}
	merged := mergeMCP(native, declared, func(string) (string, string) { return "Elsewhere", "Unknown" })
	got := map[string]doctorapi.MCPServer{}
	for _, server := range merged {
		got[server.Name] = server
	}
	if len(merged) != 3 {
		t.Fatalf("a native server absorbs every declaration of the same name: %+v", merged)
	}
	if s := got["both"]; s.Source != "Project" || s.Connection != "connected" || s.Origin != "native" {
		t.Errorf("both: %+v", s)
	}
	if s := got["native-only"]; s.Source != "Elsewhere" || s.Scope != "Unknown" {
		t.Errorf("native-only: %+v", s)
	}
	if s := got["file-only"]; s.Origin != "file" || s.Enabled != "unverified" || s.Connection != "unverified" {
		t.Errorf("file-only: %+v", s)
	}
	if merged[0].Name > merged[1].Name || merged[1].Name > merged[2].Name {
		t.Errorf("merged servers must be sorted: %+v", merged)
	}
}
