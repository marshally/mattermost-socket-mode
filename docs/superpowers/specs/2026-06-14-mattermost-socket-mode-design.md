# Mattermost Socket Mode — Level 1 Implementation Design

**Date:** 2026-06-14
**Status:** Approved
**Scope:** Level 1 Action Socket Mode — Mattermost plugin that validates and forwards interactive action payloads to registered apps via Mattermost custom WebSocket events.

---

## 1. Overview

Mattermost Socket Mode is a generic server plugin that lets self-hosted Mattermost instances deliver selected local interaction requests to private external applications over Mattermost WebSocket events. It is inspired by Slack Socket Mode's deployment property: the application can receive interactive events without exposing a public HTTP callback URL.

The first release implements **Level 1: Action Socket Mode** for Mattermost interactive message buttons and menus. The plugin accepts an HMAC-signed action envelope at a single HTTP endpoint, validates it, checks for replay, and publishes the payload to a target Mattermost user's WebSocket session. The receiving app listens on its own Mattermost WebSocket connection and processes the action asynchronously.

Level 1 does not proxy arbitrary HTTP traffic, block while waiting for app responses, or emulate every HTTP callback behavior. Level 1 responses to Mattermost are acknowledgements only; the external app does not control the original HTTP response body synchronously.

Level 2, **HTTP Socket Mode**, is reserved for a future additive release. It will generalize Level 1 from asynchronous action events to request/response envelopes without replacing Level 1 envelopes.

### 1.1 Design goals

- Keep private apps private: no public callback URL is required for supported Mattermost actions.
- Stay generic: the plugin protocol is not tied to Fabro or any other single client.
- Support self-hosted Mattermost first through manual plugin install from release artifacts.
- Keep Level 2 HTTP Socket Mode additive by versioning envelopes from the start.

### 1.2 Non-goals

- No public Mattermost Marketplace submission is required for the initial release.
- No Mattermost Cloud support is promised. The target is self-hosted Mattermost where admins can install custom plugins.
- No Fabro-specific protocol fields. Fabro can be a client, but the plugin must remain generic.
- No arbitrary HTTP request/response tunneling in Level 1.
- No remote proxy, tunnel, or hosted relay service.

### 1.3 Protocol levels

Level 1 handles Mattermost interactive message action requests:

1. An external app posts a Mattermost message containing an interactive action.
2. The action `integration.url` points to the plugin route: `/plugins/<plugin_id>/actions`.
3. The action context contains a signed Socket Mode envelope.
4. Mattermost calls the plugin route when the user clicks the action.
5. The plugin validates the app registration, signature, expiry, replay token, and envelope shape.
6. The plugin publishes a custom WebSocket event to the target user configured in the app registration.
7. The external app receives the event over its normal Mattermost WebSocket connection.
8. The external app handles the event asynchronously and may update posts through Mattermost REST.

Level 2 is reserved for a subsequent protocol version. Additive Level 2 behavior can include:

- configured local routes beyond `/actions`
- an `envelope_id`, deadline, route, headers, body hash, and response policy per request
- a pending request record in the plugin
- a WebSocket-delivered request to the external app
- a signed app response sent back to the plugin before the deadline
- a returned status, body, and headers to the original Mattermost caller

Level 1 clients must set `expects_response` to `false`.

### 1.4 Plugin identity

Default plugin id:

```text
com.yountlabs.socket-mode
```

The id must not contain a Fabro-specific name.

---

## 2. Package Layout

```
server/
  domain/         pure types, interfaces, validation — zero project imports
    app.go        App struct, AppRepository interface
    envelope.go   Envelope type, ValidateEnvelope pure function, HMAC signing
    replay.go     ReplayCache interface
    errors.go     typed domain errors
  app/
    application.go  Application struct { Commands, Queries }
    commands.go     RegisterApp, UpdateApp, DeleteApp, ForwardAction handlers
    queries.go      GetApp, ListApps handlers
  ports/
    http/           admin REST API handlers and action ingress
    websocket/      Mattermost WebSocket event publisher
  adapters/
    kvstore/        KV-backed AppRepository implementation
    replay/         in-memory sliding-window ReplayCache
  plugin/
    plugin.go       Mattermost lifecycle — composition root

examples/
  client/
    main.go         Go sample client

docs/
  superpowers/specs/              this file and future specs
```

