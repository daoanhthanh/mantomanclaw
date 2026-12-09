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

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

// ── tool input / output types ─────────────────────────────────────────────────

type GitInput struct {
	Action  string   `json:"action"            jsonschema:"enum=status,enum=log,enum=diff,enum=show,enum=branches,enum=fetch,enum=pull,enum=checkout,enum=commit,enum=push,description=Git operation"`
	Rev     string   `json:"rev,omitempty"     jsonschema:"description=Revision or ref (log/diff/show)"`
	Branch  string   `json:"branch,omitempty"  jsonschema:"description=Branch name (checkout/pull/push)"`
	Remote  string   `json:"remote,omitempty"  jsonschema:"description=Remote name (fetch/pull/push)"`
	Message string   `json:"message,omitempty" jsonschema:"description=Commit message"`
	Paths   []string `json:"paths,omitempty"   jsonschema:"description=Paths to stage for commit (empty = all)"`
	Limit   uint     `json:"limit,omitempty"   jsonschema:"description=Max commits for log (default 20)"`
	Staged  bool     `json:"staged,omitempty"  jsonschema:"description=Diff staged changes instead of worktree"`
}

type ServerInput struct {
	Action string `json:"action" jsonschema:"enum=restart,enum=clear_cache,enum=deploy,description=Server operation"`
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

// gitHandler dispatches GitInput to the corresponding Git method.
// Signature matches mcp.ToolHandlerFor[GitInput, noOut].
func gitHandler(g *Git) func(context.Context, *mcp.CallToolRequest, GitInput) (*mcp.CallToolResult, noOut, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in GitInput) (*mcp.CallToolResult, noOut, error) {
		var (
			out string
			err error
		)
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

// serverHandler dispatches ServerInput to server ops.
// Signature matches mcp.ToolHandlerFor[ServerInput, noOut].
func serverHandler(g *Git) func(context.Context, *mcp.CallToolRequest, ServerInput) (*mcp.CallToolResult, noOut, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in ServerInput) (*mcp.CallToolResult, noOut, error) {
		var (
			out string
			err error
		)
		switch in.Action {
		case "restart":
			out, err = RestartServer()
		case "clear_cache":
			out, err = ClearCache()
		case "deploy":
			pulled, pullErr := g.Pull(ctx, "", "")
			if pullErr != nil {
				return errResult(fmt.Errorf("deploy pull: %w", pullErr)), noOut{}, nil
			}
			post, postErr := PostDeployStep()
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

// ── server builder ────────────────────────────────────────────────────────────

func buildServer(g *Git) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "deploy-mcp", Version: "v1.0.0"}, nil)

	mcp.AddTool(srv, &mcp.Tool{
		Name: "git_tool",
		Description: "Git operations on the deploy repository: " +
			"status, log, diff, show, branches, fetch, pull (ff-only), checkout, commit, push.",
	}, gitHandler(g))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "server_tool",
		Description: "Server operations: restart (restart app server), " +
			"clear_cache (flush caches), deploy (git pull --ff-only then post-deploy step).",
	}, serverHandler(g))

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
	var repoPath string

	root := &cobra.Command{
		Use:   "deploy-mcp",
		Short: "MCP server for git and server operations",
		PersistentPreRunE: func(_ *cobra.Command, _ []string) error {
			abs, err := filepath.Abs(repoPath)
			if err != nil {
				return fmt.Errorf("invalid repo path: %w", err)
			}
			repoPath = abs
			return nil
		},
	}
	root.PersistentFlags().StringVar(&repoPath, "repo", ".", "Repository path ($DEPLOY_REPO)")
	if env := os.Getenv("DEPLOY_REPO"); env != "" {
		_ = root.PersistentFlags().Set("repo", env)
	}

	// stdio
	stdioCmd := &cobra.Command{
		Use:   "stdio",
		Short: "Serve over stdin/stdout",
		RunE: func(_ *cobra.Command, _ []string) error {
			g := newGit(repoPath)
			slog.Info("deploy-mcp: serving stdio", "repo", repoPath)
			return buildServer(g).Run(context.Background(), &mcp.StdioTransport{})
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
			g := newGit(repoPath)
			srv := buildServer(g)

			handler := mcp.NewStreamableHTTPHandler(
				func(_ *http.Request) *mcp.Server { return srv },
				// protocol 2026-07-28 requires Stateless=true on StreamableHTTPHandler
				&mcp.StreamableHTTPOptions{Stateless: true},
			)

			mux := http.NewServeMux()
			mux.Handle("/mcp", requireBearer(token, handler))

			slog.Info("deploy-mcp: serving HTTP", "bind", bind, "repo", repoPath)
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
