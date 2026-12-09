package agent

import (
	"log/slog"

	"github.com/nextlevelbuilder/goclaw/internal/providers"
)

// dmPeerKind is the PeerKind channels stamp on private (1:1) conversations.
// Runs without a channel peer (ws, http, mcp, heartbeat) leave PeerKind empty
// and are therefore never treated as DM.
const dmPeerKind = "direct"

// dmToolsRestricted reports whether DM tool restrictions apply to this run.
func (l *Loop) dmToolsRestricted(peerKind string) bool {
	return l.dmReadOnly && peerKind == dmPeerKind
}

// toolNameSet builds a lookup set; nil for an empty list.
func toolNameSet(names []string) map[string]bool {
	if len(names) == 0 {
		return nil
	}
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	return set
}

// dmToolBlocked reports whether name may NOT run in a restricted DM.
//
// Fail-closed: only tools explicitly marked read-only are allowed (plus the
// operator's dm_allowed_tools). Everything else is blocked, including async
// tools (spawn, delegate) that could otherwise start a mutating sub-run, and
// MCP tools, whose metadata is inferred as mutating unless registered.
// Aliases are resolved first so a read-only-looking alias cannot reach a
// mutating tool.
func (l *Loop) dmToolBlocked(name string) bool {
	canonical := l.canonicalToolName(name)
	if l.dmAllowedTools[canonical] || l.dmAllowedTools[name] {
		return false
	}
	if l.registry == nil {
		return true
	}
	meta := l.registry.GetMetadata(canonical)
	return !(meta.IsReadOnly() && !meta.IsMutating())
}

// dmDenial returns a non-empty reason when a tool call must be refused because
// the run is a restricted DM. rawName is the name the model emitted.
func (l *Loop) dmDenial(peerKind, sessionKey, rawName string) string {
	if !l.dmToolsRestricted(peerKind) {
		return ""
	}
	name := l.resolveToolCallName(rawName)
	if !l.dmToolBlocked(name) {
		return ""
	}
	slog.Warn("security.dm_tool_blocked", "agent", l.id, "tool", name, "session", sessionKey)
	return "tool blocked: " + name + " can only be used from a group chat or channel, not in a direct message. Tell the user to repeat this request in the shared group chat."
}

// filterDMToolDefs removes DM-blocked tools from the definitions sent to the
// model and from the per-iteration allowlist. This is the visibility layer;
// dmDenial in makeAuthorizeToolCall is the enforcement layer.
func (l *Loop) filterDMToolDefs(peerKind string, defs []providers.ToolDefinition, allowed map[string]bool) []providers.ToolDefinition {
	if !l.dmToolsRestricted(peerKind) {
		return defs
	}
	out := defs[:0:0]
	for _, td := range defs {
		if td.Function != nil && l.dmToolBlocked(td.Function.Name) {
			delete(allowed, td.Function.Name) // no-op on a nil map
			continue
		}
		out = append(out, td)
	}
	return out
}
