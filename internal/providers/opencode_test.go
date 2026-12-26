package providers

// Coverage for the OpenCode Go / Zen provider types: fixed OpenAI-compatible
// wire, ManToManAgent User-Agent, and the x-opencode-session header rules
// (stable per conversation, unique per Verify, shared across retries).

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testOpenCodeGoBase  = "https://opencode.ai/inference/go/openai/v1"
	testOpenCodeZenBase = "https://opencode.ai/inference/openai/v1"
)

// openCodeCapture records the headers/path/body seen by the mock upstream.
type openCodeCapture struct {
	mu        sync.Mutex
	paths     []string
	userAgent []string
	sessions  []string
	auth      []string
	models    []string
	calls     int
}

func (c *openCodeCapture) handler(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	c.calls++
	c.paths = append(c.paths, r.URL.Path)
	c.userAgent = append(c.userAgent, r.Header.Get("User-Agent"))
	c.sessions = append(c.sessions, r.Header.Get("x-opencode-session"))
	c.auth = append(c.auth, r.Header.Get("Authorization"))
	var body map[string]any
	isStream := false
	if r.Method == http.MethodPost {
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &body)
		if m, ok := body["model"].(string); ok {
			c.models = append(c.models, m)
		}
		isStream, _ = body["stream"].(bool)
	}
	c.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodGet {
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"kimi-k3","object":"model"}]}`))
		return
	}
	if isStream {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hi\"}}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1}}\n\ndata: [DONE]\n\n"))
		return
	}
	_, _ = w.Write([]byte(`{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
}

func newOpenCodeTestProvider(t *testing.T, providerType, base string, cap *openCodeCapture) *OpenAIProvider {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(cap.handler))
	t.Cleanup(srv.Close)
	p := NewOpenAIProvider("opencode-test", "sk-test", srv.URL+"/v1", "")
	p.WithProviderType(providerType)
	_ = base // base is implicit via providerType; apiBase arg above points at mock
	return p
}

func chatReq(opts map[string]any) ChatRequest {
	return ChatRequest{
		Messages: []Message{{Role: "user", Content: "hi"}},
		Model:    "kimi-k3",
		Options:  opts,
	}
}

func TestOpenCodeGo_ChatSendsSessionAndUserAgent(t *testing.T) {
	cap := &openCodeCapture{}
	p := newOpenCodeTestProvider(t, "opencode_go", testOpenCodeGoBase, cap)

	opts := map[string]any{
		OptTenantID:   "tenant-1",
		OptAgentID:    "agent-1",
		OptSessionKey: "session-abc",
	}
	if _, err := p.Chat(context.Background(), chatReq(opts)); err != nil {
		t.Fatalf("Chat: %v", err)
	}

	cap.mu.Lock()
	defer cap.mu.Unlock()
	if cap.calls != 1 {
		t.Fatalf("calls = %d, want 1", cap.calls)
	}
	if cap.paths[0] != "/v1/chat/completions" {
		t.Errorf("path = %q, want /v1/chat/completions", cap.paths[0])
	}
	if cap.auth[0] != "Bearer sk-test" {
		t.Errorf("Authorization = %q, want Bearer sk-test", cap.auth[0])
	}
	if !strings.HasPrefix(cap.userAgent[0], "mantomanagent") {
		t.Errorf("User-Agent = %q, want mantomanagent…", cap.userAgent[0])
	}
	sess := cap.sessions[0]
	if sess == "" || !strings.HasPrefix(sess, "ocs_") {
		t.Fatalf("x-opencode-session = %q, want ocs_…", sess)
	}
	if strings.Contains(sess, "tenant-1") || strings.Contains(sess, "session-abc") {
		t.Errorf("session ID leaks raw identifiers: %q", sess)
	}
	if cap.models[0] != "kimi-k3" {
		t.Errorf("model = %q, want kimi-k3 (raw ID, no prefix)", cap.models[0])
	}
}

func TestOpenCodeGo_SessionStableAcrossCallsAndRetries(t *testing.T) {
	cap := &openCodeCapture{}
	p := newOpenCodeTestProvider(t, "opencode_go", testOpenCodeGoBase, cap)
	opts := map[string]any{
		OptTenantID:   "tenant-1",
		OptAgentID:    "agent-1",
		OptSessionKey: "session-abc",
	}

	for i := range 2 {
		if _, err := p.Chat(context.Background(), chatReq(opts)); err != nil {
			t.Fatalf("Chat %d: %v", i, err)
		}
	}
	cap.mu.Lock()
	defer cap.mu.Unlock()
	if cap.sessions[0] == "" || cap.sessions[0] != cap.sessions[1] {
		t.Errorf("session IDs differ across same-conversation calls: %q vs %q", cap.sessions[0], cap.sessions[1])
	}
}

