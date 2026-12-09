// deploy-mcp: MCP server for git and server operations.
// Supports both stdio and Streamable HTTP (bearer-auth) transports.
// Uses github.com/modelcontextprotocol/go-sdk v1.9.1.
package main

import (
	"context"
	"crypto/subtle"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

// ── project registry ──────────────────────────────────────────────────────────

// Projects maps project names to their absolute repo paths.
// Names are the only way a tool call selects a repo — arbitrary paths are never
// accepted from the caller, preventing path traversal.
type Projects map[string]string

// parseProjectFlag parses "name=/path/to/repo" into (name, absPath, err).
func parseProjectFlag(s string) (string, string, error) {
	idx := strings.IndexByte(s, '=')
	if idx <= 0 {
		return "", "", fmt.Errorf("--project must be name=path, got %q", s)
	}
	name := s[:idx]
	path := s[idx+1:]
	if strings.ContainsAny(name, "/ ") {
		return "", "", fmt.Errorf("project name must not contain '/' or spaces: %q", name)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", "", fmt.Errorf("project %q: invalid path: %w", name, err)
	}
	return name, abs, nil
}

func (p Projects) names() string {
	names := make([]string, 0, len(p))
	for n := range p {
		names = append(names, n)
	}
	return strings.Join(names, ", ")
}

func (p Projects) get(project string) (*Git, error) {
	if project == "" {
		if len(p) == 1 {
			for _, path := range p {
				return newGit(path), nil
			}
		}
		return nil, fmt.Errorf("project is required when multiple projects are configured; available: %s", p.names())
	}
	path, ok := p[project]
	if !ok {
		return nil, fmt.Errorf("unknown project %q; available: %s", project, p.names())
	}
	return newGit(path), nil
}

// ── tool input / output types ─────────────────────────────────────────────────

type GitInput struct {
	// Project selects the target repository. Can be omitted when only one project is configured.
	Project string   `json:"project,omitempty" jsonschema:"Project name (omit when only one project is configured)"`
	Action  string   `json:"action"            jsonschema:"Git operation: status, log, diff, show, branches, fetch, pull, checkout, commit, push"`
	Rev     string   `json:"rev,omitempty"     jsonschema:"Revision or ref (log/diff/show)"`
	Branch  string   `json:"branch,omitempty"  jsonschema:"Branch name (checkout/pull/push)"`
	Remote  string   `json:"remote,omitempty"  jsonschema:"Remote name (fetch/pull/push)"`
	Message string   `json:"message,omitempty" jsonschema:"Commit message"`
	Paths   []string `json:"paths,omitempty"   jsonschema:"Paths to stage for commit (empty = all)"`
	Limit   uint     `json:"limit,omitempty"   jsonschema:"Max commits for log (default 20, max 200)"`
	Staged  bool     `json:"staged,omitempty"  jsonschema:"Diff staged changes instead of worktree"`
}

type ServerInput struct {
	// Project selects the target repository. Can be omitted when only one project is configured.
	Project string `json:"project,omitempty" jsonschema:"Project name (omit when only one project is configured)"`
	Action  string `json:"action"            jsonschema:"Server operation: restart, clear_cache, deploy"`
}

// noOut is the Out type for tools that return only text, not structured data.
type noOut struct{}

// ── helpers ───────────────────────────────────────────────────────────────────

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func errResult(err error) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}
}

// ── tool handlers ─────────────────────────────────────────────────────────────

