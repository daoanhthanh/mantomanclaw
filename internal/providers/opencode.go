package providers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
)

// OpenCode provider type values. Kept as literals because internal/providers
// cannot import internal/store (store already imports providers).
const (
	providerTypeOpenCodeGo  = "opencode_go"
	providerTypeOpenCodeZen = "opencode_zen"
)

// OpenCode session/identification headers.
const (
	// OptOpenCodeSessionID carries a precomputed x-opencode-session value for a
	// single logical request. Internal metadata only — never serialized into the
	// request body. Verify sets a fresh unique value per call; the agent loop
	// leaves it unset so the ID is derived from tenant+agent+session key.
	OptOpenCodeSessionID = "opencode_session_id"

	openCodeSessionHeader = "x-opencode-session"
	openCodeUserAgentHdr  = "User-Agent"
)

// openCodeUserAgentValue returns the ManToManAgent-identifying User-Agent sent
// to OpenCode inference endpoints. Matches the gateway-wide "mantomanagent"
// convention used by the Mattermost channel and update checker.
func openCodeUserAgentValue() string {
	return "mantomanagent"
}

// isOpenCodeProviderType reports whether the provider type is an OpenCode
// package (Go subscription or Zen pay-as-you-go).
func isOpenCodeProviderType(providerType string) bool {
	return providerType == providerTypeOpenCodeGo || providerType == providerTypeOpenCodeZen
}

// NewOpenCodeSessionIDForListing returns a fresh random session ID for
// out-of-conversation OpenCode calls (e.g. GET /models) that still must carry
// x-opencode-session. Each call gets a distinct ID.
func NewOpenCodeSessionIDForListing() string {
	return newOpenCodeSessionID()
}

// newOpenCodeSessionID returns a random per-call session ID for requests that
// carry no stable conversation identity.
func newOpenCodeSessionID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand failure is effectively unreachable; fall back to a
		// timestamp-free constant would collapse sessions, so panic-free
		// degradation: return a fixed marker (still unique per process run is
		// not guaranteed, but rand.Read never fails on supported platforms).
		return "ocs_fallback"
	}
	return "ocs_" + hex.EncodeToString(b[:])
}

// openCodeSessionID derives the x-opencode-session value for a request.
//
// Priority:
//  1. OptOpenCodeSessionID — explicit per-call ID (Verify uses this so two
//     independent verifies get different sessions).
//  2. Hash of tenant + agent + session key with NUL separators, so distinct
//     tenants/agents/conversations always get distinct IDs and no raw user
//     data leaves the process.
//  3. Empty string when there is no stable conversation identity — the caller
//     substitutes a random per-call ID so retries of one logical call still
//     share it (headers are computed once per Chat/ChatStream invocation).
func openCodeSessionID(req ChatRequest) string {
	if opts := req.Options; opts != nil {
		if v, ok := opts[OptOpenCodeSessionID].(string); ok && v != "" {
			return v
		}
	}
	tenant := extractStringOpt(req.Options, OptTenantID)
	agent := extractStringOpt(req.Options, OptAgentID)
	session := extractStringOpt(req.Options, OptSessionKey)
	if session == "" {
		return ""
	}
	h := sha256.New()
	h.Write([]byte("mantomanagent:opencode-session"))
	h.Write([]byte{0})
	h.Write([]byte(tenant))
	h.Write([]byte{0})
	h.Write([]byte(agent))
	h.Write([]byte{0})
	h.Write([]byte(session))
	return "ocs_" + hex.EncodeToString(h.Sum(nil))[:32]
}

// dynamicRequestHeaders computes per-request headers derived from
// ChatRequest.Options. Applied after the provider's static extraHeaders so
// dynamic values win. Returns nil when the provider type needs none.
//
// OpenCode Go requires x-opencode-session on every request; Zen shares the
// ManToManAgent User-Agent but carries no session dependency. Neither type
// falls back to the other package's endpoint on auth/quota errors.
func (p *OpenAIProvider) dynamicRequestHeaders(req ChatRequest) map[string]string {
	if !isOpenCodeProviderType(p.providerType) {
		return nil
	}
	h := map[string]string{openCodeUserAgentHdr: openCodeUserAgentValue()}
	if p.providerType == providerTypeOpenCodeGo {
		session := openCodeSessionID(req)
		if session == "" {
			// No conversation identity — unique per logical call. The caller
			// computes headers once per Chat/ChatStream, so RetryDo retries and
			// in-stream retries reuse the same value.
			session = newOpenCodeSessionID()
		}
		h[openCodeSessionHeader] = session
	}
	return h
}

// scopedHeadersKey carries per-request dynamic headers on the context so
// doRequest (which has no ChatRequest) can apply them. Set once per
// Chat/ChatStream call; survives RetryDo retries because the same ctx is reused.
type scopedHeadersKey struct{}

func withScopedHeaders(ctx context.Context, h map[string]string) context.Context {
	if len(h) == 0 {
		return ctx
	}
	return context.WithValue(ctx, scopedHeadersKey{}, h)
}

func scopedHeadersFromContext(ctx context.Context) map[string]string {
	h, _ := ctx.Value(scopedHeadersKey{}).(map[string]string)
	return h
}

// applyScopedHeaders sets dynamic per-request headers on an outgoing request.
// Called by doRequest after static extraHeaders so dynamic values take
// precedence.
func applyScopedHeaders(h http.Header, scoped map[string]string) {
	for k, v := range scoped {
		h.Set(k, v)
	}
}