func TestOpenCodeGo_SessionDiffersAcrossTenantAgentSession(t *testing.T) {
	cap := &openCodeCapture{}
	p := newOpenCodeTestProvider(t, "opencode_go", testOpenCodeGoBase, cap)
	base := map[string]any{OptSessionKey: "s1"}

	variants := []map[string]any{
		{OptTenantID: "t1", OptAgentID: "a1", OptSessionKey: "s1"},
		{OptTenantID: "t2", OptAgentID: "a1", OptSessionKey: "s1"}, // different tenant
		{OptTenantID: "t1", OptAgentID: "a2", OptSessionKey: "s1"}, // different agent
		{OptTenantID: "t1", OptAgentID: "a1", OptSessionKey: "s2"}, // different conversation
		base, // no tenant/agent
	}
	for i, opts := range variants {
		if _, err := p.Chat(context.Background(), chatReq(opts)); err != nil {
			t.Fatalf("Chat %d: %v", i, err)
		}
	}
	cap.mu.Lock()
	defer cap.mu.Unlock()
	seen := map[string]int{}
	for i, s := range cap.sessions {
		if s == "" {
			t.Fatalf("call %d sent empty session", i)
		}
		seen[s]++
	}
	// The last variant (no tenant/agent, only session key) still derives a
	// stable ID from the session key; all five must be distinct from each other
	// except identical inputs — all inputs differ, so all IDs must differ.
	for s, n := range seen {
		if n > 1 {
			t.Errorf("session %q reused across %d distinct conversations", s, n)
		}
	}
}

func TestOpenCodeGo_NoConversationIdentityGetsUniquePerCall(t *testing.T) {
	cap := &openCodeCapture{}
	p := newOpenCodeTestProvider(t, "opencode_go", testOpenCodeGoBase, cap)

	// No session key, no explicit ID → each Chat call is its own logical
	// session, but retries inside one call share it.
	for i := range 2 {
		if _, err := p.Chat(context.Background(), chatReq(nil)); err != nil {
			t.Fatalf("Chat %d: %v", i, err)
		}
	}
	cap.mu.Lock()
	defer cap.mu.Unlock()
	if cap.sessions[0] == "" || cap.sessions[1] == "" {
		t.Fatal("empty session IDs")
	}
	if cap.sessions[0] == cap.sessions[1] {
		t.Errorf("two independent calls shared session %q", cap.sessions[0])
	}
}

func TestOpenCodeGo_ExplicitSessionIDOptionWins(t *testing.T) {
	cap := &openCodeCapture{}
	p := newOpenCodeTestProvider(t, "opencode_go", testOpenCodeGoBase, cap)

	opts := map[string]any{
		OptSessionKey:        "ignored",
		OptOpenCodeSessionID: "ocs_verify_unique_123",
	}
	if _, err := p.Chat(context.Background(), chatReq(opts)); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	cap.mu.Lock()
	defer cap.mu.Unlock()
	if cap.sessions[0] != "ocs_verify_unique_123" {
		t.Errorf("session = %q, want explicit override", cap.sessions[0])
	}
}

func TestOpenCodeGo_TwoVerifiesGetDifferentSessions(t *testing.T) {
	// Mirrors provider_verify.go: each Verify injects a fresh
	// OptOpenCodeSessionID, so two verifies never share a session.
	cap := &openCodeCapture{}
	p := newOpenCodeTestProvider(t, "opencode_go", testOpenCodeGoBase, cap)

	for i := range 2 {
		opts := map[string]any{
			"max_tokens":         50,
			OptOpenCodeSessionID: NewOpenCodeSessionIDForListing(),
		}
		if _, err := p.Chat(context.Background(), chatReq(opts)); err != nil {
			t.Fatalf("verify %d: %v", i, err)
		}
	}
	cap.mu.Lock()
	defer cap.mu.Unlock()
	if cap.sessions[0] == cap.sessions[1] {
		t.Errorf("two verify calls shared session %q", cap.sessions[0])
	}
}

func TestOpenCodeGo_SessionSurvivesRetry(t *testing.T) {
	var mu sync.Mutex
	var sessions []string
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		attempts++
		sessions = append(sessions, r.Header.Get("x-opencode-session"))
		mu.Unlock()
		if attempts == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()

	p := NewOpenAIProvider("opencode-test", "sk-test", srv.URL+"/v1", "")
	p.WithProviderType("opencode_go")
	p.retryConfig = RetryConfig{Attempts: 2, MinDelay: time.Millisecond, MaxDelay: time.Millisecond}

	opts := map[string]any{OptSessionKey: "conv-1"}
	if _, err := p.Chat(context.Background(), chatReq(opts)); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
	if sessions[0] == "" || sessions[0] != sessions[1] {
		t.Errorf("retry changed session: %q vs %q", sessions[0], sessions[1])
	}
}