**Dependency rule:** `domain/` imports nothing from the project. `adapters/` and `ports/` import `domain/`. `app/` imports `domain/`. `plugin/` imports all layers and wires them together.

**Module path:** `github.com/yountlabs/mattermost-socket-mode`
**Plugin ID:** `com.yountlabs.socket-mode`
**Minimum Mattermost version:** `7.0.0`

---

## 3. Domain Layer

### 3.1 `domain.App`

The registered application record. Created only via `NewApp(...)`, which validates required fields and returns a typed error on failure. Fields are unexported; callers use getters and validated mutation methods so registration invariants cannot be bypassed after construction.

| Field | Type | Notes |
|---|---|---|
| `appID` | `string` | unique, non-empty; exposed through `AppID()` |
| `displayName` | `string` | human label; exposed through `DisplayName()` |
| `enabled` | `bool` | gate for ForwardAction; exposed through `Enabled()` |
| `targetUserID` | `string` | Mattermost user who receives events; exposed through `TargetUserID()` |
| `secret` | `[]byte` | HMAC key; exposed only to signing validation, never to JSON responses |
| `allowedRoutes` | `[]string` | at least one required; exposed through `AllowedRoutes()` copy |
| `allowedTeamIDs` | `[]string` | optional allowlist; exposed through `AllowedTeamIDs()` copy |
| `allowedChannelIDs` | `[]string` | optional allowlist; exposed through `AllowedChannelIDs()` copy |
| `skewSeconds` | `int` | default 300; exposed through `SkewSeconds()` |
| `replayWindowSeconds` | `int` | default 300; exposed through `ReplayWindowSeconds()` |

Mutation methods validate before changing state:

- `Rename(displayName string) error`
- `SetEnabled(enabled bool)`
- `SetTargetUser(targetUserID string) error`
- `RotateSecret(secret []byte) error`
- `SetAllowedRoutes(routes []string) error`
- `SetAllowedTeams(teamIDs []string) error`
- `SetAllowedChannels(channelIDs []string) error`
- `SetTiming(skewSeconds, replayWindowSeconds int) error`

### 3.2 `AppRepository` interface

Defined in `domain/`, implemented in `adapters/kvstore/`.

```go
type AppRepository interface {
    Get(ctx context.Context, appID string) (*App, error)
    Save(ctx context.Context, app *App) error
    Delete(ctx context.Context, appID string) error
    List(ctx context.Context) ([]*App, error)
}
```

### 3.3 `domain.Envelope`

Parsed from the Mattermost action request's `integration.context` object. Carries all fields from the wire protocol:

```json
{
  "protocol": "mattermost.socket_mode",
  "version": 1,
  "app_id": "fabro",
  "route": "chat.answer",
  "envelope_id": "01J00000000000000000000000",
  "target_user_id": "mattermost_bot_user_id",
  "issued_at": 1781370000,
  "expires_at": 1781370300,
  "expects_response": false,
  "payload": {
    "run_id": "run_123",
    "qid": "approve",
    "kind": "yes"
  },
  "payload_sha256": "hex-encoded-sha256-of-canonical-payload",
  "sig": "hex-encoded-hmac-sha256"
}
```

| Field | Type |
|---|---|
| `Protocol` | `string` |
| `Version` | `int` |
| `AppID` | `string` |
| `Route` | `string` |
| `EnvelopeID` | `string` |
| `TargetUserID` | `string` |
| `IssuedAt` | `time.Time` |
| `ExpiresAt` | `time.Time` |
| `ExpectsResponse` | `bool` |
| `Payload` | `json.RawMessage` |
| `PayloadSHA256` | `string` |
| `Sig` | `string` |

Field rules:

- `Protocol` must equal `mattermost.socket_mode`.
- `Version` must equal `1`.
- `AppID` selects the plugin app registration.
- `Route` must be listed in the app's `AllowedRoutes()`.
- `EnvelopeID` must be unique within the replay window for the selected app.
- `TargetUserID` must match the app registration.
- `IssuedAt` and `ExpiresAt` are Unix seconds on the wire and `time.Time` after parsing.
- `ExpectsResponse` must be `false` in Level 1.
- `Payload` is app-defined JSON.
- `PayloadSHA256` is the SHA-256 of the canonical JSON payload.
- `Sig` signs the canonical signing string defined below.

### 3.4 `ValidateEnvelope`

Pure function — no I/O, fully unit-testable.