func gitHandler(projects Projects) func(context.Context, *mcp.CallToolRequest, GitInput) (*mcp.CallToolResult, noOut, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in GitInput) (*mcp.CallToolResult, noOut, error) {
		g, err := projects.get(in.Project)
		if err != nil {
			return errResult(err), noOut{}, nil
		}
		var out string
		switch in.Action {
		case "status":
			out, err = g.Status(ctx)
		case "log":
			out, err = g.Log(ctx, in.Limit, in.Rev)
		case "diff":
			out, err = g.Diff(ctx, in.Staged, in.Rev)
		case "show":
			if in.Rev == "" {
				return errResult(fmt.Errorf("show requires rev")), noOut{}, nil
			}
			out, err = g.Show(ctx, in.Rev)
		case "branches":
			out, err = g.Branches(ctx)
		case "fetch":
			out, err = g.Fetch(ctx, in.Remote)
		case "pull":
			out, err = g.Pull(ctx, in.Remote, in.Branch)
		case "checkout":
			if in.Branch == "" {
				return errResult(fmt.Errorf("checkout requires branch")), noOut{}, nil
			}
			out, err = g.Checkout(ctx, in.Branch)
		case "commit":
			out, err = g.Commit(ctx, in.Message, in.Paths)
		case "push":
			out, err = g.Push(ctx, in.Remote, in.Branch)
		default:
			return errResult(fmt.Errorf("unknown action: %q", in.Action)), noOut{}, nil
		}
		if err != nil {
			return errResult(err), noOut{}, nil
		}
		return textResult(out), noOut{}, nil
	}
}

func serverHandler(projects Projects) func(context.Context, *mcp.CallToolRequest, ServerInput) (*mcp.CallToolResult, noOut, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in ServerInput) (*mcp.CallToolResult, noOut, error) {
		g, err := projects.get(in.Project)
		if err != nil {
			return errResult(err), noOut{}, nil
		}
		repoPath := g.repo
		var out string
		switch in.Action {
		case "restart":
			out, err = RestartProject(ctx, repoPath)
		case "clear_cache":
			out, err = ClearCacheProject(ctx, repoPath)
		case "deploy":
			pulled, pullErr := g.Pull(ctx, "", "")
			if pullErr != nil {
				return errResult(fmt.Errorf("deploy pull: %w", pullErr)), noOut{}, nil
			}
			post, postErr := PostDeployProject(ctx, repoPath)
			if postErr != nil {
				return errResult(fmt.Errorf("deploy post-step (pull succeeded): %w", postErr)), noOut{}, nil
			}
			return textResult(pulled + "\n---\n" + post), noOut{}, nil
		default:
			return errResult(fmt.Errorf("unknown action: %q", in.Action)), noOut{}, nil
		}
		if err != nil {
			return errResult(err), noOut{}, nil
		}
		return textResult(out), noOut{}, nil
	}
}

type ListProjectsInput struct{}

func listProjectsHandler(projects Projects) func(context.Context, *mcp.CallToolRequest, ListProjectsInput) (*mcp.CallToolResult, noOut, error) {
	return func(_ context.Context, _ *mcp.CallToolRequest, _ ListProjectsInput) (*mcp.CallToolResult, noOut, error) {
		var sb strings.Builder
		for name, path := range projects {
			sb.WriteString(name)
			sb.WriteString(" -> ")
			sb.WriteString(path)
			sb.WriteByte('\n')
		}
		return textResult(strings.TrimRight(sb.String(), "\n")), noOut{}, nil
	}
}

// ── server builder ────────────────────────────────────────────────────────────

func buildServer(projects Projects) *mcp.Server {
	projectList := projects.names()
	srv := mcp.NewServer(&mcp.Implementation{Name: "deploy-mcp", Version: "v1.0.0"}, nil)

	mcp.AddTool(srv, &mcp.Tool{
		Name: "git_tool",
		Description: fmt.Sprintf(
			"Git operations on a configured project repository. Available projects: %s. "+
				"Actions: status, log, diff, show, branches, fetch, pull (ff-only), checkout, commit, push.",
			projectList,
		),
	}, gitHandler(projects))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "server_tool",
		Description: fmt.Sprintf(
			"Server operations on a configured project. Available projects: %s. "+
				"Actions: restart (restart app server), clear_cache (flush caches), deploy (git pull --ff-only then post-deploy step).",
			projectList,
		),
	}, serverHandler(projects))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_projects",
		Description: "List all configured projects and their repository paths.",
	}, listProjectsHandler(projects))

	return srv
}

