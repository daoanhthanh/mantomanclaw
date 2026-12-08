package cmd

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/nextlevelbuilder/goclaw/internal/config"
	"github.com/nextlevelbuilder/goclaw/internal/store"
	"github.com/nextlevelbuilder/goclaw/internal/store/pg"
)

// registerDiagramOpts carries all parameters for registering a published
// diagram into the Knowledge Vault.
type registerDiagramOpts struct {
	srcPath    string // absolute path to the source HTML file (for content hash)
	vaultPath  string // vault-relative path, e.g. "diagrams/default/foo-20261202.html"
	urlPath    string // gateway URL path, e.g. "/s/diagrams/default/foo-20261202.html"
	project    string // project subfolder label
	title      string // human-readable diagram title
	tenantSlug string // tenant slug override (empty = auto-detect)
	teamID     string // team UUID (empty = shared scope)
}

// registerDiagramInVault upserts a vault_documents row for the published HTML
// so agents can find and retrieve diagrams via vault_search. The function is
// best-effort: it logs a warning and returns nil when the PG DSN is absent or
// the DB is unreachable, so the publish step is never rolled back.
//
// Embedding is left NULL; BackfillVaultEmbeddings at gateway startup (or POST
// /v1/vault/rescan) picks up rows with embedding IS NULL and fills them in.
func registerDiagramInVault(ctx context.Context, cfg *config.Config, opts registerDiagramOpts) error {
	dsn := cfg.Database.PostgresDSN
	if dsn == "" {
		slog.Debug("route.vault_register: no DSN, skipping")
		return nil
	}

	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("ping db: %w", err)
	}

	tenantStore := pg.NewPGTenantStore(db)
	tenantID, err := resolveTenantID(ctx, tenantStore, opts.tenantSlug)
	if err != nil {
		return fmt.Errorf("resolve tenant: %w", err)
	}

	hash, err := fileSHA256(opts.srcPath)
	if err != nil {
		return fmt.Errorf("hash source file: %w", err)
	}

	// Build a concise summary so the enrich worker skips LLM summarization
	// (it only runs LLM when summary is empty) and BackfillVaultEmbeddings
	// handles the embedding at next gateway startup.
	summary := buildDiagramSummary(opts.title, opts.project)

	var teamIDPtr *string
	scope := "shared"
	if opts.teamID != "" {
		t := opts.teamID
		teamIDPtr = &t
		scope = "team"
	}

	doc := &store.VaultDocument{
		TenantID:    tenantID,
		TeamID:      teamIDPtr,
		Scope:       scope,
		Path:        opts.vaultPath,
		Title:       opts.title,
		DocType:     "diagram",
		ContentHash: hash,
		Summary:     summary,
		Metadata: map[string]any{
			"url":          opts.urlPath,
			"diagram_type": "archify",
			"project":      opts.project,
		},
	}

	vaultStore := pg.NewPGVaultStore(db)
	if err := vaultStore.UpsertDocument(ctx, doc); err != nil {
		return fmt.Errorf("vault upsert: %w", err)
	}
	slog.Info("route.vault_register: diagram registered",
		"path", opts.vaultPath,
		"scope", scope,
		"tenant", tenantID,
	)
	return nil
}

// resolveTenantID returns the tenant UUID to use for vault registration.
// If slug is provided, it looks up that tenant. Otherwise it uses the single
// tenant when there is only one, or falls back to store.MasterTenantID.
func resolveTenantID(ctx context.Context, tenantStore *pg.PGTenantStore, slug string) (string, error) {
	if slug != "" {
		t, err := tenantStore.GetTenantBySlug(ctx, slug)
		if err != nil {
			return "", fmt.Errorf("get tenant %q: %w", slug, err)
		}
		return t.ID.String(), nil
	}

	tenants, err := tenantStore.ListTenants(ctx)
	if err != nil {
		return "", fmt.Errorf("list tenants: %w", err)
	}
	if len(tenants) == 1 {
		return tenants[0].ID.String(), nil
	}
	// Multiple tenants: use the master tenant as a safe default.
	return store.MasterTenantID.String(), nil
}

// buildDiagramSummary returns a short, human-readable summary for a diagram.
// A non-empty summary prevents the enrich worker from running LLM summarization
// on the raw HTML file content.
func buildDiagramSummary(title, project string) string {
	title = strings.TrimSpace(title)
	project = strings.TrimSpace(project)
	if project == "" || project == "default" {
		return fmt.Sprintf("Architecture diagram: %s.", title)
	}
	return fmt.Sprintf("Architecture diagram: %s. Project: %s.", title, project)
}

// fileSHA256 returns the hex-encoded SHA-256 digest of the named file.
func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