```go
func ValidateEnvelope(env *Envelope, app *App, now time.Time) error
```

Validation sequence:
1. `Protocol == "mattermost.socket_mode"` and `Version == 1`
2. `env.Route` is in `app.AllowedRoutes()`
3. `env.TargetUserID == app.TargetUserID()`
4. `env.ExpectsResponse == false`
5. Level 2 reserved fields are omitted or null
6. `now` is within `[IssuedAt - app.SkewSeconds(), ExpiresAt]`
7. SHA-256 of `Payload` matches `PayloadSHA256`
8. HMAC-SHA256 of canonical string matches `Sig`

**Canonical signing string** (newline-separated):
```text
mattermost.socket_mode.v1
app_id:<app_id>
route:<route>
envelope_id:<envelope_id>
target_user_id:<target_user_id>
issued_at:<issued_at>
expires_at:<expires_at>
expects_response:false
payload_sha256:<payload_sha256>
```

The signature is `hex(hmac_sha256(app.secret, canonical_signing_string))`. `ValidateEnvelope` can read the unexported secret because it lives in the same `domain` package as `App`. The plugin compares signatures with a constant-time comparison.

Level 1 reserves these fields for Level 2: `reply_to`, `deadline_ms`, `request_method`, `request_path`, `request_headers`, `request_body_sha256`, and `response_mode`. Level 1 clients must omit these fields or set them to `null`; Level 1 plugin implementations must reject `expects_response = true`.

Returns a typed domain error on any failure. Callers use error identity (`errors.Is`) to determine HTTP status.

### 3.5 `domain.ActionRequest`

The value passed into `ForwardAction` after the HTTP port parses the Mattermost interactive action request. It contains the signed envelope plus Mattermost request metadata needed for allowlist checks and the downstream WebSocket payload.

```go
type ActionRequest struct {
    Envelope  *Envelope
    TeamID    string
    ChannelID string
    PostID    string
    UserID    string
    UserName  string
}
```

The HTTP port maps Mattermost's action request fields into this type. `TeamID` and `ChannelID` are validated against the app registration allowlists when those allowlists are non-empty.

### 3.6 `domain.ActionEvent`

The value passed to `app.WebSocketPublisher.Publish`. Contains the envelope fields that are safe to deliver to the app — excludes `Sig` (internal validation artifact) and any fields derivable from app registration.

| Field | Type |
|---|---|
| `EnvelopeID` | `string` |
| `AppID` | `string` |
| `Route` | `string` |
| `TargetUserID` | `string` |
| `IssuedAt` | `time.Time` |
| `ExpiresAt` | `time.Time` |
| `ExpectsResponse` | `bool` |
| `Payload` | `json.RawMessage` |
| `PayloadSHA256` | `string` |
| `Mattermost` | `MattermostActionContext` |

```go
type MattermostActionContext struct {
    TeamID    string
    ChannelID string
    PostID    string
    UserID    string
    UserName  string
}
```

`ForwardAction` constructs an `ActionEvent` from a validated `ActionRequest` before calling the publisher. The published JSON payload preserves the public wire shape:

```json
{
  "protocol": "mattermost.socket_mode",
  "version": 1,
  "app_id": "fabro",
  "route": "chat.answer",
  "envelope_id": "01J00000000000000000000000",
  "issued_at": 1781370000,
  "expires_at": 1781370300,
  "expects_response": false,
  "mattermost": {
    "team_id": "team_id",
    "channel_id": "channel_id",
    "post_id": "post_id",
    "user_id": "clicking_user_id",
    "user_name": "alice"
  },
  "payload": {
    "run_id": "run_123",
    "qid": "approve",
    "kind": "yes"
  }
}
```

### 3.7 `ReplayCache` interface

Defined in `domain/`, implemented in `adapters/replay/`.

```go
type ReplayCache interface {
    Seen(ctx context.Context, appID, envelopeID string) (bool, error)
    Mark(ctx context.Context, appID, envelopeID string, expiry time.Time) error
}
```

### 3.8 Typed domain errors

