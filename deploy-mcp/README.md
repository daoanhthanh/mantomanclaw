# deploy-mcp

MCP server (Rust, rmcp 3.12) exposing two tools over **stdio** or **streamable HTTP**.

| Tool | Actions |
|------|---------|
| `git_tool` | status, log, diff, show, branches, fetch, pull (ff-only), checkout, commit, push |
| `server_tool` | restart, clear_cache, deploy (`git pull --ff-only` + `post_deploy_step`) |

## Run

```bash
cargo build --release

# stdio (MCP client launches it as a child process)
./target/release/deploy-mcp --repo /path/to/project stdio

# HTTP at /mcp. Bearer token is mandatory (>= 16 chars).
DEPLOY_MCP_TOKEN=... ./target/release/deploy-mcp --repo /path/to/project http --bind 127.0.0.1:8808
```

Env: `DEPLOY_REPO`, `DEPLOY_MCP_BIND`, `DEPLOY_MCP_TOKEN`.

## What you still need to implement

`src/server_ops.rs`, each returns `NotImplemented` until filled in:

- `restart_server()`
- `clear_cache()`
- `post_deploy_step()` (runs after the pull in `deploy`)

## Notes

- Git runs via argv (no shell); ref/branch/path args starting with `-` are rejected.
- `deploy` pulls first, then runs `post_deploy_step`. While that step is a stub, a deploy moves the checkout and then reports an error.
- HTTP follows MCP `2026-07-28`: requests need `Mcp-Method` header and `_meta` with protocolVersion/clientCapabilities. Standard clients do this.
- Bind stays on `127.0.0.1` by default; put TLS/reverse proxy in front before exposing it.
