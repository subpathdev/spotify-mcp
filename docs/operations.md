# Running it

## Configuration

Environment variables, see **Configuration** in the [README](https://github.com/subpathdev/spotify-mcp/blob/main/README.md). `SPOTIFY_CLIENT_ID`, `SPOTIFY_CLIENT_SECRET` and `SPOTIFY_REDIRECT_URI` are required.

| Port | Serves | Who may reach it |
| :--- | :--- | :--- |
| 8000 | MCP at `/mcp` | only the authenticating gateway |
| 8080 | `/connect`, `/callback`, `/healthz` | `/connect` and `/callback` from outside, over HTTPS |

## Login

The MCP endpoint has **no authentication of its own**. The connect page only works with an invite link, which is valid once.

## State and metrics

Tokens and invites are files in `DATA_DIR`; put it on a persistent volume. `/healthz` is on the web port. The server exposes no Prometheus metrics.

## Run and test locally

```bash
cp .env.example .env
```

```bash
set -a; . ./.env; set +a; go run ./cmd/spotify-mcp
```

```bash
go vet ./... && go test -race ./...
```
