package cmd

import (
	"testing"

	"github.com/google/uuid"

	"github.com/nextlevelbuilder/goclaw/internal/config"
	"github.com/nextlevelbuilder/goclaw/internal/providers"
	"github.com/nextlevelbuilder/goclaw/internal/store"
)

// TestRegisterProvidersFromDBOpenCode verifies DB-loaded OpenCode providers
// pin the fixed package endpoint (even for a drifted stored api_base), keep an
// empty default model, and register as OpenAI-compatible providers. Wire-level
// header behavior (User-Agent, x-opencode-session) is covered by the
// internal/providers tests since the registered type is *OpenAIProvider.
func TestRegisterProvidersFromDBOpenCode(t *testing.T) {
	tenantID := uuid.New()
	providerStore := gatewayProvidersStoreStub{
		providers: []store.LLMProviderData{
			{
				BaseModel:    store.BaseModel{ID: uuid.New()},
				TenantID:     tenantID,
				Name:         "db-opencode-go",
				ProviderType: store.ProviderOpenCodeGo,
				APIKey:       "go-key",
				Enabled:      true,
			},
			{
				BaseModel:    store.BaseModel{ID: uuid.New()},
				TenantID:     tenantID,
				Name:         "db-opencode-zen",
				ProviderType: store.ProviderOpenCodeZen,
				APIBase:      "https://drifted.example.com/v1", // must be ignored
				APIKey:       "zen-key",
				Enabled:      true,
			},
		},
	}

	registry := providers.NewRegistry(nil)
	registerProvidersFromDB(registry, providerStore, nil, "", "", nil, &config.Config{}, providers.NewInMemoryRegistry())

	for _, tc := range []struct{ name, wantBase string }{
		{"db-opencode-go", store.OpenCodeGoDefaultAPIBase},
		{"db-opencode-zen", store.OpenCodeZenDefaultAPIBase},
	} {
		p, err := registry.GetForTenant(tenantID, tc.name)
		if err != nil {
			t.Fatalf("GetForTenant(%q): %v", tc.name, err)
		}
		op, ok := p.(*providers.OpenAIProvider)
		if !ok {
			t.Fatalf("%s type = %T, want *providers.OpenAIProvider", tc.name, p)
		}
		if op.APIBase() != tc.wantBase {
			t.Errorf("%s APIBase() = %q, want fixed %q", tc.name, op.APIBase(), tc.wantBase)
		}
		if p.DefaultModel() != "" {
			t.Errorf("%s DefaultModel() = %q, want empty", tc.name, p.DefaultModel())
		}
	}
}
