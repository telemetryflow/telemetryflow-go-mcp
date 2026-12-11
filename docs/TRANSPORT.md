# Transports

TFO-GO-MCP supports two transports. `stdio` is the default; `http` is the MCP
**Streamable HTTP** transport (spec revision `2025-03-26`, refined `2025-06-18`),
which supersedes the deprecated HTTP+SSE transport.

Select a transport with `server.transport` (`stdio` | `http`). `streamable-http`
is accepted as an alias for `http`.

```yaml
server:
  transport: http      # stdio | http
  host: localhost      # bind address for http
  port: 8080
  http:
    path: /mcp                 # single MCP endpoint
    allowed_origins: []        # empty => loopback-only (DNS-rebinding guard); ["*"] disables the check
    enable_get_stream: true    # allow server->client SSE via GET
    session_ttl: 30m
    max_body_bytes: 10485760   # 10 MiB
```

## Streamable HTTP endpoint (`/mcp`)

| Method | Purpose |
|--------|---------|
| `POST` | Send one JSON-RPC message. Requests return `application/json` (default) or an SSE stream (`text/event-stream`) if the client's `Accept` only allows SSE. Notifications/responses return `202 Accepted`. |
| `GET`  | Open a server→client SSE stream (requires `Accept: text/event-stream` and `enable_get_stream: true`; otherwise `405`). |
| `DELETE` | Terminate the session (`Mcp-Session-Id` header required). |

Headers:
- `Mcp-Session-Id` — minted by the server on `initialize` and returned on the
  response; clients echo it on subsequent requests. Unknown/expired ids get `404`.
- `MCP-Protocol-Version` — carried by clients on later requests (accepted).
- `Origin` — validated against `allowed_origins`; by default only loopback
  origins (or no Origin) are accepted, per the MCP transport security guidance.

## OAuth 2.1 (protected resource)

Authorization follows the MCP **Resource Server** model (spec `2025-06-18`). It
is **off by default** so `stdio` and local development need no credentials.

```yaml
server:
  oauth:
    enabled: true
    resource_uri: https://mcp.example.com      # RFC 8707 resource indicator
    authorization_servers:
      - https://auth.example.com
    audience: https://mcp.example.com          # expected token audience (optional)
    jwks_url: https://auth.example.com/jwks     # extension point for a JWT validator
    scopes_supported: [mcp]
    # static_tokens: { "<opaque-token>": "<subject>" }   # DEV ONLY
```

When enabled:
- Requests to `/mcp` require `Authorization: Bearer <token>`. Missing/invalid
  tokens get `401` with a `WWW-Authenticate: Bearer resource_metadata="…"` challenge.
- `GET /.well-known/oauth-protected-resource` serves the RFC 9728 metadata
  document (`resource`, `authorization_servers`, `bearer_methods_supported`,
  `scopes_supported`).
- Token validation is **pluggable** via the `TokenValidator` interface. A
  development `static_tokens` validator is built in; wire a JWKS/introspection
  validator in production. If OAuth is enabled with no validator configured, the
  server **fails closed** (every token is rejected).

### Environment variables

| Variable | Maps to |
|----------|---------|
| `TELEMETRYFLOW_MCP_SERVER_TRANSPORT` | `server.transport` |
| `TELEMETRYFLOW_MCP_HTTP_PATH` | `server.http.path` |
| `TELEMETRYFLOW_MCP_HTTP_ENABLE_GET_STREAM` | `server.http.enable_get_stream` |
| `TELEMETRYFLOW_MCP_OAUTH_ENABLED` | `server.oauth.enabled` |
| `TELEMETRYFLOW_MCP_OAUTH_RESOURCE_URI` | `server.oauth.resource_uri` |
| `TELEMETRYFLOW_MCP_OAUTH_AUDIENCE` | `server.oauth.audience` |
| `TELEMETRYFLOW_MCP_OAUTH_JWKS_URL` | `server.oauth.jwks_url` |