func TestOpenCodeGo_ChatStreamSendsSameHeaders(t *testing.T) {
	cap := &openCodeCapture{}
	p := newOpenCodeTestProvider(t, "opencode_go", testOpenCodeGoBase, cap)
	opts := map[string]any{OptSessionKey: "conv-stream"}

	var chunks int
	if _, err := p.ChatStream(context.Background(), chatReq(opts), func(StreamChunk) { chunks++ }); err != nil {
		t.Fatalf("ChatStream: %v", err)
	}
	cap.mu.Lock()
	defer cap.mu.Unlock()
	if cap.calls != 1 {
		t.Fatalf("calls = %d, want 1", cap.calls)
	}
	if cap.sessions[0] == "" || !strings.HasPrefix(cap.userAgent[0], "mantomanagent") {
		t.Errorf("stream headers wrong: UA=%q session=%q", cap.userAgent[0], cap.sessions[0])
	}
}

func TestOpenCodeZen_SendsUserAgentNoSession(t *testing.T) {
	cap := &openCodeCapture{}
	p := newOpenCodeTestProvider(t, "opencode_zen", testOpenCodeZenBase, cap)

	if _, err := p.Chat(context.Background(), chatReq(map[string]any{OptSessionKey: "conv-1"})); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	cap.mu.Lock()
	defer cap.mu.Unlock()
	if cap.sessions[0] != "" {
		t.Errorf("zen sent x-opencode-session = %q, want none", cap.sessions[0])
	}
	if !strings.HasPrefix(cap.userAgent[0], "mantomanagent") {
		t.Errorf("zen User-Agent = %q, want mantomanagent…", cap.userAgent[0])
	}
	if cap.auth[0] != "Bearer sk-test" {
		t.Errorf("Authorization = %q", cap.auth[0])
	}
}

func TestOpenCode_AdapterToRequestMirrorsHeaders(t *testing.T) {
	p := NewOpenAIProvider("opencode-test", "sk-test", "https://opencode.ai/inference/go/openai/v1", "")
	p.WithProviderType("opencode_go")
	a := &OpenAIAdapter{provider: p}

	opts := map[string]any{
		OptTenantID:   "t1",
		OptAgentID:    "a1",
		OptSessionKey: "conv-9",
	}
	_, headers, err := a.ToRequest(chatReq(opts))
	if err != nil {
		t.Fatalf("ToRequest: %v", err)
	}
	if got := headers.Get("User-Agent"); !strings.HasPrefix(got, "mantomanagent") {
		t.Errorf("adapter User-Agent = %q", got)
	}
	sess := headers.Get("x-opencode-session")
	if sess == "" {
		t.Fatal("adapter missing x-opencode-session")
	}

	// Same conversation → same session ID through the adapter path.
	_, headers2, err := a.ToRequest(chatReq(opts))
	if err != nil {
		t.Fatalf("ToRequest 2: %v", err)
	}
	if headers2.Get("x-opencode-session") != sess {
		t.Errorf("adapter session not stable: %q vs %q", sess, headers2.Get("x-opencode-session"))
	}
}

func TestOpenCodeZen_AdapterNoSession(t *testing.T) {
	p := NewOpenAIProvider("opencode-test", "sk-test", "https://opencode.ai/inference/openai/v1", "")
	p.WithProviderType("opencode_zen")
	a := &OpenAIAdapter{provider: p}

	_, headers, err := a.ToRequest(chatReq(map[string]any{OptSessionKey: "c"}))
	if err != nil {
		t.Fatalf("ToRequest: %v", err)
	}
	if headers.Get("x-opencode-session") != "" {
		t.Errorf("zen adapter sent session header")
	}
	if got := headers.Get("User-Agent"); !strings.HasPrefix(got, "mantomanagent") {
		t.Errorf("zen adapter User-Agent = %q", got)
	}
}

func TestOpenCode_NewOpenAIAdapterReadsProviderType(t *testing.T) {
	adapter, err := NewOpenAIAdapter(ProviderConfig{
		Name:      "oc",
		APIKey:    "sk",
		BaseURL:   "https://opencode.ai/inference/go/openai/v1",
		ExtraOpts: map[string]any{"provider_type": "opencode_go"},
	})
	if err != nil {
		t.Fatalf("NewOpenAIAdapter: %v", err)
	}
	oa, ok := adapter.(*OpenAIAdapter)
	if !ok {
		t.Fatalf("adapter type = %T", adapter)
	}
	if oa.provider.providerType != "opencode_go" {
		t.Errorf("providerType = %q", oa.provider.providerType)
	}
	_, headers, err := oa.ToRequest(chatReq(map[string]any{OptSessionKey: "c"}))
	if err != nil {
		t.Fatalf("ToRequest: %v", err)
	}
	if headers.Get("x-opencode-session") == "" {
		t.Error("adapter via ProviderConfig missing session header")
	}
}

func TestNonOpenCode_NoDynamicHeaders(t *testing.T) {
	p := NewOpenAIProvider("plain", "sk", "https://api.openai.com/v1", "")
	if h := p.dynamicRequestHeaders(chatReq(map[string]any{OptSessionKey: "c"})); h != nil {
		t.Errorf("plain provider got dynamic headers: %v", h)
	}
}
