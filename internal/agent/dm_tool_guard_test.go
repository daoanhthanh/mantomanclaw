package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/nextlevelbuilder/goclaw/internal/config"
	"github.com/nextlevelbuilder/goclaw/internal/pipeline"
	"github.com/nextlevelbuilder/goclaw/internal/providers"
	"github.com/nextlevelbuilder/goclaw/internal/store"
	"github.com/nextlevelbuilder/goclaw/internal/tools"
)

func dmTestRegistry() *tools.Registry {
	reg := tools.NewRegistry()
	reg.RegisterWithMetadata(metadataTestTool{name: "read_file"}, tools.ToolMetadata{Capabilities: []tools.ToolCapability{tools.CapReadOnly}})
	reg.RegisterWithMetadata(metadataTestTool{name: "write_file"}, tools.ToolMetadata{Capabilities: []tools.ToolCapability{tools.CapMutating}})
	reg.RegisterWithMetadata(metadataTestTool{name: "spawn"}, tools.ToolMetadata{Capabilities: []tools.ToolCapability{tools.CapAsync}})
	// MCP tool with no explicit metadata: inferMetadata marks it mutating.
	reg.Register(metadataTestTool{name: "mcp_deploy__server_tool"})
	reg.RegisterAlias("view", "read_file")
	reg.RegisterAlias("save", "write_file")
	return reg
}

func dmTestLoop(readOnly bool, allow ...string) *Loop {
	reg := dmTestRegistry()
	return &Loop{
		registry:       reg,
		tools:          reg,
		dmReadOnly:     readOnly,
		dmAllowedTools: toolNameSet(allow),
	}
}

func authorize(l *Loop, peerKind, tool string) bool {
	state := &pipeline.RunState{Input: &pipeline.RunInput{PeerKind: peerKind, SessionKey: "s"}}
	ok, _ := l.makeAuthorizeToolCall()(context.Background(), state, providers.ToolCall{Name: tool})
	return ok
}

func TestDMGuard_AuthorizeBlocksNonReadOnlyInDM(t *testing.T) {
	l := dmTestLoop(true)
	tests := []struct {
		tool string
		want bool
	}{
		{"read_file", true},
		{"view", true}, // alias of read-only tool
		{"write_file", false},
		{"save", false}, // alias of mutating tool
		{"spawn", false},
		{"mcp_deploy__server_tool", false},
		{"never_registered", false}, // unknown: fail closed
	}
	for _, tt := range tests {
		if got := authorize(l, "direct", tt.tool); got != tt.want {
			t.Errorf("DM %s: got %v, want %v", tt.tool, got, tt.want)
		}
	}
}

func TestDMGuard_GroupAndNonChatRunsUnaffected(t *testing.T) {
	l := dmTestLoop(true)
	for _, pk := range []string{"group", ""} { // "" = ws/http/mcp/heartbeat
		for _, tool := range []string{"write_file", "mcp_deploy__server_tool", "spawn"} {
			if !authorize(l, pk, tool) {
				t.Errorf("peerKind %q must not restrict %s", pk, tool)
			}
		}
	}
}

func TestDMGuard_DisabledByDefault(t *testing.T) {
	l := dmTestLoop(false)
	if !authorize(l, "direct", "write_file") {
		t.Fatal("guard must be off unless dm_read_only is set")
	}
}

func TestDMGuard_AllowlistPermitsNamedToolOnly(t *testing.T) {
	l := dmTestLoop(true, "mcp_deploy__server_tool")
	if !authorize(l, "direct", "mcp_deploy__server_tool") {
		t.Error("explicitly allowed tool must pass")
	}
	if authorize(l, "direct", "write_file") {
		t.Error("allowlist must not widen to other tools")
	}
}

func TestDMGuard_StripsToolCallPrefixBeforeCheck(t *testing.T) {
	l := dmTestLoop(true)
	l.agentToolPolicy = &config.ToolPolicySpec{ToolCallPrefix: "proxy_"}
	if authorize(l, "direct", "proxy_write_file") {
		t.Error("prefixed mutating call must be blocked")
	}
	if !authorize(l, "direct", "proxy_read_file") {
		t.Error("prefixed read-only call must pass")
	}
}

func TestDMGuard_BlocksBeforeLazyActivationAllowlist(t *testing.T) {
	// Even if the per-iteration allowlist contains the tool, DM must refuse.
	l := dmTestLoop(true)
	state := &pipeline.RunState{Input: &pipeline.RunInput{PeerKind: "direct"}}
	state.Tool.AllowedTools = map[string]bool{"write_file": true}
	if ok, reason := l.makeAuthorizeToolCall()(context.Background(), state, providers.ToolCall{Name: "write_file"}); ok || reason == "" {
		t.Fatalf("allowlisted mutating tool must still be blocked in DM, ok=%v reason=%q", ok, reason)
	}
}

func TestDMGuard_FilterRemovesDefsAndAllowlist(t *testing.T) {
	l := dmTestLoop(true)
	defs := []providers.ToolDefinition{
		{Function: &providers.ToolFunctionSchema{Name: "read_file"}},
		{Function: &providers.ToolFunctionSchema{Name: "write_file"}},
		{Function: &providers.ToolFunctionSchema{Name: "mcp_deploy__server_tool"}},
	}
	allowed := map[string]bool{"read_file": true, "write_file": true, "mcp_deploy__server_tool": true}

	got := l.filterDMToolDefs("direct", defs, allowed)
	if len(got) != 1 || got[0].Function.Name != "read_file" {
		t.Fatalf("DM defs = %+v, want only read_file", got)
	}
	if allowed["write_file"] || allowed["mcp_deploy__server_tool"] || !allowed["read_file"] {
		t.Fatalf("allowlist not pruned: %v", allowed)
	}

	if all := l.filterDMToolDefs("group", defs, map[string]bool{}); len(all) != 3 {
		t.Fatalf("group run must keep all %d defs, got %d", 3, len(all))
	}
}

func TestParseDMToolGuard(t *testing.T) {
	tests := []struct {
		name      string
		cfg       string
		wantRO    bool
		wantAllow []string
	}{
		{"empty", ``, false, nil},
		{"empty object", `{}`, false, nil},
		{"enabled", `{"dm_read_only":true}`, true, nil},
		{"with allowlist", `{"dm_read_only":true,"dm_allowed_tools":["a","b"]}`, true, []string{"a", "b"}},
		{"explicit off", `{"dm_read_only":false}`, false, nil},
		{"malformed value fails closed", `{"dm_read_only":"yes"}`, true, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ag := &store.AgentData{OtherConfig: json.RawMessage(tt.cfg)}
			ro, allow := ag.ParseDMToolGuard()
			if ro != tt.wantRO || len(allow) != len(tt.wantAllow) {
				t.Fatalf("got (%v,%v), want (%v,%v)", ro, allow, tt.wantRO, tt.wantAllow)
			}
		})
	}
}
