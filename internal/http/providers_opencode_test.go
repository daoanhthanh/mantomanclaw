package http

// Coverage for OpenCode Go / Zen provider types at the HTTP layer:
// fixed api_base enforcement on create/update, in-memory registration, and
// model-listing headers/base resolution.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/nextlevelbuilder/goclaw/internal/providers"
	"github.com/nextlevelbuilder/goclaw/internal/store"
)

func opencodeCreateBody(providerType, apiBase string) string {
	b, _ := json.Marshal(map[string]any{
		"name":          "oc-" + strings.ReplaceAll(providerType, "_", "-"),
		"provider_type": providerType,
		"api_base":      apiBase,
		"api_key":       "sk-oc",
		"enabled":       true,
	})
	return string(b)
}

func postProvider(t *testing.T, mux *http.ServeMux, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/providers", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

func TestProvidersHandlerCreateOpenCodeGoDefaultsAPIBase(t *testing.T) {
	token := setupProvidersAdminToken(t)
	providerStore := newMockProviderStore()
	handler := NewProvidersHandler(providerStore, newMockSecretsStore(), nil, "")
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	// Empty api_base takes the package default.
	w := postProvider(t, mux, token, opencodeCreateBody(store.ProviderOpenCodeGo, ""))
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201, body=%s", w.Code, w.Body.String())
	}
	stored := providerStore.providers["oc-opencode-go"]
	if stored == nil {
		t.Fatal("provider not stored")
	}
	if stored.APIBase != store.OpenCodeGoDefaultAPIBase {
		t.Errorf("api_base = %q, want %q", stored.APIBase, store.OpenCodeGoDefaultAPIBase)
	}
}

func TestProvidersHandlerCreateOpenCodeZenDefaultsAPIBase(t *testing.T) {
	token := setupProvidersAdminToken(t)
	providerStore := newMockProviderStore()
	handler := NewProvidersHandler(providerStore, newMockSecretsStore(), nil, "")
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	w := postProvider(t, mux, token, opencodeCreateBody(store.ProviderOpenCodeZen, ""))
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201, body=%s", w.Code, w.Body.String())
	}
	stored := providerStore.providers["oc-opencode-zen"]
	if stored.APIBase != store.OpenCodeZenDefaultAPIBase {
		t.Errorf("api_base = %q, want %q", stored.APIBase, store.OpenCodeZenDefaultAPIBase)
	}
}

func TestProvidersHandlerCreateOpenCodeRejectsForeignAPIBase(t *testing.T) {
	token := setupProvidersAdminToken(t)
	providerStore := newMockProviderStore()
	handler := NewProvidersHandler(providerStore, newMockSecretsStore(), nil, "")
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	cases := []struct {
		name    string
		typ     string
		apiBase string
	}{
		{"go rejects zen base", store.ProviderOpenCodeGo, store.OpenCodeZenDefaultAPIBase},
		{"zen rejects go base", store.ProviderOpenCodeZen, store.OpenCodeGoDefaultAPIBase},
		{"go rejects arbitrary", store.ProviderOpenCodeGo, "https://evil.example.com/v1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := opencodeCreateBody(tc.typ, tc.apiBase)
			// make name unique per subtest
			body = strings.Replace(body, `"name":"oc-`+strings.ReplaceAll(tc.typ, "_", "-")+`"`, `"name":"oc-`+tc.typ+`-`+strings.ReplaceAll(tc.apiBase, "/", "_")+`"`, 1)
			w := postProvider(t, mux, token, body)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400, body=%s", w.Code, w.Body.String())
			}
		})
	}
	if len(providerStore.providers) != 0 {
		t.Fatalf("store mutated on rejected creates: %#v", providerStore.providers)
	}
}

func TestProvidersHandlerCreateOpenCodeAcceptsMatchingAPIBase(t *testing.T) {
	token := setupProvidersAdminToken(t)
	providerStore := newMockProviderStore()
	handler := NewProvidersHandler(providerStore, newMockSecretsStore(), nil, "")
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	// Matching base with a trailing slash is accepted and canonicalized.
	w := postProvider(t, mux, token, opencodeCreateBody(store.ProviderOpenCodeGo, store.OpenCodeGoDefaultAPIBase+"/"))
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201, body=%s", w.Code, w.Body.String())
	}
	stored := providerStore.providers["oc-opencode-go"]
	if stored.APIBase != store.OpenCodeGoDefaultAPIBase {
		t.Errorf("api_base = %q, want canonical %q", stored.APIBase, store.OpenCodeGoDefaultAPIBase)
	}
}