| Error | Meaning | HTTP mapping |
|---|---|---|
| `ErrNotFound` | app ID not registered | 403 (not 404 — avoids app ID enumeration) |
| `ErrAppDisabled` | app.Enabled() == false | 403 |
| `ErrRouteNotAllowed` | route not in allowlist | 403 |
| `ErrTeamNotAllowed` | team id is not in configured allowlist | 403 |
| `ErrChannelNotAllowed` | channel id is not in configured allowlist | 403 |
| `ErrSignatureInvalid` | HMAC mismatch | 400 |
| `ErrExpired` | envelope outside time window | 400 |
| `ErrReplayed` | envelope ID already seen | 400 |

No internal detail is included in error responses — the HTTP port returns `{"error": "<domain error message>"}`.

---

## 4. Application Layer

### 4.1 `Application` struct

The single value threaded through all ports.

```go
type Application struct {
    Commands Commands
    Queries  Queries
}

type Commands struct {
    RegisterApp   RegisterAppHandler
    UpdateApp     UpdateAppHandler
    DeleteApp     DeleteAppHandler
    ForwardAction ForwardActionHandler
}

type Queries struct {
    GetApp   GetAppHandler
    ListApps ListAppsHandler
}
```

### 4.2 Registration commands

Each handler receives a `domain.AppRepository` via constructor injection.

- **`RegisterApp`** — calls `domain.NewApp(...)` for constructor validation, then `repo.Save`. Returns error only.
- **`UpdateApp`** — loads existing app, calls the relevant validated mutation methods, then saves. Returns error only. Mutable inputs: `DisplayName`, `Enabled`, `TargetUserID`, `Secret` (rotation supported and write-only), `AllowedRoutes`, `AllowedTeamIDs`, `AllowedChannelIDs`, `SkewSeconds`, `ReplayWindowSeconds`. `AppID` is immutable — it is the identity key and cannot be changed after registration.
- **`DeleteApp`** — confirms existence, then deletes. Returns error only.

### 4.3 `ForwardAction` command

Receives `domain.AppRepository`, `domain.ReplayCache`, and `app.WebSocketPublisher`.

Execution sequence:
1. `repo.Get(request.Envelope.AppID)` — returns `ErrNotFound` if missing
2. Check `app.Enabled()` — returns `ErrAppDisabled` if false
3. `domain.ValidateEnvelope(request.Envelope, app, time.Now())` — returns domain error on failure
4. Check `request.TeamID` against `app.AllowedTeamIDs()` when configured
5. Check `request.ChannelID` against `app.AllowedChannelIDs()` when configured
6. `replay.Seen(request.Envelope.AppID, request.Envelope.EnvelopeID)` — returns `ErrReplayed` if true
7. `replay.Mark(request.Envelope.AppID, request.Envelope.EnvelopeID, request.Envelope.ExpiresAt)` — records the accepted pair
8. Construct `domain.ActionEvent` with the safe envelope fields and `MattermostActionContext`
9. `publisher.Publish(ctx, app.TargetUserID(), event)` — delivers the event

Steps 6 and 7 are not atomic. The replay cache is defense-in-depth within a single instance; distributed replay deduplication is out of scope.

### 4.4 `WebSocketPublisher` port interface

Defined in `app/`, implemented in `ports/websocket/`.

```go
type WebSocketPublisher interface {
    Publish(ctx context.Context, userID string, event *domain.ActionEvent) error
}
```

### 4.5 Queries

`GetApp` and `ListApps` call `repo.Get` / `repo.List` and map domain apps into read-side DTOs. No domain mutation.

```go
type AppView struct {
    AppID               string
    DisplayName         string
    Enabled             bool
    TargetUserID        string
    AllowedRoutes       []string
    AllowedTeamIDs      []string
    AllowedChannelIDs   []string
    SkewSeconds         int
    ReplayWindowSeconds int
}
```

`AppView` intentionally omits `Secret`. Admin query responses must never return current or historical HMAC secret values, signatures, or derived secret material. Secret rotation happens only through `RegisterApp` and `UpdateApp` command inputs.

### 4.6 Authorization boundary

The HTTP port verifies the caller is a Mattermost system admin before invoking any command or query handler. The app layer assumes authorization is pre-checked and imports nothing from the Mattermost plugin API.

---

## 5. Ports

### 5.1 `ports/http/` — Admin REST API and action ingress

Receives `app.Application`. All admin routes require a valid Mattermost system admin session token, verified via the plugin API before dispatch.

**Admin routes:**