// ── bearer auth middleware ────────────────────────────────────────────────────

func requireBearer(token string, next http.Handler) http.Handler {
	tokenB := []byte(token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		presented := ""
		if len(auth) > 7 && auth[:7] == "Bearer " {
			presented = auth[7:]
		}
		if subtle.ConstantTimeCompare([]byte(presented), tokenB) != 1 {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ── CLI ───────────────────────────────────────────────────────────────────────

func main() {
	var projectFlags []string

	// parseProjects resolves --project flags and the legacy DEPLOY_REPO env.
	parseProjects := func() (Projects, error) {
		projects := Projects{}
		for _, f := range projectFlags {
			name, path, err := parseProjectFlag(f)
			if err != nil {
				return nil, err
			}
			projects[name] = path
		}
		// Legacy single-repo support via DEPLOY_REPO env → project "default".
		if env := os.Getenv("DEPLOY_REPO"); env != "" && len(projects) == 0 {
			abs, err := filepath.Abs(env)
			if err != nil {
				return nil, fmt.Errorf("DEPLOY_REPO: invalid path: %w", err)
			}
			projects["default"] = abs
		}
		if len(projects) == 0 {
			return nil, fmt.Errorf("at least one --project name=path is required (or set DEPLOY_REPO)")
		}
		return projects, nil
	}

	root := &cobra.Command{
		Use:   "deploy-mcp",
		Short: "MCP server for git and server operations (multi-project)",
	}
	root.PersistentFlags().StringArrayVar(&projectFlags, "project", nil,
		`Project to serve as name=path (repeatable). Example: --project api=/srv/api --project web=/srv/web`)

	// stdio
	stdioCmd := &cobra.Command{
		Use:   "stdio",
		Short: "Serve over stdin/stdout",
		RunE: func(_ *cobra.Command, _ []string) error {
			projects, err := parseProjects()
			if err != nil {
				return err
			}
			slog.Info("deploy-mcp: serving stdio", "projects", projects.names())
			return buildServer(projects).Run(context.Background(), &mcp.StdioTransport{})
		},
	}

	// http
	var bind, token string
	httpCmd := &cobra.Command{
		Use:   "http",
		Short: "Serve Streamable HTTP at /mcp",
		RunE: func(_ *cobra.Command, _ []string) error {
			if len(token) < 16 {
				return fmt.Errorf("DEPLOY_MCP_TOKEN must be at least 16 characters")
			}
			projects, err := parseProjects()
			if err != nil {
				return err
			}
			srv := buildServer(projects)
			handler := mcp.NewStreamableHTTPHandler(
				func(_ *http.Request) *mcp.Server { return srv },
				&mcp.StreamableHTTPOptions{Stateless: true},
			)
			mux := http.NewServeMux()
			mux.Handle("/mcp", requireBearer(token, handler))
			slog.Info("deploy-mcp: serving HTTP", "bind", bind, "projects", projects.names())
			return http.ListenAndServe(bind, mux)
		},
	}
	httpCmd.Flags().StringVar(&bind, "bind", "127.0.0.1:8808", "Listen address ($DEPLOY_MCP_BIND)")
	httpCmd.Flags().StringVar(&token, "token", "", "Bearer token (min 16 chars, $DEPLOY_MCP_TOKEN)")
	if env := os.Getenv("DEPLOY_MCP_BIND"); env != "" {
		_ = httpCmd.Flags().Set("bind", env)
	}
	if env := os.Getenv("DEPLOY_MCP_TOKEN"); env != "" {
		_ = httpCmd.Flags().Set("token", env)
	}

	root.AddCommand(stdioCmd, httpCmd)
	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}