func TestProvidersHandlerUpdateOpenCodeRejectsForeignAPIBase(t *testing.T) {
	token := setupProvidersAdminToken(t)
	providerStore := newMockProviderStore()
	provider := &store.LLMProviderData{
		BaseModel:    store.BaseModel{ID: uuid.New()},
		Name:         "oc-go",
		ProviderType: store.ProviderOpenCodeGo,
		APIBase:      store.OpenCodeGoDefaultAPIBase,
		APIKey:       "sk-oc",
		Enabled:      true,
	}
	if err := providerStore.CreateProvider(context.Background(), provider); err != nil {
		t.Fatalf("CreateProvider: %v", err)
	}

	handler := NewProvidersHandler(providerStore, newMockSecretsStore(), nil, "")
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	// PATCH api_base to the Zen endpoint must be rejected on the merged candidate.
	body, _ := json.Marshal(map[string]any{"api_base": store.OpenCodeZenDefaultAPIBase})
	req := httptest.NewRequest(http.MethodPut, "/v1/providers/"+provider.ID.String(), bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body=%s", w.Code, w.Body.String())
	}
	current, err := providerStore.GetProvider(context.Background(), provider.ID)
	if err != nil {
		t.Fatalf("GetProvider: %v", err)
	}
	if current.APIBase != store.OpenCodeGoDefaultAPIBase {
		t.Errorf("api_base mutated to %q", current.APIBase)
	}
}

func TestProvidersHandlerUpdateTypeSwitchToOpenCodeValidatesBase(t *testing.T) {
	token := setupProvidersAdminToken(t)
	providerStore := newMockProviderStore()
	provider := &store.LLMProviderData{
		BaseModel:    store.BaseModel{ID: uuid.New()},
		Name:         "switch-me",
		ProviderType: store.ProviderOpenAICompat,
		APIBase:      "https://custom.example.com/v1",
		APIKey:       "sk-x",
		Enabled:      true,
	}
	if err := providerStore.CreateProvider(context.Background(), provider); err != nil {
		t.Fatalf("CreateProvider: %v", err)
	}

	handler := NewProvidersHandler(providerStore, newMockSecretsStore(), nil, "")
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	// Switching type to opencode_go while keeping a foreign api_base must fail —
	// the merged candidate is validated, not just the patched fields.
	body, _ := json.Marshal(map[string]any{"provider_type": store.ProviderOpenCodeGo})
	req := httptest.NewRequest(http.MethodPut, "/v1/providers/"+provider.ID.String(), bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body=%s", w.Code, w.Body.String())
	}

	// Switching type AND api_base to the matching fixed base succeeds.
	body2, _ := json.Marshal(map[string]any{
		"provider_type": store.ProviderOpenCodeGo,
		"api_base":      store.OpenCodeGoDefaultAPIBase,
	})
	req2 := httptest.NewRequest(http.MethodPut, "/v1/providers/"+provider.ID.String(), bytes.NewReader(body2))
	req2.Header.Set("Authorization", "Bearer "+token)
	w2 := httptest.NewRecorder()
	mux.ServeHTTP(w2, req2)

	if w2.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", w2.Code, w2.Body.String())
	}
	current, err := providerStore.GetProvider(context.Background(), provider.ID)
	if err != nil {
		t.Fatalf("GetProvider: %v", err)
	}
	if current.ProviderType != store.ProviderOpenCodeGo || current.APIBase != store.OpenCodeGoDefaultAPIBase {
		t.Errorf("stored = type %q base %q", current.ProviderType, current.APIBase)
	}
}