| Method | Path | Handler |
|---|---|---|
| `POST` | `/api/v1/apps` | `RegisterApp` command |
| `PUT` | `/api/v1/apps/{app_id}` | `UpdateApp` command |
| `DELETE` | `/api/v1/apps/{app_id}` | `DeleteApp` command |
| `GET` | `/api/v1/apps/{app_id}` | `GetApp` query |
| `GET` | `/api/v1/apps` | `ListApps` query |

**Action ingress:**

| Method | Path | Handler |
|---|---|---|
| `POST` | `/actions` | `ForwardAction` command |

The `/actions` endpoint does not require a Mattermost session — it authenticates via the envelope HMAC signature instead. It parses the raw request body as a Mattermost interactive action payload, extracts the Socket Mode envelope from `context`, maps the Mattermost team/channel/post/clicking-user fields into `domain.ActionRequest`, calls `ForwardAction`, and returns the appropriate HTTP status per the domain error mapping in §3.8.

### 5.2 `ports/websocket/` — Mattermost WebSocket publisher

Implements `app.WebSocketPublisher`. Calls `p.API.PublishWebSocketEvent` with:
- `eventType`: `"socket_mode_envelope"`
- `data`: map carrying serialized envelope fields (excluding `Sig` and `Secret`)
- `broadcast`: `&model.WebsocketBroadcast{UserId: userID}`

Mattermost prepends `custom_<plugin_id>_` to plugin WebSocket event types. Clients therefore receive `custom_com.yountlabs.socket-mode_socket_mode_envelope`.

This is the only package that imports the Mattermost plugin API for event publishing.

---

## 6. Adapters

### 6.1 `adapters/kvstore/` — App repository

Implements `domain.AppRepository`. Keys: `app_<appID>`. Values: JSON-marshaled `storedApp` structs with `json:` tags — separate from the domain type. `Secret` is stored as base64. Domain ↔ storage translation happens on every read and write. `List()` uses `p.API.KVList` with the `app_` prefix.

### 6.2 `adapters/replay/` — In-memory replay cache

Implements `domain.ReplayCache`. A `sync.Mutex`-guarded `map[replayKey]time.Time` of `(appID, envelopeID) → expiry`. A background goroutine sweeps expired entries every 60 seconds. The goroutine is started in `OnActivate` and stopped via context cancel in `OnDeactivate`.

**Known limitation:** the replay cache is per-plugin-instance. Mattermost HA deployments running multiple plugin instances do not share replay state. Replay protection holds within a single instance; cross-instance deduplication is out of scope for Level 1.

---

## 7. Plugin Lifecycle

### 7.1 `plugin/plugin.go`

```go
type Plugin struct {
    plugin.MattermostPlugin
    app     app.Application
    handler http.Handler
}
```

**`OnActivate`** — composition root. Constructs in order:
1. `adapters/kvstore.NewAppRepository(p.API)`
2. `adapters/replay.NewReplayCache()` — starts sweep goroutine
3. `ports/websocket.NewPublisher(p.API)`
4. Builds `app.Application` with all handlers injected
5. `ports/http.NewRouter(app)` — stored as `p.handler`

Returns error on any construction failure; Mattermost will disable the plugin.

**`ServeHTTP`** — delegates entirely to `p.handler`. No routing logic in the plugin struct.

**`WebSocketMessageHasBeenPosted`** — no-op stub. The plugin publishes to WebSocket clients; it does not consume incoming WebSocket messages. Reserved for Level 2.

**`OnDeactivate`** — cancels the replay cache sweep goroutine context.

### 7.2 `plugin.json`

```json
{
  "id": "com.yountlabs.socket-mode",
  "name": "Socket Mode",
  "description": "Forwards Mattermost interactive actions to apps via WebSocket.",
  "version": "1.0.0",
  "min_server_version": "7.0.0",
  "server": {
    "executables": {
      "linux-amd64": "server/dist/plugin-linux-amd64",
      "linux-arm64": "server/dist/plugin-linux-arm64"
    }
  }
}
```

No webapp bundle — this plugin has no frontend.

---

## 8. Testing Strategy

### Tier 1 — Unit tests (`domain/` and `app/`)

`ValidateEnvelope` is covered by table-driven tests: valid envelope, expired, not-yet-valid (clock skew), bad signature, route not allowed, wrong target user, payload SHA-256 mismatch. Each test case exercises exactly one rejection path.

`domain.NewApp` constructor validation is table-driven: missing `AppID`, empty `Secret`, no `AllowedRoutes`.

