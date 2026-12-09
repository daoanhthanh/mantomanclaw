# deploy-mcp

MCP server for git and server operations. Supports both **stdio** and **Streamable HTTP** (bearer-auth) transports using [go-sdk v1.9.1](https://github.com/modelcontextprotocol/go-sdk).

## Tools

### `git_tool`

Git operations on the configured repository.

| `action` | Description |
|---|---|
| `status` | `git status --short --branch` |
| `log` | Commit log. Optional `rev`, `limit` (default 20, max 200) |
| `diff` | Diff worktree or staged (`staged: true`). Optional `rev` |
| `show` | Show commit. Requires `rev` |
| `branches` | List all branches |
| `fetch` | Fetch. Optional `remote` (default `--all`) |
| `pull` | Fast-forward only. Optional `remote`+`branch` (must be given together) |
| `checkout` | Checkout `branch` |
| `commit` | Stage `paths` (empty = all) then commit with `message` |
| `push` | Push. Optional `remote`+`branch` (must be given together) |

### `server_tool`

| `action` | Description |
|---|---|
| `restart` | Restart app server _(stub — fill in `RestartServer()` in `server_ops.go`)_ |
| `clear_cache` | Clear caches _(stub)_ |
| `deploy` | `git pull --ff-only` then `PostDeployStep()` _(post-step stub)_ |

## Usage

### stdio (subprocess)

```
./deploy-mcp --repo /path/to/repo stdio
# or
DEPLOY_REPO=/path/to/repo ./deploy-mcp stdio
```

### HTTP

```
./deploy-mcp --repo /path/to/repo http \
  --bind 127.0.0.1:8808 \
  --token "your-secret-token-at-least-16-chars"
# or via env
DEPLOY_REPO=/path/to/repo \
DEPLOY_MCP_BIND=0.0.0.0:8808 \
DEPLOY_MCP_TOKEN=your-secret-token \
  ./deploy-mcp http
```

Every request to `/mcp` requires `Authorization: Bearer <token>`.

## Build

```
cd deploy-mcp
go build -o deploy-mcp .
```

## Implement server ops

Edit `server_ops.go`. Each function returns `errNotImplemented` until you wire it up:

```go
// RestartServer — example with systemctl:
func RestartServer() (string, error) {
    ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
    defer cancel()
    out, err := exec.CommandContext(ctx, "systemctl", "restart", "myapp").CombinedOutput()
    if err != nil {
        return "", fmt.Errorf("restart failed: %w: %s", err, out)
    }
    return "restarted", nil
}
```