func TestRegisterInMemoryOpenCodePinsFixedBase(t *testing.T) {
	for _, tc := range []struct {
		name     string
		typ      string
		wantBase string
	}{
		{"go", store.ProviderOpenCodeGo, store.OpenCodeGoDefaultAPIBase},
		{"zen", store.ProviderOpenCodeZen, store.OpenCodeZenDefaultAPIBase},
	} {
		t.Run(tc.name, func(t *testing.T) {
			providerStore := newMockProviderStore()
			reg := providers.NewRegistry(nil)
			handler := NewProvidersHandler(providerStore, newMockSecretsStore(), reg, "")

			tenantID := uuid.New()
			p := &store.LLMProviderData{
				BaseModel:    store.BaseModel{ID: uuid.New()},
				TenantID:     tenantID,
				Name:         "oc-" + tc.name,
				ProviderType: tc.typ,
				// Even a drifted/foreign stored base must not reach the runtime:
				// registration pins the fixed package endpoint.
				APIBase: "https://drifted.example.com/v1",
				APIKey:  "sk-oc",
				Enabled: true,
			}
			handler.registerInMemory(p)

			got, err := reg.GetForTenant(tenantID, p.Name)
			if err != nil {
				t.Fatalf("GetForTenant: %v", err)
			}
			abp, ok := got.(interface{ APIBase() string })
			if !ok {
				t.Fatalf("registered provider type = %T", got)
			}
			if abp.APIBase() != tc.wantBase {
				t.Errorf("runtime api base = %q, want fixed %q", abp.APIBase(), tc.wantBase)
			}
		})
	}
}

func TestOpenAIModelsAPIBaseOpenCodeFixed(t *testing.T) {
	// Fixed-endpoint types always resolve to the package default, even when a
	// (validated) api_base is present.
	if got := openAIModelsAPIBase(store.ProviderOpenCodeGo, "https://custom.example.com/v1"); got != store.OpenCodeGoDefaultAPIBase {
		t.Errorf("go base = %q, want %q", got, store.OpenCodeGoDefaultAPIBase)
	}
	if got := openAIModelsAPIBase(store.ProviderOpenCodeZen, ""); got != store.OpenCodeZenDefaultAPIBase {
		t.Errorf("zen base = %q, want %q", got, store.OpenCodeZenDefaultAPIBase)
	}
	// Other types unchanged.
	if got := openAIModelsAPIBase(store.ProviderKimiCoding, ""); got != store.KimiCodingDefaultAPIBase {
		t.Errorf("kimi base = %q", got)
	}
	if got := openAIModelsAPIBase(store.ProviderOpenAICompat, "https://x.example.com/v1"); got != "https://x.example.com/v1" {
		t.Errorf("openai_compat base = %q", got)
	}
}

func TestOpenAIModelsExtraHeadersOpenCode(t *testing.T) {
	goH := openAIModelsExtraHeaders(store.ProviderOpenCodeGo)
	if goH["User-Agent"] != store.OpenCodeUserAgent {
		t.Errorf("go UA = %q", goH["User-Agent"])
	}
	if goH["x-opencode-session"] == "" {
		t.Error("go missing x-opencode-session")
	}
	// Fresh session per call.
	if openAIModelsExtraHeaders(store.ProviderOpenCodeGo)["x-opencode-session"] == goH["x-opencode-session"] {
		t.Error("go session not fresh per call")
	}

	zenH := openAIModelsExtraHeaders(store.ProviderOpenCodeZen)
	if zenH["User-Agent"] != store.OpenCodeUserAgent {
		t.Errorf("zen UA = %q", zenH["User-Agent"])
	}
	if _, ok := zenH["x-opencode-session"]; ok {
		t.Error("zen must not send x-opencode-session")
	}

	if h := openAIModelsExtraHeaders(store.ProviderOpenAICompat); h != nil {
		t.Errorf("openai_compat headers = %v, want nil", h)
	}
}

func TestFetchOpenAIModelsOpenCodeGoSendsHeaders(t *testing.T) {
	var gotUA, gotSession, gotAuth, gotPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotUA = r.Header.Get("User-Agent")
		gotSession = r.Header.Get("x-opencode-session")
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]string{{"id": "kimi-k3"}},
		})
	}))
	t.Cleanup(upstream.Close)

	models, err := fetchOpenAIModels(t.Context(), upstream.URL+"/v1", "sk-oc",
		openAIModelsExtraHeaders(store.ProviderOpenCodeGo))
	if err != nil {
		t.Fatalf("fetchOpenAIModels: %v", err)
	}
	if len(models) != 1 || models[0].ID != "kimi-k3" {
		t.Fatalf("models = %#v", models)
	}
	if gotPath != "/v1/models" {
		t.Errorf("path = %q", gotPath)
	}
	if gotAuth != "Bearer sk-oc" {
		t.Errorf("auth = %q", gotAuth)
	}
	if gotUA != store.OpenCodeUserAgent {
		t.Errorf("UA = %q", gotUA)
	}
	if gotSession == "" {
		t.Error("missing x-opencode-session on /models")
	}
}