`app/` command handlers are tested with hand-written mock implementations of `domain.AppRepository`, `domain.ReplayCache`, and `app.WebSocketPublisher`. `ForwardAction` tests cover: happy path, app not found, app disabled, invalid envelope, team not allowed, channel not allowed, already replayed, publisher failure, and published event metadata. Query tests assert `AppView` responses omit `Secret`.

### Tier 2 — Integration tests (`adapters/` and `ports/`)

`adapters/replay` — tests the sweep goroutine with a short sweep interval; verifies expired entries are evicted, unexpired entries survive, and identical envelope IDs are independent across different app IDs.

`adapters/kvstore` — tested using `plugintest.API` from the Mattermost plugin SDK (in-memory KV store). Covers serialization round-trips including the `Secret` base64 encoding.

`ports/http` — tested with `net/http/httptest`. Each handler test constructs a real `app.Application` backed by in-memory adapters. Admin auth is tested by providing a mock Mattermost API returning either a system-admin user or a regular user, asserting `403` in the latter case.

### Tier 3 — Manual E2E (`examples/client/`)

The Go sample client serves as a local smoke test. It requires a live Mattermost instance and is not run in CI. Documented in the repository README.

**Out of scope for tests:** load/stress testing, cross-instance replay correctness.

---

## 9. Release Artifacts

**Build:** `make dist` produces `com.yountlabs.socket-mode-<version>.tar.gz` containing `plugin.json` and compiled server binaries for `linux-amd64` and `linux-arm64`. The Makefile fails if the `plugin.json` version and the current git tag do not match.

**Distribution:** GitHub Releases. Admins install via **System Console → Plugin Management → Upload Plugin** or `mmctl plugin add`.

**Self-hosted prerequisites:** Mattermost custom plugin uploads are disabled by default. Admins must enable plugin uploads before installing the release bundle through the System Console or `mmctl`. If `RequirePluginSignature` is enabled, Mattermost blocks custom plugin uploads; operators must use a signed internal distribution path or disable the signature requirement before installation.

**Versioning:** semver. `plugin.json` version and git tag must match.

**No Marketplace submission** for initial release.

Release artifacts should be reproducible and checksummed.

---

## 10. Go Sample Client (`examples/client/main.go`)

A self-contained `main.go` using only stdlib and the Mattermost Go driver. Demonstrates:

1. Load config from env vars: `MM_URL`, `MM_TOKEN`, `APP_SECRET`, `APP_ID`
2. Register an app via `POST /api/v1/apps`
3. Construct and HMAC-sign a `mattermost.socket_mode` action envelope
4. POST the envelope to `/plugins/com.yountlabs.socket-mode/actions`
5. Open a Mattermost WebSocket connection as the target user and receive `custom_com.yountlabs.socket-mode_socket_mode_envelope`

Inline comments explain each step of the signing process. This is the primary onboarding reference for app developers.

---

## 11. Level 2 Extension Points

Level 2 (HTTP Socket Mode) is reserved. The Level 1 design accommodates it without rewrites:

- `domain/` gains `AppConnection` type and `ConnectionRepository` interface
- `ports/websocket/` gains a `ConnectionManager`
- `app/` gains a `ForwardHTTPRequest` command handler
- `plugin.json` bumps to `2.x`
- `ForwardAction` and all Level 1 code are untouched

Level 2 is purely additive.

---

## 12. Security Requirements

- Secrets and signatures must never be logged.
- Raw request bodies must not be logged.
- Signature checks must be constant-time.
- Expired envelopes must be rejected.
- Replayed envelopes must be rejected.
- App registrations must be disabled by default until configured by an admin.
- Route allowlists are required.
- Team/channel allowlists are recommended for production deployments.

---

## 13. Acceptance Criteria

- A self-hosted Mattermost admin can install the plugin from a release bundle.
- An admin can register an app id, target user id, secret, and allowed routes.
- A test interactive button can publish a valid WebSocket event to the target user.
- Invalid signatures, expired envelopes, replayed envelopes, unknown app ids, disabled app ids, and disallowed routes are rejected.
- The plugin has unit tests for canonical signing, replay protection, route validation, team/channel allowlists, and WebSocket publish payloads.
- A sample client can receive a Level 1 envelope over Mattermost WebSocket.
- The protocol leaves Level 2 as an additive extension, not a rewrite.
