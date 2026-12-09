# deploy-mcp

MCP server for git and server operations. Supports both **stdio** and **Streamable HTTP** (bearer-auth) transports using [go-sdk v1.9.1](https://github.com/modelcontextprotocol/go-sdk).

## Tools

### `list_projects`

Returns all configured projects and their repository paths. No parameters.

### `git_tool`

Git operations on a configured project repository.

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

Server operations on a configured project. Reads commands from `.deploy-mcp.yaml` in the project's repo root.

| `action` | Description |
|---|---|
| `restart` | Run `restart` commands from `.deploy-mcp.yaml` |
| `clear_cache` | Run `clear_cache` commands from `.deploy-mcp.yaml` |
| `deploy` | `git pull --ff-only` then run `post_deploy` commands |

All three tools accept an optional `project` field to select the target project.
When only one project is configured, `project` can be omitted.

## Project config: `.deploy-mcp.yaml`

Each project defines its own deployment commands in a `.deploy-mcp.yaml` file at the repo root. No Go code changes needed when adding a new project.

```yaml
# .deploy-mcp.yaml — place at the root of each project repo
restart:
  - systemctl restart myapp       # or: pm2 restart app

clear_cache:
  - redis-cli FLUSHDB

post_deploy:                      # runs after git pull --ff-only
  - make build
  - make migrate
  - systemctl reload myapp
```

Each entry is a command string, split on whitespace into argv (no shell), run inside the repo directory with a 120 s timeout. If a step fails, execution stops and the error is returned.

If `.deploy-mcp.yaml` is missing, `server_tool` returns a clear error.

### Examples by stack

**Node.js / PM2**
```yaml
restart:
  - pm2 restart my-api
clear_cache:
  - redis-cli FLUSHDB
post_deploy:
  - pnpm install --frozen-lockfile
  - pnpm build
  - pm2 restart my-api
```

**Go / systemd**
```yaml
restart:
  - systemctl restart gateway
clear_cache:
  - find /tmp/gateway-cache -delete
post_deploy:
  - go build -o /usr/local/bin/gateway .
  - systemctl restart gateway
```

**Docker Compose**
```yaml
restart:
  - docker compose restart web
clear_cache:
  - docker compose exec web php artisan cache:clear
post_deploy:
  - docker compose pull
  - docker compose up -d
  - docker compose exec web php artisan migrate --force
```

## Usage

### Multi-project (recommended)

```bash
./deploy-mcp \
  --project api=/srv/api \
  --project web=/srv/web \
  stdio
```

Each project must have its own `.deploy-mcp.yaml`.

### Single project

```bash
# flag
./deploy-mcp --project main=/srv/api stdio

# legacy env var (creates project named "default")
DEPLOY_REPO=/srv/api ./deploy-mcp stdio
```

When only one project is configured, the `project` field in tool calls can be omitted.

### HTTP transport

```bash
./deploy-mcp \
  --project api=/srv/api \
  --project web=/srv/web \
  http \
  --bind 127.0.0.1:8808 \
  --token "your-secret-token-at-least-16-chars"
```

Environment variables: `DEPLOY_MCP_BIND`, `DEPLOY_MCP_TOKEN`.

Every request to `/mcp` requires `Authorization: Bearer <token>`.

## Build

```bash
cd deploy-mcp
go build -o deploy-mcp .
```

## Connect to the gateway

In the web UI: **Settings → MCP Servers → Add**

| Field | stdio | HTTP |
|---|---|---|
| Transport | `stdio` | `streamable-http` |
| Command | `/path/to/deploy-mcp` | — |
| Args | `--project api=/srv/api stdio` | — |
| URL | — | `http://127.0.0.1:8808/mcp` |
| Auth header | — | `Authorization: Bearer <token>` |

Then attach the MCP server to an agent in its **Overview → Tools** tab.
