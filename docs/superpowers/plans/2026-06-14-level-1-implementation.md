# Mattermost Socket Mode — Level 1 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a Mattermost plugin that validates HMAC-signed action envelopes and forwards them to registered apps via Mattermost custom WebSocket events.

**Architecture:** Ports-and-adapters (Go with the Domain). `domain/` owns pure types and interfaces with zero external imports. `app/` orchestrates domain logic with injected ports. `ports/` (HTTP, WebSocket) and `adapters/` (kvstore, replay) bridge to Mattermost APIs. `plugin/` is the composition root.

**Tech Stack:** Go 1.21, `github.com/mattermost/mattermost-server/v6` plugin SDK, stdlib only for crypto (`crypto/hmac`, `crypto/sha256`) and structured logging (`log/slog`), `github.com/stretchr/testify` for assertions, `plugintest.API` for adapter tests.

---

## File Map

```
go.mod
go.sum
plugin.json
Makefile
.gitignore
server/
  main.go
  domain/
    errors.go
    app.go           app_test.go
    types.go         (Envelope, ActionRequest, ActionEvent, MattermostActionContext)
    sign.go          sign_test.go
    replay.go        (ReplayCache interface)
  app/
    application.go   (Application, Commands, Queries, handler interfaces, WebSocketPublisher)
    mocks_test.go    (shared mock implementations for app/ tests)
    register_app.go  register_app_test.go
    update_app.go    update_app_test.go
    delete_app.go    delete_app_test.go
    get_app.go       get_app_test.go   (AppView)
    list_apps.go     list_apps_test.go
    forward_action.go forward_action_test.go
  adapters/
    kvstore/
      app_repository.go  app_repository_test.go
    replay/
      cache.go           cache_test.go
  ports/
    http/
      router.go
      middleware.go
      admin.go       admin_test.go
      actions.go     actions_test.go
    websocket/
      publisher.go
  plugin/
    plugin.go
examples/
  client/
    main.go
```

---

## Task 1: Repository scaffolding

**Files:**
- Create: `go.mod`
- Create: `plugin.json`
- Create: `Makefile`
- Create: `server/main.go`
- Update: `.gitignore`

- [ ] **Step 1: Create go.mod**

```
module github.com/yountlabs/mattermost-socket-mode

go 1.21

require (
	github.com/mattermost/mattermost-server/v6 v6.7.2
	github.com/stretchr/testify v1.8.4
)
```

- [ ] **Step 2: Create plugin.json**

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

- [ ] **Step 3: Create Makefile**

```makefile
PLUGIN_ID := com.yountlabs.socket-mode
PLUGIN_VERSION := $(shell grep '"version"' plugin.json | sed 's/.*: "\(.*\)".*/\1/')

.PHONY: dist test lint check-version

dist: check-version
	rm -rf server/dist $(PLUGIN_ID)-$(PLUGIN_VERSION).tar.gz $(PLUGIN_ID)-$(PLUGIN_VERSION).tar.gz.sha256
	mkdir -p server/dist
	cd server && \
		GOOS=linux GOARCH=amd64 go build -o dist/plugin-linux-amd64 . && \
		GOOS=linux GOARCH=arm64 go build -o dist/plugin-linux-arm64 .
	tar -czf $(PLUGIN_ID)-$(PLUGIN_VERSION).tar.gz \
		plugin.json \
		server/dist/plugin-linux-amd64 \
		server/dist/plugin-linux-arm64
	shasum -a 256 $(PLUGIN_ID)-$(PLUGIN_VERSION).tar.gz > $(PLUGIN_ID)-$(PLUGIN_VERSION).tar.gz.sha256
	tar -tzf $(PLUGIN_ID)-$(PLUGIN_VERSION).tar.gz | sort

test:
	cd server && go test ./...

lint:
	cd server && go vet ./...

check-version:
	@git_tag=$$(git describe --tags --exact-match 2>/dev/null || echo ""); \
	if [ -n "$$git_tag" ] && [ "$$git_tag" != "v$(PLUGIN_VERSION)" ]; then \
		echo "ERROR: plugin.json version $(PLUGIN_VERSION) does not match git tag $$git_tag"; \
		exit 1; \
	fi
```

- [ ] **Step 4: Update .gitignore**

Ensure generated release bundles, checksums, build directories, and local sample-client binaries stay out of commits:

```gitignore
.DS_Store
dist/
tmp/
*.log
*.tar.gz
*.tar.gz.sha256
examples/client/client
```

- [ ] **Step 5: Create server/main.go**

```go
package main

import (
	"github.com/mattermost/mattermost-server/v6/plugin"
	pluginpkg "github.com/yountlabs/mattermost-socket-mode/server/plugin"
)

func main() {
	plugin.ClientMain(&pluginpkg.Plugin{})
}
```

- [ ] **Step 6: Download dependencies and verify build**

```bash
cd server && go mod tidy && go build ./...
```

Expected: no errors.

- [ ] **Step 7: Commit**

```bash
git add .gitignore go.mod go.sum plugin.json Makefile server/main.go
git commit -m "feat: scaffold repository — go.mod, plugin.json, Makefile, server/main.go"
```

---

## Task 2: Domain errors and App type

**Files:**
- Create: `server/domain/errors.go`
- Create: `server/domain/app.go`
- Create: `server/domain/app_test.go`

- [ ] **Step 1: Write failing tests for domain errors and App**

`server/domain/app_test.go`:
```go
package domain_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func TestNewApp_Valid(t *testing.T) {
	app, err := domain.NewApp(domain.AppConfig{
		AppID:               "myapp",
		DisplayName:         "My App",
		Enabled:             true,
		TargetUserID:        "user123",
		Secret:              []byte("secret"),
		AllowedRoutes:       []string{"chat.answer"},
	})
	require.NoError(t, err)
	assert.Equal(t, "myapp", app.AppID())
	assert.Equal(t, "My App", app.DisplayName())
	assert.True(t, app.Enabled())
	assert.Equal(t, "user123", app.TargetUserID())
	assert.Equal(t, []string{"chat.answer"}, app.AllowedRoutes())
	assert.Equal(t, 300, app.SkewSeconds())
	assert.Equal(t, 300, app.ReplayWindowSeconds())
}

func TestNewApp_MissingAppID(t *testing.T) {
	_, err := domain.NewApp(domain.AppConfig{
		TargetUserID: "user1", Secret: []byte("s"), AllowedRoutes: []string{"r"},
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrInvalidApp)
}

func TestNewApp_EmptySecret(t *testing.T) {
	_, err := domain.NewApp(domain.AppConfig{
		AppID: "a", TargetUserID: "user1", AllowedRoutes: []string{"r"},
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrInvalidApp)
}

func TestNewApp_MissingTargetUser(t *testing.T) {
	_, err := domain.NewApp(domain.AppConfig{
		AppID: "a", Secret: []byte("s"), AllowedRoutes: []string{"r"},
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrInvalidApp)
}

func TestNewApp_NoRoutes(t *testing.T) {
	_, err := domain.NewApp(domain.AppConfig{
		AppID: "a", TargetUserID: "user1", Secret: []byte("s"),
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrInvalidApp)
}

func TestApp_RotateSecret_RejectsEmpty(t *testing.T) {
	app := mustNewApp(t)
	assert.ErrorIs(t, app.RotateSecret(nil), domain.ErrInvalidApp)
}

func TestApp_SetAllowedRoutes_RequiresOne(t *testing.T) {
	app := mustNewApp(t)
	assert.ErrorIs(t, app.SetAllowedRoutes([]string{}), domain.ErrInvalidApp)
}

func TestApp_SetTargetUser_RejectsEmpty(t *testing.T) {
	app := mustNewApp(t)
	assert.ErrorIs(t, app.SetTargetUser(""), domain.ErrInvalidApp)
}

func TestApp_Data_RoundTrip(t *testing.T) {
	cfg := domain.AppConfig{
		AppID: "app1", TargetUserID: "user1", Secret: []byte("sec"), AllowedRoutes: []string{"r"},
		SkewSeconds: 60, ReplayWindowSeconds: 120,
	}
	app, err := domain.NewApp(cfg)
	require.NoError(t, err)
	got := app.Data()
	assert.Equal(t, cfg.AppID, got.AppID)
	assert.Equal(t, cfg.Secret, got.Secret)
	assert.Equal(t, cfg.AllowedRoutes, got.AllowedRoutes)
	assert.Equal(t, 60, got.SkewSeconds)
}

func mustNewApp(t *testing.T) *domain.App {
	t.Helper()
	app, err := domain.NewApp(domain.AppConfig{
		AppID: "app", TargetUserID: "target-user", Secret: []byte("secret"), AllowedRoutes: []string{"route"},
	})
	require.NoError(t, err)
	return app
}
```

- [ ] **Step 2: Run tests — expect compile failure**

```bash
cd server && go test ./domain/... 2>&1 | head -20
```

Expected: `cannot find package "...domain"`.

- [ ] **Step 3: Create server/domain/errors.go**

```go
package domain

import "errors"

var (
	ErrInvalidApp        = errors.New("invalid app configuration")
	ErrNotFound          = errors.New("app not found")
	ErrAppDisabled       = errors.New("app is disabled")
	ErrRouteNotAllowed   = errors.New("route not allowed")
	ErrTeamNotAllowed    = errors.New("team not allowed")
	ErrChannelNotAllowed = errors.New("channel not allowed")
	ErrSignatureInvalid  = errors.New("invalid signature")
	ErrExpired           = errors.New("envelope expired or not yet valid")
	ErrReplayed          = errors.New("envelope already processed")
)
```

- [ ] **Step 4: Create server/domain/app.go**

```go
package domain

import (
	"context"
	"fmt"
)

// AppConfig is both the constructor input and the storage round-trip DTO.
type AppConfig struct {
	AppID               string
	DisplayName         string
	Enabled             bool
	TargetUserID        string
	Secret              []byte
	AllowedRoutes       []string
	AllowedTeamIDs      []string
	AllowedChannelIDs   []string
	SkewSeconds         int
	ReplayWindowSeconds int
}

// App is a registered application. All fields are unexported; use getters and
// validated mutation methods. ValidateEnvelope can read secret because it lives
// in the same package.
type App struct {
	appID               string
	displayName         string
	enabled             bool
	targetUserID        string
	secret              []byte
	allowedRoutes       []string
	allowedTeamIDs      []string
	allowedChannelIDs   []string
	skewSeconds         int
	replayWindowSeconds int
}

func NewApp(cfg AppConfig) (*App, error) {
	if cfg.AppID == "" {
		return nil, fmt.Errorf("app_id is required: %w", ErrInvalidApp)
	}
	if len(cfg.Secret) == 0 {
		return nil, fmt.Errorf("secret is required: %w", ErrInvalidApp)
	}
	if cfg.TargetUserID == "" {
		return nil, fmt.Errorf("target_user_id is required: %w", ErrInvalidApp)
	}
	if len(cfg.AllowedRoutes) == 0 {
		return nil, fmt.Errorf("at least one allowed_route is required: %w", ErrInvalidApp)
	}
	skew := cfg.SkewSeconds
	if skew <= 0 {
		skew = 300
	}
	replay := cfg.ReplayWindowSeconds
	if replay <= 0 {
		replay = 300
	}
	return &App{
		appID:               cfg.AppID,
		displayName:         cfg.DisplayName,
		enabled:             cfg.Enabled,
		targetUserID:        cfg.TargetUserID,
		secret:              append([]byte{}, cfg.Secret...),
		allowedRoutes:       append([]string{}, cfg.AllowedRoutes...),
		allowedTeamIDs:      append([]string{}, cfg.AllowedTeamIDs...),
		allowedChannelIDs:   append([]string{}, cfg.AllowedChannelIDs...),
		skewSeconds:         skew,
		replayWindowSeconds: replay,
	}, nil
}

// Getters
func (a *App) AppID() string               { return a.appID }
func (a *App) DisplayName() string          { return a.displayName }
func (a *App) Enabled() bool                { return a.enabled }
func (a *App) TargetUserID() string         { return a.targetUserID }
func (a *App) SkewSeconds() int             { return a.skewSeconds }
func (a *App) ReplayWindowSeconds() int     { return a.replayWindowSeconds }
func (a *App) AllowedRoutes() []string      { return append([]string{}, a.allowedRoutes...) }
func (a *App) AllowedTeamIDs() []string     { return append([]string{}, a.allowedTeamIDs...) }
func (a *App) AllowedChannelIDs() []string  { return append([]string{}, a.allowedChannelIDs...) }

// Mutation methods — validate before changing state.
func (a *App) Rename(displayName string) error {
	if displayName == "" {
		return fmt.Errorf("display_name is required: %w", ErrInvalidApp)
	}
	a.displayName = displayName
	return nil
}
func (a *App) SetEnabled(enabled bool)     { a.enabled = enabled }
func (a *App) SetTargetUser(id string) error {
	if id == "" {
		return fmt.Errorf("target_user_id is required: %w", ErrInvalidApp)
	}
	a.targetUserID = id
	return nil
}
func (a *App) RotateSecret(secret []byte) error {
	if len(secret) == 0 {
		return fmt.Errorf("secret must not be empty: %w", ErrInvalidApp)
	}
	a.secret = append([]byte{}, secret...)
	return nil
}
func (a *App) SetAllowedRoutes(routes []string) error {
	if len(routes) == 0 {
		return fmt.Errorf("at least one allowed_route is required: %w", ErrInvalidApp)
	}
	a.allowedRoutes = append([]string{}, routes...)
	return nil
}
func (a *App) SetAllowedTeams(ids []string) error {
	a.allowedTeamIDs = append([]string{}, ids...)
	return nil
}
func (a *App) SetAllowedChannels(ids []string) error {
	a.allowedChannelIDs = append([]string{}, ids...)
	return nil
}
func (a *App) SetTiming(skewSeconds, replayWindowSeconds int) error {
	if skewSeconds <= 0 || replayWindowSeconds <= 0 {
		return fmt.Errorf("skew_seconds and replay_window_seconds must be positive: %w", ErrInvalidApp)
	}
	a.skewSeconds = skewSeconds
	a.replayWindowSeconds = replayWindowSeconds
	return nil
}

// Data returns all fields including secret for storage round-trips.
func (a *App) Data() AppConfig {
	return AppConfig{
		AppID:               a.appID,
		DisplayName:         a.displayName,
		Enabled:             a.enabled,
		TargetUserID:        a.targetUserID,
		Secret:              append([]byte{}, a.secret...),
		AllowedRoutes:       append([]string{}, a.allowedRoutes...),
		AllowedTeamIDs:      append([]string{}, a.allowedTeamIDs...),
		AllowedChannelIDs:   append([]string{}, a.allowedChannelIDs...),
		SkewSeconds:         a.skewSeconds,
		ReplayWindowSeconds: a.replayWindowSeconds,
	}
}

// AppRepository is the storage port. Interface defined here (consumer side);
// implemented in adapters/kvstore.
type AppRepository interface {
	Get(ctx context.Context, appID string) (*App, error)
	Save(ctx context.Context, app *App) error
	Delete(ctx context.Context, appID string) error
	List(ctx context.Context) ([]*App, error)
}
```

- [ ] **Step 5: Run tests**

```bash
cd server && go test ./domain/... -run TestNewApp -v
```

Expected: all `TestNewApp_*` and `TestApp_*` pass.

- [ ] **Step 6: Commit**

```bash
git add server/domain/errors.go server/domain/app.go server/domain/app_test.go
git commit -m "feat: domain errors and App type with unexported fields and validated mutations"
```

---

## Task 3: Envelope types and ValidateEnvelope

**Files:**
- Create: `server/domain/types.go`
- Create: `server/domain/replay.go`
- Create: `server/domain/sign.go`
- Create: `server/domain/sign_test.go`

- [ ] **Step 1: Write failing ValidateEnvelope tests**

`server/domain/sign_test.go`:
```go
package domain_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func TestValidateEnvelope_Valid(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1_000_000, 0)
	env := buildSignedEnvelope(t, app, now, "chat.answer")
	require.NoError(t, domain.ValidateEnvelope(env, app, now))
}

func TestValidateEnvelope_WrongProtocol(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1_000_000, 0)
	env := buildSignedEnvelope(t, app, now, "chat.answer")
	env.Protocol = "wrong"
	assert.ErrorIs(t, domain.ValidateEnvelope(env, app, now), domain.ErrSignatureInvalid)
}

func TestValidateEnvelope_Expired(t *testing.T) {
	app := mustNewApp(t)
	issuedAt := time.Unix(1_000_000, 0)
	env := buildSignedEnvelope(t, app, issuedAt, "chat.answer")
	// expires_at = issuedAt+300; now = issuedAt+700 → expired
	now := issuedAt.Add(700 * time.Second)
	assert.ErrorIs(t, domain.ValidateEnvelope(env, app, now), domain.ErrExpired)
}

func TestValidateEnvelope_NotYetValid(t *testing.T) {
	app := mustNewApp(t)
	issuedAt := time.Unix(1_000_000, 0)
	env := buildSignedEnvelope(t, app, issuedAt, "chat.answer")
	// now is 400s before issuedAt, beyond default skew of 300s
	now := issuedAt.Add(-400 * time.Second)
	assert.ErrorIs(t, domain.ValidateEnvelope(env, app, now), domain.ErrExpired)
}

func TestValidateEnvelope_BadSignature(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1_000_000, 0)
	env := buildSignedEnvelope(t, app, now, "chat.answer")
	env.Sig = "deadbeefdeadbeef"
	assert.ErrorIs(t, domain.ValidateEnvelope(env, app, now), domain.ErrSignatureInvalid)
}

func TestValidateEnvelope_RouteNotAllowed(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1_000_000, 0)
	env := buildSignedEnvelope(t, app, now, "chat.answer")
	env.Route = "unknown.route"
	// re-sign with modified route
	env.Sig = domain.ComputeSig([]byte("secret"), env)
	assert.ErrorIs(t, domain.ValidateEnvelope(env, app, now), domain.ErrRouteNotAllowed)
}

func TestValidateEnvelope_PayloadHashMismatch(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1_000_000, 0)
	env := buildSignedEnvelope(t, app, now, "chat.answer")
	env.PayloadSHA256 = "badhash"
	env.Sig = domain.ComputeSig([]byte("secret"), env)
	assert.ErrorIs(t, domain.ValidateEnvelope(env, app, now), domain.ErrSignatureInvalid)
}

func TestValidateEnvelope_ExpectsResponseTrue(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1_000_000, 0)
	env := buildSignedEnvelope(t, app, now, "chat.answer")
	env.ExpectsResponse = true
	env.Sig = domain.ComputeSig([]byte("secret"), env)
	assert.ErrorIs(t, domain.ValidateEnvelope(env, app, now), domain.ErrSignatureInvalid)
}

func TestValidateEnvelope_RejectsLevel2ReservedFields(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1_000_000, 0)
	reserved := []string{
		"reply_to",
		"deadline_ms",
		"request_method",
		"request_path",
		"request_headers",
		"request_body_sha256",
		"response_mode",
	}

	for _, field := range reserved {
		t.Run(field, func(t *testing.T) {
			env := buildSignedEnvelope(t, app, now, "chat.answer")
			env.ReservedFields = map[string]json.RawMessage{
				field: json.RawMessage(`"reserved"`),
			}
			assert.ErrorIs(t, domain.ValidateEnvelope(env, app, now), domain.ErrSignatureInvalid)
		})
	}
}

func TestParseEnvelope_RoundTrip(t *testing.T) {
	raw := []byte(`{
		"protocol":"mattermost.socket_mode","version":1,
		"app_id":"app","route":"r","envelope_id":"eid",
		"target_user_id":"uid","issued_at":1000000,"expires_at":1000300,
		"expects_response":false,"payload":{"k":"v"},
		"payload_sha256":"abc","sig":"xyz"
	}`)
	env, err := domain.ParseEnvelope(raw)
	require.NoError(t, err)
	assert.Equal(t, "mattermost.socket_mode", env.Protocol)
	assert.Equal(t, 1, env.Version)
	assert.Equal(t, time.Unix(1000000, 0), env.IssuedAt)
	assert.Equal(t, time.Unix(1000300, 0), env.ExpiresAt)
}

func TestParseEnvelope_AllowsNullReservedFields(t *testing.T) {
	raw := []byte(`{
		"protocol":"mattermost.socket_mode","version":1,
		"app_id":"app","route":"r","envelope_id":"eid",
		"target_user_id":"uid","issued_at":1000000,"expires_at":1000300,
		"expects_response":false,"payload":{"k":"v"},
		"payload_sha256":"abc","sig":"xyz",
		"reply_to": null
	}`)
	env, err := domain.ParseEnvelope(raw)
	require.NoError(t, err)
	assert.Empty(t, env.ReservedFields)
}

func TestParseEnvelope_CapturesNonNullReservedFields(t *testing.T) {
	raw := []byte(`{
		"protocol":"mattermost.socket_mode","version":1,
		"app_id":"app","route":"r","envelope_id":"eid",
		"target_user_id":"uid","issued_at":1000000,"expires_at":1000300,
		"expects_response":false,"payload":{"k":"v"},
		"payload_sha256":"abc","sig":"xyz",
		"reply_to": "abc"
	}`)
	env, err := domain.ParseEnvelope(raw)
	require.NoError(t, err)
	assert.Contains(t, env.ReservedFields, "reply_to")
}

// helpers shared with app_test.go — note: mustNewApp is already defined in app_test.go,
// but both test files are in package domain_test, so it's shared automatically.

func buildSignedEnvelope(t *testing.T, app *domain.App, now time.Time, route string) *domain.Envelope {
	t.Helper()
	payload := json.RawMessage(`{"key":"value"}`)
	env := &domain.Envelope{
		Protocol:        "mattermost.socket_mode",
		Version:         1,
		AppID:           app.AppID(),
		Route:           route,
		EnvelopeID:      "test-envelope-001",
		TargetUserID:    app.TargetUserID(),
		IssuedAt:        now,
		ExpiresAt:       now.Add(300 * time.Second),
		ExpectsResponse: false,
		Payload:         payload,
		PayloadSHA256:   domain.SHA256Hex(payload),
	}
	env.Sig = domain.ComputeSig([]byte("secret"), env)
	return env
}
```

- [ ] **Step 2: Run — expect compile failure**

```bash
cd server && go test ./domain/... 2>&1 | head -5
```

- [ ] **Step 3: Create server/domain/types.go**

```go
package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"time"
)

// Envelope is the signed action payload received from the HTTP action ingress.
type Envelope struct {
	Protocol        string
	Version         int
	AppID           string
	Route           string
	EnvelopeID      string
	TargetUserID    string
	IssuedAt        time.Time
	ExpiresAt       time.Time
	ExpectsResponse bool
	Payload         json.RawMessage
	PayloadSHA256   string
	Sig             string
	ReservedFields  map[string]json.RawMessage
}

type envelopeWire struct {
	Protocol        string          `json:"protocol"`
	Version         int             `json:"version"`
	AppID           string          `json:"app_id"`
	Route           string          `json:"route"`
	EnvelopeID      string          `json:"envelope_id"`
	TargetUserID    string          `json:"target_user_id"`
	IssuedAt        int64           `json:"issued_at"`
	ExpiresAt       int64           `json:"expires_at"`
	ExpectsResponse bool            `json:"expects_response"`
	Payload         json.RawMessage `json:"payload"`
	PayloadSHA256   string          `json:"payload_sha256"`
	Sig             string          `json:"sig"`
}

// ParseEnvelope parses the JSON bytes from integration.context into an Envelope.
func ParseEnvelope(data []byte) (*Envelope, error) {
	var w envelopeWire
	if err := json.Unmarshal(data, &w); err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	reserved := map[string]json.RawMessage{}
	for _, field := range []string{
		"reply_to",
		"deadline_ms",
		"request_method",
		"request_path",
		"request_headers",
		"request_body_sha256",
		"response_mode",
	} {
		value, ok := raw[field]
		if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			continue
		}
		reserved[field] = append(json.RawMessage(nil), value...)
	}
	if len(reserved) == 0 {
		reserved = nil
	}
	return &Envelope{
		Protocol:        w.Protocol,
		Version:         w.Version,
		AppID:           w.AppID,
		Route:           w.Route,
		EnvelopeID:      w.EnvelopeID,
		TargetUserID:    w.TargetUserID,
		IssuedAt:        time.Unix(w.IssuedAt, 0).UTC(),
		ExpiresAt:       time.Unix(w.ExpiresAt, 0).UTC(),
		ExpectsResponse: w.ExpectsResponse,
		Payload:         w.Payload,
		PayloadSHA256:   w.PayloadSHA256,
		Sig:             w.Sig,
		ReservedFields:  reserved,
	}, nil
}

// ActionRequest is created by the HTTP port from the Mattermost action body.
type ActionRequest struct {
	Envelope  *Envelope
	TeamID    string
	ChannelID string
	PostID    string
	UserID    string
	UserName  string
}

// ActionEvent is what gets published to the target user's WebSocket session.
// Excludes Sig and secret material.
type ActionEvent struct {
	EnvelopeID      string
	AppID           string
	Route           string
	IssuedAt        time.Time
	ExpiresAt       time.Time
	ExpectsResponse bool
	Payload         json.RawMessage
	PayloadSHA256   string
	Mattermost      MattermostActionContext
}

// MattermostActionContext carries the Mattermost-side metadata from the click event.
type MattermostActionContext struct {
	TeamID    string
	ChannelID string
	PostID    string
	UserID    string
	UserName  string
}

// ReplayCache tracks accepted envelope IDs within their expiry window.
type ReplayCache interface {
	Seen(ctx context.Context, appID, envelopeID string) (bool, error)
	Mark(ctx context.Context, appID, envelopeID string, expiry time.Time) error
}
```

- [ ] **Step 4: Create server/domain/sign.go**

```go
package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// SHA256Hex returns the hex-encoded SHA-256 hash of data. Used by signing clients
// to compute payload_sha256 and by ValidateEnvelope to verify it.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ComputeSig builds the canonical signing string and returns the hex-encoded
// HMAC-SHA256 over it. Used by signing clients and tests; the plugin only calls
// ValidateEnvelope.
func ComputeSig(secret []byte, env *Envelope) string {
	canonical := canonicalString(env)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

func canonicalString(env *Envelope) string {
	lines := []string{
		"mattermost.socket_mode.v1",
		"app_id:" + env.AppID,
		"route:" + env.Route,
		"envelope_id:" + env.EnvelopeID,
		"target_user_id:" + env.TargetUserID,
		fmt.Sprintf("issued_at:%d", env.IssuedAt.Unix()),
		fmt.Sprintf("expires_at:%d", env.ExpiresAt.Unix()),
		"expects_response:false",
		"payload_sha256:" + env.PayloadSHA256,
	}
	return strings.Join(lines, "\n")
}

// ValidateEnvelope validates all fields of env against app at the given clock time.
// Returns a typed domain error on any failure.
func ValidateEnvelope(env *Envelope, app *App, now time.Time) error {
	if env.Protocol != "mattermost.socket_mode" || env.Version != 1 {
		return ErrSignatureInvalid
	}
	if env.ExpectsResponse {
		return ErrSignatureInvalid // Level 1 must be false
	}
	if len(env.ReservedFields) > 0 {
		return ErrSignatureInvalid // Level 2 fields must be omitted or null
	}

	// Route allowlist (checked before sig so route errors are explicit)
	allowed := false
	for _, r := range app.allowedRoutes {
		if r == env.Route {
			allowed = true
			break
		}
	}
	if !allowed {
		return ErrRouteNotAllowed
	}

	if env.TargetUserID != app.targetUserID {
		return ErrSignatureInvalid
	}

	// Time window
	earliest := env.IssuedAt.Add(-time.Duration(app.skewSeconds) * time.Second)
	if now.Before(earliest) || now.After(env.ExpiresAt) {
		return ErrExpired
	}

	// Payload integrity
	if SHA256Hex(env.Payload) != env.PayloadSHA256 {
		return ErrSignatureInvalid
	}

	// Signature (constant-time)
	expected := ComputeSig(app.secret, env)
	if !hmac.Equal([]byte(expected), []byte(env.Sig)) {
		return ErrSignatureInvalid
	}

	return nil
}
```

- [ ] **Step 5: Run tests**

```bash
cd server && go test ./domain/... -v 2>&1 | tail -20
```

Expected: all tests pass.

- [ ] **Step 6: Commit**

```bash
git add server/domain/types.go server/domain/replay.go server/domain/sign.go server/domain/sign_test.go
git commit -m "feat: domain Envelope types, ReplayCache interface, ValidateEnvelope with HMAC"
```

Note: `server/domain/replay.go` is now part of `types.go` — `ReplayCache` is defined there. You can skip creating a separate `replay.go`.

---

## Task 4: Application scaffold and mock helpers

**Files:**
- Create: `server/app/application.go`
- Create: `server/app/mocks_test.go`

- [ ] **Step 1: Create server/app/application.go**

```go
package app

import (
	"context"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

// Application is passed to every port. Ports call Commands or Queries;
// they never import adapters directly.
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

// Handler interfaces — one per use case.

type RegisterAppHandler interface {
	Handle(ctx context.Context, cmd RegisterAppCommand) error
}
type UpdateAppHandler interface {
	Handle(ctx context.Context, cmd UpdateAppCommand) error
}
type DeleteAppHandler interface {
	Handle(ctx context.Context, cmd DeleteAppCommand) error
}
type ForwardActionHandler interface {
	Handle(ctx context.Context, cmd ForwardActionCommand) error
}
type GetAppHandler interface {
	Handle(ctx context.Context, appID string) (*AppView, error)
}
type ListAppsHandler interface {
	Handle(ctx context.Context) ([]*AppView, error)
}

// WebSocketPublisher is the outbound port for delivering events to the target user.
// Defined here (consumer side); implemented in ports/websocket.
type WebSocketPublisher interface {
	Publish(ctx context.Context, userID string, event *domain.ActionEvent) error
}
```

- [ ] **Step 2: Create server/app/mocks_test.go**

```go
package app_test

import (
	"context"
	"time"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

// mockRepo is a hand-written mock of domain.AppRepository.
type mockRepo struct {
	apps    map[string]*domain.App
	saveErr error
	getErr  error
	delErr  error
}

func newMockRepo() *mockRepo {
	return &mockRepo{apps: map[string]*domain.App{}}
}

func (m *mockRepo) Get(_ context.Context, appID string) (*domain.App, error) {
	if m.getErr != nil {
		return nil, m.getErr
	}
	a, ok := m.apps[appID]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return a, nil
}

func (m *mockRepo) Save(_ context.Context, app *domain.App) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	m.apps[app.AppID()] = app
	return nil
}

func (m *mockRepo) Delete(_ context.Context, appID string) error {
	if m.delErr != nil {
		return m.delErr
	}
	if _, ok := m.apps[appID]; !ok {
		return domain.ErrNotFound
	}
	delete(m.apps, appID)
	return nil
}

func (m *mockRepo) List(_ context.Context) ([]*domain.App, error) {
	out := make([]*domain.App, 0, len(m.apps))
	for _, a := range m.apps {
		out = append(out, a)
	}
	return out, nil
}

// mockReplay is a hand-written mock of domain.ReplayCache.
type mockReplay struct {
	seen    map[string]bool
	seenErr error
	markErr error
}

func newMockReplay() *mockReplay {
	return &mockReplay{seen: map[string]bool{}}
}

func (m *mockReplay) Seen(_ context.Context, appID, envelopeID string) (bool, error) {
	if m.seenErr != nil {
		return false, m.seenErr
	}
	return m.seen[appID+"|"+envelopeID], nil
}

func (m *mockReplay) Mark(_ context.Context, appID, envelopeID string, _ time.Time) error {
	if m.markErr != nil {
		return m.markErr
	}
	m.seen[appID+"|"+envelopeID] = true
	return nil
}

// mockPublisher is a hand-written mock of app.WebSocketPublisher.
type mockPublisher struct {
	published []*domain.ActionEvent
	err       error
}

func (m *mockPublisher) Publish(_ context.Context, _ string, event *domain.ActionEvent) error {
	if m.err != nil {
		return m.err
	}
	m.published = append(m.published, event)
	return nil
}

// helpers

func mustApp(appID string, secret []byte, routes []string) *domain.App {
	a, err := domain.NewApp(domain.AppConfig{
		AppID: appID, Secret: secret, AllowedRoutes: routes,
		TargetUserID: "target-user",
	})
	if err != nil {
		panic(err)
	}
	return a
}
```

- [ ] **Step 3: Verify compile**

```bash
cd server && go build ./app/...
```

Expected: no errors (no test files imported yet so the mocks won't conflict).

- [ ] **Step 4: Commit**

```bash
git add server/app/application.go server/app/mocks_test.go
git commit -m "feat: app layer scaffold — Application struct, handler interfaces, WebSocketPublisher, test mocks"
```

---

## Task 5: RegisterApp, UpdateApp, DeleteApp commands

**Files:**
- Create: `server/app/register_app.go` + `register_app_test.go`
- Create: `server/app/update_app.go` + `update_app_test.go`
- Create: `server/app/delete_app.go` + `delete_app_test.go`

- [ ] **Step 1: Write failing tests**

`server/app/register_app_test.go`:
```go
package app_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func TestRegisterApp_Valid(t *testing.T) {
	repo := newMockRepo()
	h := app.NewRegisterAppHandler(repo)
	err := h.Handle(context.Background(), app.RegisterAppCommand{
		AppID: "app1", TargetUserID: "target-user", Secret: []byte("secret"), AllowedRoutes: []string{"r"},
	})
	require.NoError(t, err)
	saved, err := repo.Get(context.Background(), "app1")
	require.NoError(t, err)
	assert.Equal(t, "app1", saved.AppID())
}

func TestRegisterApp_InvalidConfig(t *testing.T) {
	h := app.NewRegisterAppHandler(newMockRepo())
	err := h.Handle(context.Background(), app.RegisterAppCommand{}) // missing AppID
	assert.ErrorIs(t, err, domain.ErrInvalidApp)
}

func TestRegisterApp_MissingTargetUser(t *testing.T) {
	h := app.NewRegisterAppHandler(newMockRepo())
	err := h.Handle(context.Background(), app.RegisterAppCommand{
		AppID: "app1", Secret: []byte("s"), AllowedRoutes: []string{"r"},
	})
	assert.ErrorIs(t, err, domain.ErrInvalidApp)
}

func TestRegisterApp_DuplicateID(t *testing.T) {
	repo := newMockRepo()
	h := app.NewRegisterAppHandler(repo)
	cmd := app.RegisterAppCommand{
		AppID: "app1", TargetUserID: "target-user", Secret: []byte("s"), AllowedRoutes: []string{"r"},
	}
	require.NoError(t, h.Handle(context.Background(), cmd))
	// second registration with same ID should fail
	err := h.Handle(context.Background(), cmd)
	assert.Error(t, err)
}
```

`server/app/update_app_test.go`:
```go
package app_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func TestUpdateApp_Valid(t *testing.T) {
	repo := newMockRepo()
	_ = repo.Save(context.Background(), mustApp("app1", []byte("oldsec"), []string{"r"}))
	h := app.NewUpdateAppHandler(repo)
	err := h.Handle(context.Background(), app.UpdateAppCommand{
		AppID:         "app1",
		DisplayName:   "Updated",
		Enabled:       true,
		TargetUserID:  "newuser",
		AllowedRoutes: []string{"r", "s"},
	})
	require.NoError(t, err)
	a, _ := repo.Get(context.Background(), "app1")
	assert.Equal(t, "Updated", a.DisplayName())
	assert.Equal(t, "newuser", a.TargetUserID())
}

func TestUpdateApp_NotFound(t *testing.T) {
	h := app.NewUpdateAppHandler(newMockRepo())
	err := h.Handle(context.Background(), app.UpdateAppCommand{AppID: "missing"})
	assert.ErrorIs(t, err, domain.ErrNotFound)
}
```

`server/app/delete_app_test.go`:
```go
package app_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func TestDeleteApp_Valid(t *testing.T) {
	repo := newMockRepo()
	_ = repo.Save(context.Background(), mustApp("app1", []byte("s"), []string{"r"}))
	h := app.NewDeleteAppHandler(repo)
	require.NoError(t, h.Handle(context.Background(), "app1"))
	_, err := repo.Get(context.Background(), "app1")
	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func TestDeleteApp_NotFound(t *testing.T) {
	h := app.NewDeleteAppHandler(newMockRepo())
	assert.ErrorIs(t, h.Handle(context.Background(), "missing"), domain.ErrNotFound)
}
```

- [ ] **Step 2: Run — expect failures**

```bash
cd server && go test ./app/... 2>&1 | head -10
```

- [ ] **Step 3: Create server/app/register_app.go**

```go
package app

import (
	"context"
	"fmt"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

type RegisterAppCommand struct {
	AppID               string
	DisplayName         string
	Enabled             bool
	TargetUserID        string
	Secret              []byte
	AllowedRoutes       []string
	AllowedTeamIDs      []string
	AllowedChannelIDs   []string
	SkewSeconds         int
	ReplayWindowSeconds int
}

type registerAppHandler struct{ repo domain.AppRepository }

func NewRegisterAppHandler(repo domain.AppRepository) RegisterAppHandler {
	return &registerAppHandler{repo: repo}
}

func (h *registerAppHandler) Handle(ctx context.Context, cmd RegisterAppCommand) error {
	// Fail if app ID already exists
	if _, err := h.repo.Get(ctx, cmd.AppID); err == nil {
		return fmt.Errorf("app %q already registered", cmd.AppID)
	}
	app, err := domain.NewApp(domain.AppConfig{
		AppID:               cmd.AppID,
		DisplayName:         cmd.DisplayName,
		Enabled:             cmd.Enabled,
		TargetUserID:        cmd.TargetUserID,
		Secret:              cmd.Secret,
		AllowedRoutes:       cmd.AllowedRoutes,
		AllowedTeamIDs:      cmd.AllowedTeamIDs,
		AllowedChannelIDs:   cmd.AllowedChannelIDs,
		SkewSeconds:         cmd.SkewSeconds,
		ReplayWindowSeconds: cmd.ReplayWindowSeconds,
	})
	if err != nil {
		return err
	}
	return h.repo.Save(ctx, app)
}
```

- [ ] **Step 4: Create server/app/update_app.go**

```go
package app

import (
	"context"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

type UpdateAppCommand struct {
	AppID               string
	DisplayName         string
	Enabled             bool
	TargetUserID        string
	Secret              []byte // nil = keep current
	AllowedRoutes       []string
	AllowedTeamIDs      []string
	AllowedChannelIDs   []string
	SkewSeconds         int
	ReplayWindowSeconds int
}

type updateAppHandler struct{ repo domain.AppRepository }

func NewUpdateAppHandler(repo domain.AppRepository) UpdateAppHandler {
	return &updateAppHandler{repo: repo}
}

func (h *updateAppHandler) Handle(ctx context.Context, cmd UpdateAppCommand) error {
	a, err := h.repo.Get(ctx, cmd.AppID)
	if err != nil {
		return err
	}
	if cmd.DisplayName != "" {
		if err := a.Rename(cmd.DisplayName); err != nil {
			return err
		}
	}
	a.SetEnabled(cmd.Enabled)
	if cmd.TargetUserID != "" {
		if err := a.SetTargetUser(cmd.TargetUserID); err != nil {
			return err
		}
	}
	if len(cmd.Secret) > 0 {
		if err := a.RotateSecret(cmd.Secret); err != nil {
			return err
		}
	}
	if len(cmd.AllowedRoutes) > 0 {
		if err := a.SetAllowedRoutes(cmd.AllowedRoutes); err != nil {
			return err
		}
	}
	if err := a.SetAllowedTeams(cmd.AllowedTeamIDs); err != nil {
		return err
	}
	if err := a.SetAllowedChannels(cmd.AllowedChannelIDs); err != nil {
		return err
	}
	if cmd.SkewSeconds > 0 || cmd.ReplayWindowSeconds > 0 {
		skew := cmd.SkewSeconds
		if skew == 0 {
			skew = a.SkewSeconds()
		}
		replay := cmd.ReplayWindowSeconds
		if replay == 0 {
			replay = a.ReplayWindowSeconds()
		}
		if err := a.SetTiming(skew, replay); err != nil {
			return err
		}
	}
	return h.repo.Save(ctx, a)
}
```

- [ ] **Step 5: Create server/app/delete_app.go**

```go
package app

import (
	"context"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

type deleteAppHandler struct{ repo domain.AppRepository }

func NewDeleteAppHandler(repo domain.AppRepository) DeleteAppHandler {
	return &deleteAppHandler{repo: repo}
}

func (h *deleteAppHandler) Handle(ctx context.Context, appID string) error {
	if _, err := h.repo.Get(ctx, appID); err != nil {
		return err
	}
	return h.repo.Delete(ctx, appID)
}
```

Note: `DeleteAppCommand` is just a `string` (appID). Update `DeleteAppHandler` interface signature in `application.go` to `Handle(ctx context.Context, appID string) error`.

- [ ] **Step 6: Run tests**

```bash
cd server && go test ./app/... -run "TestRegisterApp|TestUpdateApp|TestDeleteApp" -v
```

Expected: all pass.

- [ ] **Step 7: Commit**

```bash
git add server/app/register_app.go server/app/register_app_test.go \
        server/app/update_app.go server/app/update_app_test.go \
        server/app/delete_app.go server/app/delete_app_test.go
git commit -m "feat: RegisterApp, UpdateApp, DeleteApp command handlers"
```

---

## Task 6: GetApp, ListApps queries and AppView

**Files:**
- Create: `server/app/get_app.go` + `get_app_test.go`
- Create: `server/app/list_apps.go` + `list_apps_test.go`

- [ ] **Step 1: Write failing tests**

`server/app/get_app_test.go`:
```go
package app_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func TestGetApp_ReturnsView(t *testing.T) {
	repo := newMockRepo()
	_ = repo.Save(context.Background(), mustApp("app1", []byte("sec"), []string{"r"}))
	h := app.NewGetAppHandler(repo)
	view, err := h.Handle(context.Background(), "app1")
	require.NoError(t, err)
	assert.Equal(t, "app1", view.AppID)
	assertNoSecretFields(t, view)
}

func TestGetApp_NotFound(t *testing.T) {
	h := app.NewGetAppHandler(newMockRepo())
	_, err := h.Handle(context.Background(), "missing")
	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func TestListApps_OmitsSecret(t *testing.T) {
	repo := newMockRepo()
	_ = repo.Save(context.Background(), mustApp("a1", []byte("s1"), []string{"r"}))
	_ = repo.Save(context.Background(), mustApp("a2", []byte("s2"), []string{"r"}))
	h := app.NewListAppsHandler(repo)
	views, err := h.Handle(context.Background())
	require.NoError(t, err)
	assert.Len(t, views, 2)
	for _, v := range views {
		assertNoSecretFields(t, v)
	}
}

func assertNoSecretFields(t *testing.T, v interface{}) {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	var fields map[string]interface{}
	require.NoError(t, json.Unmarshal(data, &fields))
	assert.NotContains(t, fields, "secret")
	assert.NotContains(t, fields, "Secret")
	assert.NotContains(t, fields, "sig")
	assert.NotContains(t, fields, "signature")
}
```

- [ ] **Step 2: Create server/app/get_app.go**

```go
package app

import (
	"context"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

// AppView is the read-side DTO. Secret is intentionally absent.
type AppView struct {
	AppID               string   `json:"app_id"`
	DisplayName         string   `json:"display_name"`
	Enabled             bool     `json:"enabled"`
	TargetUserID        string   `json:"target_user_id"`
	AllowedRoutes       []string `json:"allowed_routes"`
	AllowedTeamIDs      []string `json:"allowed_team_ids"`
	AllowedChannelIDs   []string `json:"allowed_channel_ids"`
	SkewSeconds         int      `json:"skew_seconds"`
	ReplayWindowSeconds int      `json:"replay_window_seconds"`
}

func toView(a *domain.App) *AppView {
	return &AppView{
		AppID:               a.AppID(),
		DisplayName:         a.DisplayName(),
		Enabled:             a.Enabled(),
		TargetUserID:        a.TargetUserID(),
		AllowedRoutes:       a.AllowedRoutes(),
		AllowedTeamIDs:      a.AllowedTeamIDs(),
		AllowedChannelIDs:   a.AllowedChannelIDs(),
		SkewSeconds:         a.SkewSeconds(),
		ReplayWindowSeconds: a.ReplayWindowSeconds(),
	}
}

type getAppHandler struct{ repo domain.AppRepository }

func NewGetAppHandler(repo domain.AppRepository) GetAppHandler {
	return &getAppHandler{repo: repo}
}

func (h *getAppHandler) Handle(ctx context.Context, appID string) (*AppView, error) {
	a, err := h.repo.Get(ctx, appID)
	if err != nil {
		return nil, err
	}
	return toView(a), nil
}
```

- [ ] **Step 3: Create server/app/list_apps.go**

```go
package app

import (
	"context"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

type listAppsHandler struct{ repo domain.AppRepository }

func NewListAppsHandler(repo domain.AppRepository) ListAppsHandler {
	return &listAppsHandler{repo: repo}
}

func (h *listAppsHandler) Handle(ctx context.Context) ([]*AppView, error) {
	apps, err := h.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	views := make([]*AppView, len(apps))
	for i, a := range apps {
		views[i] = toView(a)
	}
	return views, nil
}
```

- [ ] **Step 4: Run tests**

```bash
cd server && go test ./app/... -run "TestGetApp|TestListApps" -v
```

Expected: all pass.

- [ ] **Step 5: Commit**

```bash
git add server/app/get_app.go server/app/get_app_test.go \
        server/app/list_apps.go server/app/list_apps_test.go
git commit -m "feat: GetApp and ListApps query handlers with AppView DTO (Secret omitted)"
```

---

## Task 7: ForwardAction command

**Files:**
- Create: `server/app/forward_action.go` + `forward_action_test.go`

- [ ] **Step 1: Write failing tests**

`server/app/forward_action_test.go`:
```go
package app_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func buildForwardCmd(appID string, secret []byte, route string, now time.Time) app.ForwardActionCommand {
	payload := json.RawMessage(`{"k":"v"}`)
	env := &domain.Envelope{
		Protocol:      "mattermost.socket_mode",
		Version:       1,
		AppID:         appID,
		Route:         route,
		EnvelopeID:    "env-001",
		TargetUserID:  "target-user",
		IssuedAt:      now,
		ExpiresAt:     now.Add(300 * time.Second),
		Payload:       payload,
		PayloadSHA256: domain.SHA256Hex(payload),
	}
	env.Sig = domain.ComputeSig(secret, env)
	return app.ForwardActionCommand{
		Request: &domain.ActionRequest{
			Envelope:  env,
			TeamID:    "team1",
			ChannelID: "chan1",
			PostID:    "post1",
			UserID:    "user1",
			UserName:  "alice",
		},
		Now: now,
	}
}

func TestForwardAction_HappyPath(t *testing.T) {
	secret := []byte("secret")
	repo := newMockRepo()
	a := mustApp("app1", secret, []string{"r"})
	_ = repo.Save(context.Background(), a)
	replay := newMockReplay()
	pub := &mockPublisher{}
	h := app.NewForwardActionHandler(repo, replay, pub)

	cmd := buildForwardCmd("app1", secret, "r", time.Now())
	require.NoError(t, h.Handle(context.Background(), cmd))
	require.Len(t, pub.published, 1)
	assert.Equal(t, "env-001", pub.published[0].EnvelopeID)
	assert.Equal(t, "team1", pub.published[0].Mattermost.TeamID)
}

func TestForwardAction_AppNotFound(t *testing.T) {
	h := app.NewForwardActionHandler(newMockRepo(), newMockReplay(), &mockPublisher{})
	cmd := buildForwardCmd("missing", []byte("s"), "r", time.Now())
	assert.ErrorIs(t, h.Handle(context.Background(), cmd), domain.ErrNotFound)
}

func TestForwardAction_AppDisabled(t *testing.T) {
	repo := newMockRepo()
	a := mustApp("app1", []byte("secret"), []string{"r"})
	a.SetEnabled(false)
	_ = repo.Save(context.Background(), a)
	h := app.NewForwardActionHandler(repo, newMockReplay(), &mockPublisher{})
	cmd := buildForwardCmd("app1", []byte("secret"), "r", time.Now())
	assert.ErrorIs(t, h.Handle(context.Background(), cmd), domain.ErrAppDisabled)
}

func TestForwardAction_Replayed(t *testing.T) {
	secret := []byte("secret")
	repo := newMockRepo()
	_ = repo.Save(context.Background(), mustApp("app1", secret, []string{"r"}))
	replay := newMockReplay()
	replay.seen["app1|env-001"] = true // pre-mark as seen
	h := app.NewForwardActionHandler(repo, replay, &mockPublisher{})
	cmd := buildForwardCmd("app1", secret, "r", time.Now())
	assert.ErrorIs(t, h.Handle(context.Background(), cmd), domain.ErrReplayed)
}

func TestForwardAction_TeamNotAllowed(t *testing.T) {
	secret := []byte("secret")
	repo := newMockRepo()
	a := mustApp("app1", secret, []string{"r"})
	_ = a.SetAllowedTeams([]string{"allowed-team"})
	_ = repo.Save(context.Background(), a)
	h := app.NewForwardActionHandler(repo, newMockReplay(), &mockPublisher{})
	cmd := buildForwardCmd("app1", secret, "r", time.Now())
	cmd.Request.TeamID = "wrong-team"
	assert.ErrorIs(t, h.Handle(context.Background(), cmd), domain.ErrTeamNotAllowed)
}

func TestForwardAction_ChannelNotAllowed(t *testing.T) {
	secret := []byte("secret")
	repo := newMockRepo()
	a := mustApp("app1", secret, []string{"r"})
	_ = a.SetAllowedChannels([]string{"allowed-chan"})
	_ = repo.Save(context.Background(), a)
	h := app.NewForwardActionHandler(repo, newMockReplay(), &mockPublisher{})
	cmd := buildForwardCmd("app1", secret, "r", time.Now())
	cmd.Request.ChannelID = "wrong-chan"
	assert.ErrorIs(t, h.Handle(context.Background(), cmd), domain.ErrChannelNotAllowed)
}
```

- [ ] **Step 2: Run — expect compile failure**

```bash
cd server && go test ./app/... 2>&1 | head -5
```

- [ ] **Step 3: Create server/app/forward_action.go**

```go
package app

import (
	"context"
	"time"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

type ForwardActionCommand struct {
	Request *domain.ActionRequest
	Now     time.Time // injectable for tests; production code passes time.Now()
}

type forwardActionHandler struct {
	repo      domain.AppRepository
	replay    domain.ReplayCache
	publisher WebSocketPublisher
}

func NewForwardActionHandler(repo domain.AppRepository, replay domain.ReplayCache, pub WebSocketPublisher) ForwardActionHandler {
	return &forwardActionHandler{repo: repo, replay: replay, publisher: pub}
}

func (h *forwardActionHandler) Handle(ctx context.Context, cmd ForwardActionCommand) error {
	req := cmd.Request
	env := req.Envelope

	a, err := h.repo.Get(ctx, env.AppID)
	if err != nil {
		return err
	}
	if !a.Enabled() {
		return domain.ErrAppDisabled
	}
	if err := domain.ValidateEnvelope(env, a, cmd.Now); err != nil {
		return err
	}

	// Team allowlist check
	if teams := a.AllowedTeamIDs(); len(teams) > 0 {
		allowed := false
		for _, tid := range teams {
			if tid == req.TeamID {
				allowed = true
				break
			}
		}
		if !allowed {
			return domain.ErrTeamNotAllowed
		}
	}

	// Channel allowlist check
	if channels := a.AllowedChannelIDs(); len(channels) > 0 {
		allowed := false
		for _, cid := range channels {
			if cid == req.ChannelID {
				allowed = true
				break
			}
		}
		if !allowed {
			return domain.ErrChannelNotAllowed
		}
	}

	seen, err := h.replay.Seen(ctx, env.AppID, env.EnvelopeID)
	if err != nil {
		return err
	}
	if seen {
		return domain.ErrReplayed
	}
	if err := h.replay.Mark(ctx, env.AppID, env.EnvelopeID, env.ExpiresAt); err != nil {
		return err
	}

	event := &domain.ActionEvent{
		EnvelopeID:      env.EnvelopeID,
		AppID:           env.AppID,
		Route:           env.Route,
		IssuedAt:        env.IssuedAt,
		ExpiresAt:       env.ExpiresAt,
		ExpectsResponse: env.ExpectsResponse,
		Payload:         env.Payload,
		PayloadSHA256:   env.PayloadSHA256,
		Mattermost: domain.MattermostActionContext{
			TeamID:    req.TeamID,
			ChannelID: req.ChannelID,
			PostID:    req.PostID,
			UserID:    req.UserID,
			UserName:  req.UserName,
		},
	}
	return h.publisher.Publish(ctx, a.TargetUserID(), event)
}
```

- [ ] **Step 4: Run tests**

```bash
cd server && go test ./app/... -v 2>&1 | tail -20
```

Expected: all pass.

- [ ] **Step 5: Commit**

```bash
git add server/app/forward_action.go server/app/forward_action_test.go
git commit -m "feat: ForwardAction command handler with team/channel allowlist checks"
```

---

## Task 8: KV store adapter

**Files:**
- Create: `server/adapters/kvstore/app_repository.go` + `app_repository_test.go`

- [ ] **Step 1: Write failing tests**

`server/adapters/kvstore/app_repository_test.go`:
```go
package kvstore_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/mattermost/mattermost-server/v6/plugin/plugintest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/adapters/kvstore"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func mustApp(t *testing.T) *domain.App {
	t.Helper()
	a, err := domain.NewApp(domain.AppConfig{
		AppID: "app1", Secret: []byte("sec"), AllowedRoutes: []string{"r"},
		DisplayName: "Test", Enabled: true, TargetUserID: "uid",
	})
	require.NoError(t, err)
	return a
}

func TestAppRepository_SaveAndGet(t *testing.T) {
	api := &plugintest.API{}
	app := mustApp(t)
	appBytes, _ := json.Marshal(kvstore.AppToStored(app))
	indexBytes, _ := json.Marshal([]string{})

	api.On("KVGet", kvstore.IndexKey).Return(indexBytes, nil).Once()
	api.On("KVSet", "app_app1", appBytes).Return(nil)
	api.On("KVSet", kvstore.IndexKey, mock.Anything).Return(nil)
	api.On("KVGet", "app_app1").Return(appBytes, nil)

	repo := kvstore.NewAppRepository(api)
	require.NoError(t, repo.Save(context.Background(), app))

	got, err := repo.Get(context.Background(), "app1")
	require.NoError(t, err)
	assert.Equal(t, "app1", got.AppID())
	assert.Equal(t, []byte("sec"), got.Data().Secret)

	api.AssertExpectations(t)
}

func TestAppRepository_Get_NotFound(t *testing.T) {
	api := &plugintest.API{}
	api.On("KVGet", "app_missing").Return(nil, nil)
	repo := kvstore.NewAppRepository(api)
	_, err := repo.Get(context.Background(), "missing")
	assert.ErrorIs(t, err, domain.ErrNotFound)
	api.AssertExpectations(t)
}

func TestAppRepository_Delete(t *testing.T) {
	api := &plugintest.API{}
	app := mustApp(t)
	appBytes, _ := json.Marshal(kvstore.AppToStored(app))
	indexWithApp, _ := json.Marshal([]string{"app1"})
	indexEmpty, _ := json.Marshal([]string{})

	api.On("KVGet", "app_app1").Return(appBytes, nil)
	api.On("KVDelete", "app_app1").Return(nil)
	api.On("KVGet", kvstore.IndexKey).Return(indexWithApp, nil)
	api.On("KVSet", kvstore.IndexKey, indexEmpty).Return(nil)

	repo := kvstore.NewAppRepository(api)
	require.NoError(t, repo.Delete(context.Background(), "app1"))
	api.AssertExpectations(t)
}
```

- [ ] **Step 2: Run — expect compile failure**

```bash
cd server && go test ./adapters/kvstore/... 2>&1 | head -5
```

- [ ] **Step 3: Create server/adapters/kvstore/app_repository.go**

```go
package kvstore

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/mattermost/mattermost-server/v6/plugin"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

const IndexKey = "_apps_index_"

// storedApp is the on-disk representation. Separate from domain.App.
type storedApp struct {
	AppID               string   `json:"app_id"`
	DisplayName         string   `json:"display_name"`
	Enabled             bool     `json:"enabled"`
	TargetUserID        string   `json:"target_user_id"`
	SecretB64           string   `json:"secret_b64"`
	AllowedRoutes       []string `json:"allowed_routes"`
	AllowedTeamIDs      []string `json:"allowed_team_ids"`
	AllowedChannelIDs   []string `json:"allowed_channel_ids"`
	SkewSeconds         int      `json:"skew_seconds"`
	ReplayWindowSeconds int      `json:"replay_window_seconds"`
}

// AppToStored converts a domain.App to its storedApp representation.
// Exported for use in tests.
func AppToStored(a *domain.App) storedApp {
	d := a.Data()
	return storedApp{
		AppID:               d.AppID,
		DisplayName:         d.DisplayName,
		Enabled:             d.Enabled,
		TargetUserID:        d.TargetUserID,
		SecretB64:           base64.StdEncoding.EncodeToString(d.Secret),
		AllowedRoutes:       d.AllowedRoutes,
		AllowedTeamIDs:      d.AllowedTeamIDs,
		AllowedChannelIDs:   d.AllowedChannelIDs,
		SkewSeconds:         d.SkewSeconds,
		ReplayWindowSeconds: d.ReplayWindowSeconds,
	}
}

func storedToApp(s storedApp) (*domain.App, error) {
	secret, err := base64.StdEncoding.DecodeString(s.SecretB64)
	if err != nil {
		return nil, fmt.Errorf("decode secret: %w", err)
	}
	return domain.NewApp(domain.AppConfig{
		AppID:               s.AppID,
		DisplayName:         s.DisplayName,
		Enabled:             s.Enabled,
		TargetUserID:        s.TargetUserID,
		Secret:              secret,
		AllowedRoutes:       s.AllowedRoutes,
		AllowedTeamIDs:      s.AllowedTeamIDs,
		AllowedChannelIDs:   s.AllowedChannelIDs,
		SkewSeconds:         s.SkewSeconds,
		ReplayWindowSeconds: s.ReplayWindowSeconds,
	})
}

type AppRepository struct {
	api plugin.API
}

func NewAppRepository(api plugin.API) *AppRepository {
	return &AppRepository{api: api}
}

func (r *AppRepository) Get(_ context.Context, appID string) (*domain.App, error) {
	raw, appErr := r.api.KVGet("app_" + appID)
	if appErr != nil {
		return nil, appErr
	}
	if raw == nil {
		return nil, domain.ErrNotFound
	}
	var s storedApp
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("unmarshal app %q: %w", appID, err)
	}
	return storedToApp(s)
}

func (r *AppRepository) Save(_ context.Context, a *domain.App) error {
	data, err := json.Marshal(AppToStored(a))
	if err != nil {
		return err
	}
	if appErr := r.api.KVSet("app_"+a.AppID(), data); appErr != nil {
		return appErr
	}
	return r.updateIndex(a.AppID(), true)
}

func (r *AppRepository) Delete(_ context.Context, appID string) error {
	if _, err := r.Get(context.Background(), appID); err != nil {
		return err
	}
	if appErr := r.api.KVDelete("app_" + appID); appErr != nil {
		return appErr
	}
	return r.updateIndex(appID, false)
}

func (r *AppRepository) List(_ context.Context) ([]*domain.App, error) {
	ids, err := r.readIndex()
	if err != nil {
		return nil, err
	}
	apps := make([]*domain.App, 0, len(ids))
	for _, id := range ids {
		a, err := r.Get(context.Background(), id)
		if err != nil {
			continue // skip missing/corrupt entries
		}
		apps = append(apps, a)
	}
	return apps, nil
}

func (r *AppRepository) readIndex() ([]string, error) {
	raw, appErr := r.api.KVGet(IndexKey)
	if appErr != nil {
		return nil, appErr
	}
	if raw == nil {
		return []string{}, nil
	}
	var ids []string
	if err := json.Unmarshal(raw, &ids); err != nil {
		return nil, err
	}
	return ids, nil
}

func (r *AppRepository) updateIndex(appID string, add bool) error {
	ids, err := r.readIndex()
	if err != nil {
		return err
	}
	if add {
		for _, id := range ids {
			if id == appID {
				return nil // already present
			}
		}
		ids = append(ids, appID)
	} else {
		filtered := ids[:0]
		for _, id := range ids {
			if id != appID {
				filtered = append(filtered, id)
			}
		}
		ids = filtered
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	if appErr := r.api.KVSet(IndexKey, data); appErr != nil {
		return appErr
	}
	return nil
}
```

- [ ] **Step 4: Run tests**

```bash
cd server && go test ./adapters/kvstore/... -v
```

Expected: all pass.

- [ ] **Step 5: Commit**

```bash
git add server/adapters/kvstore/app_repository.go server/adapters/kvstore/app_repository_test.go
git commit -m "feat: KV store AppRepository with base64 secret storage and index key"
```

---

## Task 9: Replay cache adapter

**Files:**
- Create: `server/adapters/replay/cache.go` + `cache_test.go`

- [ ] **Step 1: Write failing tests**

`server/adapters/replay/cache_test.go`:
```go
package replay_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/adapters/replay"
)

func TestReplayCache_SeenAndMark(t *testing.T) {
	c := replay.NewReplayCache()
	ctx := context.Background()

	seen, err := c.Seen(ctx, "app1", "env1")
	require.NoError(t, err)
	assert.False(t, seen)

	expiry := time.Now().Add(time.Minute)
	require.NoError(t, c.Mark(ctx, "app1", "env1", expiry))

	seen, err = c.Seen(ctx, "app1", "env1")
	require.NoError(t, err)
	assert.True(t, seen)
}

func TestReplayCache_DifferentAppsSameEnvelope(t *testing.T) {
	c := replay.NewReplayCache()
	ctx := context.Background()
	expiry := time.Now().Add(time.Minute)

	require.NoError(t, c.Mark(ctx, "app1", "env1", expiry))

	seen, _ := c.Seen(ctx, "app2", "env1")
	assert.False(t, seen, "same envelope ID under different app must not collide")
}

func TestReplayCache_SweepRemovesExpired(t *testing.T) {
	c := replay.NewReplayCacheWithSweep(10 * time.Millisecond)
	ctx := context.Background()

	past := time.Now().Add(-time.Second) // already expired
	require.NoError(t, c.Mark(ctx, "app1", "old-env", past))

	seen, _ := c.Seen(ctx, "app1", "old-env")
	assert.True(t, seen, "not yet swept")

	time.Sleep(50 * time.Millisecond) // wait for sweep

	seen, _ = c.Seen(ctx, "app1", "old-env")
	assert.False(t, seen, "should be swept after expiry")
}
```

- [ ] **Step 2: Create server/adapters/replay/cache.go**

```go
package replay

import (
	"context"
	"sync"
	"time"
)

type replayKey struct {
	appID      string
	envelopeID string
}

type Cache struct {
	mu            sync.Mutex
	entries       map[replayKey]time.Time
	sweepInterval time.Duration
	stopSweep     chan struct{}
}

func NewReplayCache() *Cache {
	return NewReplayCacheWithSweep(60 * time.Second)
}

func NewReplayCacheWithSweep(interval time.Duration) *Cache {
	c := &Cache{
		entries:       make(map[replayKey]time.Time),
		sweepInterval: interval,
		stopSweep:     make(chan struct{}),
	}
	go c.sweepLoop()
	return c
}

func (c *Cache) Seen(_ context.Context, appID, envelopeID string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	expiry, ok := c.entries[replayKey{appID, envelopeID}]
	if !ok {
		return false, nil
	}
	if time.Now().After(expiry) {
		delete(c.entries, replayKey{appID, envelopeID})
		return false, nil
	}
	return true, nil
}

func (c *Cache) Mark(_ context.Context, appID, envelopeID string, expiry time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[replayKey{appID, envelopeID}] = expiry
	return nil
}

func (c *Cache) Stop() {
	close(c.stopSweep)
}

func (c *Cache) sweepLoop() {
	ticker := time.NewTicker(c.sweepInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			c.sweep()
		case <-c.stopSweep:
			return
		}
	}
}

func (c *Cache) sweep() {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, expiry := range c.entries {
		if now.After(expiry) {
			delete(c.entries, k)
		}
	}
}
```

- [ ] **Step 3: Run tests**

```bash
cd server && go test ./adapters/replay/... -v
```

Expected: all pass.

- [ ] **Step 4: Commit**

```bash
git add server/adapters/replay/cache.go server/adapters/replay/cache_test.go
git commit -m "feat: in-memory replay cache with per-app scoping and background sweep"
```

---

## Task 10: WebSocket publisher port

**Files:**
- Create: `server/ports/websocket/publisher.go`

- [ ] **Step 1: Create server/ports/websocket/publisher.go**

```go
package websocket

import (
	"context"
	"encoding/json"
	"time"

	"github.com/mattermost/mattermost-server/v6/model"
	"github.com/mattermost/mattermost-server/v6/plugin"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

const EventType = "socket_mode_envelope"

type Publisher struct {
	api plugin.API
}

func NewPublisher(api plugin.API) *Publisher {
	return &Publisher{api: api}
}

// Publish delivers an ActionEvent to a Mattermost user's WebSocket session.
// Mattermost prepends "custom_com.yountlabs.socket-mode_" to EventType automatically.
func (p *Publisher) Publish(_ context.Context, userID string, event *domain.ActionEvent) error {
	data := map[string]interface{}{
		"protocol":         "mattermost.socket_mode",
		"version":          1,
		"app_id":           event.AppID,
		"route":            event.Route,
		"envelope_id":      event.EnvelopeID,
		"issued_at":        event.IssuedAt.Unix(),
		"expires_at":       event.ExpiresAt.Unix(),
		"expects_response": event.ExpectsResponse,
		"payload_sha256":   event.PayloadSHA256,
		"mattermost": map[string]interface{}{
			"team_id":    event.Mattermost.TeamID,
			"channel_id": event.Mattermost.ChannelID,
			"post_id":    event.Mattermost.PostID,
			"user_id":    event.Mattermost.UserID,
			"user_name":  event.Mattermost.UserName,
		},
	}

	// Payload is json.RawMessage; embed it directly rather than re-encoding.
	var payloadObj interface{}
	if err := json.Unmarshal(event.Payload, &payloadObj); err == nil {
		data["payload"] = payloadObj
	}

	p.api.PublishWebSocketEvent(EventType, data, &model.WebsocketBroadcast{UserId: userID})
	return nil
}

// Compile-time check that Publisher satisfies the port interface.
var _ interface {
	Publish(context.Context, string, *domain.ActionEvent) error
} = (*Publisher)(nil)

// Ensure time import is used.
var _ = time.Unix
```

- [ ] **Step 2: Verify compile**

```bash
cd server && go build ./ports/websocket/...
```

- [ ] **Step 3: Commit**

```bash
git add server/ports/websocket/publisher.go
git commit -m "feat: WebSocket publisher port — publishes ActionEvent as Mattermost custom event"
```

---

## Task 11: HTTP admin handlers

**Files:**
- Create: `server/ports/http/router.go`
- Create: `server/ports/http/middleware.go`
- Create: `server/ports/http/admin.go` + `admin_test.go`

- [ ] **Step 1: Write failing admin handler tests**

`server/ports/http/admin_test.go`:
```go
package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mattermost/mattermost-server/v6/model"
	"github.com/mattermost/mattermost-server/v6/plugin/plugintest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/adapters/kvstore"
	"github.com/yountlabs/mattermost-socket-mode/server/adapters/replay"
	"github.com/yountlabs/mattermost-socket-mode/server/app"
	httpport "github.com/yountlabs/mattermost-socket-mode/server/ports/http"
	"github.com/yountlabs/mattermost-socket-mode/server/ports/websocket"
)

func sysAdminAPI() *plugintest.API {
	api := &plugintest.API{}
	api.On("GetUser", mock.Anything).Return(&model.User{
		Roles: model.SystemAdminRoleId,
	}, nil)
	return api
}

func regularUserAPI() *plugintest.API {
	api := &plugintest.API{}
	api.On("GetUser", mock.Anything).Return(&model.User{
		Roles: model.SystemUserRoleId,
	}, nil)
	return api
}

func buildApp(t *testing.T, api *plugintest.API) app.Application {
	t.Helper()
	// Set up KV expectations for empty state
	emptyIndex, _ := json.Marshal([]string{})
	api.On("KVGet", kvstore.IndexKey).Return(emptyIndex, nil).Maybe()
	api.On("KVSet", mock.Anything, mock.Anything).Return(nil).Maybe()
	api.On("KVGet", mock.Anything).Return(nil, nil).Maybe()
	api.On("KVDelete", mock.Anything).Return(nil).Maybe()
	api.On("PublishWebSocketEvent", mock.Anything, mock.Anything, mock.Anything).Maybe()

	repo := kvstore.NewAppRepository(api)
	rc := replay.NewReplayCache()
	pub := websocket.NewPublisher(api)

	return app.Application{
		Commands: app.Commands{
			RegisterApp:   app.NewRegisterAppHandler(repo),
			UpdateApp:     app.NewUpdateAppHandler(repo),
			DeleteApp:     app.NewDeleteAppHandler(repo),
			ForwardAction: app.NewForwardActionHandler(repo, rc, pub),
		},
		Queries: app.Queries{
			GetApp:   app.NewGetAppHandler(repo),
			ListApps: app.NewListAppsHandler(repo),
		},
	}
}

func TestRegisterApp_AdminOnly(t *testing.T) {
	api := regularUserAPI()
	application := buildApp(t, api)
	router := httpport.NewRouter(application, api)

	body, _ := json.Marshal(map[string]interface{}{
		"app_id": "app1", "secret": "c2VjcmV0", "allowed_routes": []string{"r"},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps", bytes.NewReader(body))
	req.Header.Set("Mattermost-User-Id", "user1")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestRegisterApp_Success(t *testing.T) {
	api := sysAdminAPI()
	application := buildApp(t, api)
	router := httpport.NewRouter(application, api)

	body, _ := json.Marshal(map[string]interface{}{
		"app_id": "app1", "secret": "c2VjcmV0", "allowed_routes": []string{"r"},
		"target_user_id": "uid",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps", bytes.NewReader(body))
	req.Header.Set("Mattermost-User-Id", "admin1")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusCreated, w.Code)
}

func TestRegisterApp_LogsOutcomeWithoutSecrets(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	api := sysAdminAPI()
	application := buildApp(t, api)
	router := httpport.NewRouter(application, api)

	body, _ := json.Marshal(map[string]interface{}{
		"app_id": "app1", "secret": "c2VjcmV0", "allowed_routes": []string{"r"},
		"target_user_id": "uid",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps", bytes.NewReader(body))
	req.Header.Set("Mattermost-User-Id", "admin1")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusCreated, w.Code)

	logLine := logs.String()
	assert.Contains(t, logLine, "admin_register_app")
	assert.Contains(t, logLine, `"app_id"`)
	assert.Contains(t, logLine, "app1")
	assert.Contains(t, logLine, `"target_user_id"`)
	assert.Contains(t, logLine, "uid")
	assert.Contains(t, logLine, `"status":201`)
	assert.NotContains(t, logLine, "c2VjcmV0")
	assert.NotContains(t, logLine, `"secret"`)
	assert.NotContains(t, logLine, `"sig"`)
}

func TestRegisterApp_MissingTargetUser(t *testing.T) {
	api := sysAdminAPI()
	application := buildApp(t, api)
	router := httpport.NewRouter(application, api)

	body, _ := json.Marshal(map[string]interface{}{
		"app_id": "app1", "secret": "c2VjcmV0", "allowed_routes": []string{"r"},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps", bytes.NewReader(body))
	req.Header.Set("Mattermost-User-Id", "admin1")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestGetApp_SecretOmitted(t *testing.T) {
	api := sysAdminAPI()
	application := buildApp(t, api)

	// Pre-populate the repo via the Register command
	err := application.Commands.RegisterApp.Handle(context.Background(), app.RegisterAppCommand{
		AppID: "app1", TargetUserID: "target-user", Secret: []byte("mysecret"), AllowedRoutes: []string{"r"},
	})
	require.NoError(t, err)

	router := httpport.NewRouter(application, api)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/app1", nil)
	req.Header.Set("Mattermost-User-Id", "admin1")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	var resp map[string]interface{}
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	assert.NotContains(t, resp, "secret")
	assert.NotContains(t, resp, "Secret")
	assert.NotContains(t, resp, "sig")
	assert.NotContains(t, resp, "signature")
}
```

- [ ] **Step 2: Create server/ports/http/middleware.go**

```go
package http

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/mattermost/mattermost-server/v6/model"
	"github.com/mattermost/mattermost-server/v6/plugin"
)

func requireSysAdmin(api plugin.API, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID := r.Header.Get("Mattermost-User-Id")
		if userID == "" {
			writeError(w, http.StatusUnauthorized, "missing user id")
			return
		}
		user, appErr := api.GetUser(userID)
		if appErr != nil {
			writeError(w, http.StatusUnauthorized, "user not found")
			return
		}
		if !strings.Contains(user.Roles, model.SystemAdminRoleId) {
			writeError(w, http.StatusForbidden, "system admin required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write([]byte(`{"error":"` + msg + `"}`))
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func methodOnly(method string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			w.Header().Set("Allow", method)
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func recordOutcome(r *http.Request, operation string, status int, started time.Time, fields map[string]interface{}) {
	attrs := []slog.Attr{
		slog.String("operation", operation),
		slog.String("method", r.Method),
		slog.String("path", r.URL.Path),
		slog.Int("status", status),
		slog.Int64("duration_ms", time.Since(started).Milliseconds()),
	}
	for k, v := range fields {
		attrs = append(attrs, slog.Any(k, v))
	}
	slog.LogAttrs(r.Context(), slog.LevelInfo, "mattermost_socket_mode_request", attrs...)
}
```

- [ ] **Step 3: Create server/ports/http/admin.go**

```go
package http

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
)

type registerAppRequest struct {
	AppID               string   `json:"app_id"`
	DisplayName         string   `json:"display_name"`
	Enabled             bool     `json:"enabled"`
	TargetUserID        string   `json:"target_user_id"`
	SecretB64           string   `json:"secret"`
	AllowedRoutes       []string `json:"allowed_routes"`
	AllowedTeamIDs      []string `json:"allowed_team_ids"`
	AllowedChannelIDs   []string `json:"allowed_channel_ids"`
	SkewSeconds         int      `json:"skew_seconds"`
	ReplayWindowSeconds int      `json:"replay_window_seconds"`
}

func handleRegisterApp(application app.Application) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req registerAppRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		secret, err := base64.StdEncoding.DecodeString(req.SecretB64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "secret must be base64-encoded")
			return
		}
		cmd := app.RegisterAppCommand{
			AppID:               req.AppID,
			DisplayName:         req.DisplayName,
			Enabled:             req.Enabled,
			TargetUserID:        req.TargetUserID,
			Secret:              secret,
			AllowedRoutes:       req.AllowedRoutes,
			AllowedTeamIDs:      req.AllowedTeamIDs,
			AllowedChannelIDs:   req.AllowedChannelIDs,
			SkewSeconds:         req.SkewSeconds,
			ReplayWindowSeconds: req.ReplayWindowSeconds,
		}
		if err := application.Commands.RegisterApp.Handle(r.Context(), cmd); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		w.WriteHeader(http.StatusCreated)
	}
}

func handleAppsCollection(application app.Application) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			handleRegisterApp(application).ServeHTTP(w, r)
		case http.MethodGet:
			handleListApps(application).ServeHTTP(w, r)
		default:
			w.Header().Set("Allow", "GET, POST")
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	}
}

func handleAppResource(application app.Application) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			handleGetApp(application).ServeHTTP(w, r)
		case http.MethodPut:
			handleUpdateApp(application).ServeHTTP(w, r)
		case http.MethodDelete:
			handleDeleteApp(application).ServeHTTP(w, r)
		default:
			w.Header().Set("Allow", "DELETE, GET, PUT")
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	}
}

func handleGetApp(application app.Application) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		appID := strings.TrimPrefix(r.URL.Path, "/api/v1/apps/")
		view, err := application.Queries.GetApp.Handle(r.Context(), appID)
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, view)
	}
}

func handleListApps(application app.Application) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		views, err := application.Queries.ListApps.Handle(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, views)
	}
}

func handleUpdateApp(application app.Application) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		appID := strings.TrimPrefix(r.URL.Path, "/api/v1/apps/")
		var req registerAppRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		var secret []byte
		if req.SecretB64 != "" {
			var err error
			secret, err = base64.StdEncoding.DecodeString(req.SecretB64)
			if err != nil {
				writeError(w, http.StatusBadRequest, "secret must be base64-encoded")
				return
			}
		}
		cmd := app.UpdateAppCommand{
			AppID: appID, DisplayName: req.DisplayName, Enabled: req.Enabled,
			TargetUserID: req.TargetUserID, Secret: secret,
			AllowedRoutes: req.AllowedRoutes, AllowedTeamIDs: req.AllowedTeamIDs,
			AllowedChannelIDs: req.AllowedChannelIDs, SkewSeconds: req.SkewSeconds,
			ReplayWindowSeconds: req.ReplayWindowSeconds,
		}
		if err := application.Commands.UpdateApp.Handle(r.Context(), cmd); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func handleDeleteApp(application app.Application) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		appID := strings.TrimPrefix(r.URL.Path, "/api/v1/apps/")
		if err := application.Commands.DeleteApp.Handle(r.Context(), appID); err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
```

- [ ] **Step 4: Create server/ports/http/router.go**

```go
package http

import (
	"net/http"

	"github.com/mattermost/mattermost-server/v6/plugin"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
)

// NewRouter returns the HTTP handler for the plugin. All admin routes are
// protected by requireSysAdmin middleware. The /actions route authenticates
// via envelope HMAC only.
func NewRouter(application app.Application, api plugin.API) http.Handler {
	mux := http.NewServeMux()
	admin := func(h http.Handler) http.Handler { return requireSysAdmin(api, h) }

	mux.Handle("/api/v1/apps", admin(handleAppsCollection(application)))
	mux.Handle("/api/v1/apps/", admin(handleAppResource(application)))
	mux.Handle("/actions", methodOnly(http.MethodPost, handleForwardAction(application)))

	return mux
}
```

`methodOnly` lives in `middleware.go` and keeps route method checks compatible with Go 1.21:

```go
func methodOnly(method string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			w.Header().Set("Allow", method)
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		next.ServeHTTP(w, r)
	})
}
```

- [ ] **Step 5: Add structured admin outcome events**

Use `defer recordOutcome(...)` in each admin handler after initializing `started := time.Now()`, `status`, and a fields map. Include:
- `app_id` when available
- `target_user_id` when available
- `route_count`, `team_allowlist_count`, `channel_allowlist_count` for writes
- `error_class` on failures, using stable categories such as `invalid_request_body`, `invalid_secret_encoding`, `domain_error`, `not_found`

Do not include `secret`, `sig`, `signature`, raw request bodies, or app payloads in the event fields.

Keep `TestRegisterApp_LogsOutcomeWithoutSecrets` red until the admin handlers emit `admin_register_app`, `app_id`, `target_user_id`, and `status` without the submitted base64 secret or any `secret` / `sig` field names.

- [ ] **Step 6: Run tests**

```bash
cd server && go test ./ports/http/... -run "TestRegisterApp|TestGetApp" -v
```

Expected: all pass.

- [ ] **Step 7: Commit**

```bash
git add server/ports/http/router.go server/ports/http/middleware.go \
        server/ports/http/admin.go server/ports/http/admin_test.go
git commit -m "feat: HTTP admin routes with sysadmin middleware"
```

---

## Task 12: HTTP action ingress handler

**Files:**
- Create: `server/ports/http/actions.go` + `actions_test.go`

- [ ] **Step 1: Write failing tests**

`server/ports/http/actions_test.go`:
```go
package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mattermost/mattermost-server/v6/plugin/plugintest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
	httpport "github.com/yountlabs/mattermost-socket-mode/server/ports/http"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func buildActionBody(appID string, secret []byte, route string) []byte {
	now := time.Now()
	payload := json.RawMessage(`{"k":"v"}`)
	env := &domain.Envelope{
		Protocol:      "mattermost.socket_mode",
		Version:       1,
		AppID:         appID,
		Route:         route,
		EnvelopeID:    "env-http-test",
		TargetUserID:  "target-user",
		IssuedAt:      now,
		ExpiresAt:     now.Add(300 * time.Second),
		Payload:       payload,
		PayloadSHA256: domain.SHA256Hex(payload),
	}
	env.Sig = domain.ComputeSig(secret, env)

	type wireEnv struct {
		Protocol        string          `json:"protocol"`
		Version         int             `json:"version"`
		AppID           string          `json:"app_id"`
		Route           string          `json:"route"`
		EnvelopeID      string          `json:"envelope_id"`
		TargetUserID    string          `json:"target_user_id"`
		IssuedAt        int64           `json:"issued_at"`
		ExpiresAt       int64           `json:"expires_at"`
		ExpectsResponse bool            `json:"expects_response"`
		Payload         json.RawMessage `json:"payload"`
		PayloadSHA256   string          `json:"payload_sha256"`
		Sig             string          `json:"sig"`
	}
	ctx, _ := json.Marshal(wireEnv{
		Protocol: env.Protocol, Version: env.Version, AppID: env.AppID,
		Route: env.Route, EnvelopeID: env.EnvelopeID, TargetUserID: env.TargetUserID,
		IssuedAt: env.IssuedAt.Unix(), ExpiresAt: env.ExpiresAt.Unix(),
		Payload: env.Payload, PayloadSHA256: env.PayloadSHA256, Sig: env.Sig,
	})
	body, _ := json.Marshal(map[string]interface{}{
		"user_id": "clicker", "user_name": "alice",
		"channel_id": "chan1", "team_id": "team1", "post_id": "post1",
		"context": json.RawMessage(ctx),
	})
	return body
}

func TestForwardAction_HTTPHappyPath(t *testing.T) {
	secret := []byte("secret")
	api := &plugintest.API{}
	api.On("GetUser", mock.Anything).Return(nil, nil).Maybe()
	api.On("PublishWebSocketEvent", mock.Anything, mock.Anything, mock.Anything).Maybe()

	application := buildApp(t, api)
	err := application.Commands.RegisterApp.Handle(context.Background(), app.RegisterAppCommand{
		AppID: "app1", Secret: secret, AllowedRoutes: []string{"r"},
		Enabled: true, TargetUserID: "target-user",
	})
	require.NoError(t, err)

	router := httpport.NewRouter(application, api)
	body := buildActionBody("app1", secret, "r")
	req := httptest.NewRequest(http.MethodPost, "/actions", bytes.NewReader(body))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestForwardAction_BadSignature(t *testing.T) {
	api := &plugintest.API{}
	api.On("GetUser", mock.Anything).Return(nil, nil).Maybe()

	application := buildApp(t, api)
	err := application.Commands.RegisterApp.Handle(context.Background(), app.RegisterAppCommand{
		AppID: "app1", Secret: []byte("correct-secret"), AllowedRoutes: []string{"r"},
		Enabled: true, TargetUserID: "target-user",
	})
	require.NoError(t, err)

	router := httpport.NewRouter(application, api)
	// Sign with wrong secret
	body := buildActionBody("app1", []byte("wrong-secret"), "r")
	req := httptest.NewRequest(http.MethodPost, "/actions", bytes.NewReader(body))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestForwardAction_LogsOutcomeWithoutSecrets(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	api := &plugintest.API{}
	api.On("GetUser", mock.Anything).Return(nil, nil).Maybe()
	api.On("PublishWebSocketEvent", mock.Anything, mock.Anything, mock.Anything).Maybe()

	application := buildApp(t, api)
	secret := []byte("correct-secret")
	require.NoError(t, application.Commands.RegisterApp.Handle(context.Background(), app.RegisterAppCommand{
		AppID: "app1", Secret: secret, AllowedRoutes: []string{"r"},
		Enabled: true, TargetUserID: "target-user",
	}))

	router := httpport.NewRouter(application, api)
	req := httptest.NewRequest(http.MethodPost, "/actions", bytes.NewReader(buildActionBody("app1", secret, "r")))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	logLine := logs.String()
	assert.Contains(t, logLine, "action_ingress")
	assert.Contains(t, logLine, "app1")
	assert.Contains(t, logLine, "env-http-test")
	assert.Contains(t, logLine, "target-user")
	assert.NotContains(t, logLine, "correct-secret")
	assert.NotContains(t, logLine, `"secret"`)
	assert.NotContains(t, logLine, `"sig"`)
}
```

- [ ] **Step 2: Create server/ports/http/actions.go**

```go
package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

type mattermostActionBody struct {
	UserID    string          `json:"user_id"`
	UserName  string          `json:"user_name"`
	ChannelID string          `json:"channel_id"`
	TeamID    string          `json:"team_id"`
	PostID    string          `json:"post_id"`
	Context   json.RawMessage `json:"context"`
}

func handleForwardAction(application app.Application) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		status := http.StatusOK
		fields := map[string]interface{}{}
		defer func() {
			recordOutcome(r, "action_ingress", status, started, fields)
		}()

		var body mattermostActionBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			status = http.StatusBadRequest
			fields["error_class"] = "invalid_request_body"
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}

		env, err := domain.ParseEnvelope(body.Context)
		if err != nil {
			status = http.StatusBadRequest
			fields["error_class"] = "invalid_envelope"
			writeError(w, http.StatusBadRequest, "invalid envelope in context")
			return
		}
		fields["app_id"] = env.AppID
		fields["route"] = env.Route
		fields["envelope_id"] = env.EnvelopeID
		fields["target_user_id"] = env.TargetUserID
		fields["team_id"] = body.TeamID
		fields["channel_id"] = body.ChannelID
		fields["post_id"] = body.PostID
		fields["click_user_id"] = body.UserID

		cmd := app.ForwardActionCommand{
			Request: &domain.ActionRequest{
				Envelope:  env,
				TeamID:    body.TeamID,
				ChannelID: body.ChannelID,
				PostID:    body.PostID,
				UserID:    body.UserID,
				UserName:  body.UserName,
			},
			Now: time.Now(),
		}

		if err := application.Commands.ForwardAction.Handle(r.Context(), cmd); err != nil {
			status = domainErrToStatus(err)
			fields["error_class"] = domainErrClass(err)
			writeError(w, status, err.Error())
			return
		}

		w.WriteHeader(http.StatusOK)
	}
}

func domainErrClass(err error) string {
	switch {
	case errors.Is(err, domain.ErrSignatureInvalid):
		return "signature_invalid"
	case errors.Is(err, domain.ErrExpired):
		return "expired"
	case errors.Is(err, domain.ErrReplayed):
		return "replayed"
	case errors.Is(err, domain.ErrNotFound):
		return "not_found"
	case errors.Is(err, domain.ErrAppDisabled):
		return "app_disabled"
	case errors.Is(err, domain.ErrRouteNotAllowed):
		return "route_not_allowed"
	case errors.Is(err, domain.ErrTeamNotAllowed):
		return "team_not_allowed"
	case errors.Is(err, domain.ErrChannelNotAllowed):
		return "channel_not_allowed"
	default:
		return "internal_error"
	}
}

func domainErrToStatus(err error) int {
	switch {
	case errors.Is(err, domain.ErrSignatureInvalid),
		errors.Is(err, domain.ErrExpired),
		errors.Is(err, domain.ErrReplayed):
		return http.StatusBadRequest
	case errors.Is(err, domain.ErrNotFound),
		errors.Is(err, domain.ErrAppDisabled),
		errors.Is(err, domain.ErrRouteNotAllowed),
		errors.Is(err, domain.ErrTeamNotAllowed),
		errors.Is(err, domain.ErrChannelNotAllowed):
		return http.StatusForbidden
	default:
		return http.StatusInternalServerError
	}
}
```

- [ ] **Step 3: Confirm action observability fields**

Before committing, confirm the action ingress structured event has the high-cardinality debug fields needed for production triage:

- `app_id`
- `route`
- `envelope_id`
- `target_user_id`
- `team_id`
- `channel_id`
- `post_id`
- `click_user_id`
- `status`
- `error_class`
- `duration_ms`

It must not include `secret`, `sig`, `signature`, raw request bodies, or raw app payloads.

- [ ] **Step 4: Run all HTTP tests**

```bash
cd server && go test ./ports/http/... -v
```

Expected: all pass.

- [ ] **Step 5: Commit**

```bash
git add server/ports/http/actions.go server/ports/http/actions_test.go
git commit -m "feat: HTTP action ingress handler with domain error → HTTP status mapping"
```

---

## Task 13: Plugin lifecycle

**Files:**
- Create: `server/plugin/plugin.go`

- [ ] **Step 1: Create server/plugin/plugin.go**

```go
package plugin

import (
	"net/http"

	mattermostplugin "github.com/mattermost/mattermost-server/v6/plugin"

	"github.com/yountlabs/mattermost-socket-mode/server/adapters/kvstore"
	"github.com/yountlabs/mattermost-socket-mode/server/adapters/replay"
	"github.com/yountlabs/mattermost-socket-mode/server/app"
	httpport "github.com/yountlabs/mattermost-socket-mode/server/ports/http"
	wsport "github.com/yountlabs/mattermost-socket-mode/server/ports/websocket"
)

// Plugin is the Mattermost plugin struct. It is the composition root:
// all dependencies are constructed and wired here. No business logic lives here.
type Plugin struct {
	mattermostplugin.MattermostPlugin
	application app.Application
	handler     http.Handler
	replayCache *replay.Cache
}

func (p *Plugin) OnActivate() error {
	repo := kvstore.NewAppRepository(p.API)
	rc := replay.NewReplayCache()
	pub := wsport.NewPublisher(p.API)

	p.replayCache = rc
	p.application = app.Application{
		Commands: app.Commands{
			RegisterApp:   app.NewRegisterAppHandler(repo),
			UpdateApp:     app.NewUpdateAppHandler(repo),
			DeleteApp:     app.NewDeleteAppHandler(repo),
			ForwardAction: app.NewForwardActionHandler(repo, rc, pub),
		},
		Queries: app.Queries{
			GetApp:   app.NewGetAppHandler(repo),
			ListApps: app.NewListAppsHandler(repo),
		},
	}
	p.handler = httpport.NewRouter(p.application, p.API)
	return nil
}

func (p *Plugin) ServeHTTP(_ *mattermostplugin.Context, w http.ResponseWriter, r *http.Request) {
	p.handler.ServeHTTP(w, r)
}

func (p *Plugin) OnDeactivate() error {
	if p.replayCache != nil {
		p.replayCache.Stop()
	}
	return nil
}
```

- [ ] **Step 2: Verify full build**

```bash
cd server && go build ./...
```

Expected: no errors.

- [ ] **Step 3: Run all tests**

```bash
cd server && go test ./... 2>&1 | tail -20
```

Expected: all packages pass.

- [ ] **Step 4: Commit**

```bash
git add server/plugin/plugin.go
git commit -m "feat: plugin lifecycle — composition root wiring all layers"
```

---

## Task 14: Sample client

**Files:**
- Create: `examples/client/main.go`

- [ ] **Step 1: Create examples/client/main.go**

```go
// Package main is a minimal Socket Mode client demonstrating how to:
//   1. Register an app via the admin API
//   2. Build and sign a Level 1 action envelope
//   3. POST it to the plugin action ingress
//   4. Receive the forwarded WebSocket event as the target user
//
// Environment variables:
//   MM_URL        - Mattermost server URL (e.g. https://mm.example.com)
//   MM_TOKEN      - Personal access token of an admin user (for registration)
//   TARGET_TOKEN  - Personal access token of the target user (for WebSocket)
//   APP_ID        - App ID to register (e.g. "my-app")
//   APP_SECRET    - Base64-encoded HMAC secret to register
package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/mattermost/mattermost-server/v6/model"
)

const pluginID = "com.yountlabs.socket-mode"

func main() {
	mmURL := mustEnv("MM_URL")
	mmToken := mustEnv("MM_TOKEN")
	targetToken := mustEnv("TARGET_TOKEN")
	appID := mustEnv("APP_ID")
	secretB64 := mustEnv("APP_SECRET")

	secret, err := base64.StdEncoding.DecodeString(secretB64)
	if err != nil {
		log.Fatalf("APP_SECRET must be base64-encoded: %v", err)
	}

	// Step 1: Register the app
	fmt.Println("Registering app...")
	if err := registerApp(mmURL, mmToken, appID, secretB64); err != nil {
		log.Fatalf("register app: %v", err)
	}
	fmt.Printf("App %q registered.\n", appID)

	// Step 2: Open the WebSocket before posting the action so the event cannot race past us.
	fmt.Println("Opening target user's WebSocket...")
	ws, err := model.NewWebSocketClient4(webSocketURL(mmURL), targetToken)
	if err != nil {
		log.Fatalf("open websocket: %v", err)
	}
	defer ws.Close()
	ws.Listen()
	go func() {
		for range ws.ResponseChannel {
			// Drain command responses; this sample only cares about events.
		}
	}()

	// Step 3: Build and sign an action envelope
	fmt.Println("Building and signing envelope...")
	env := buildEnvelope(appID, "example.route", secret)
	fmt.Printf("Envelope %q signed for route %q.\n", env.EnvelopeID, env.Route)

	// Step 4: POST to action ingress (simulates Mattermost calling the plugin)
	fmt.Println("Posting action to plugin...")
	actionBody := map[string]interface{}{
		"user_id": "example-user", "user_name": "alice",
		"channel_id": "chan1", "team_id": "team1", "post_id": "post1",
		"context": env,
	}
	if err := postAction(mmURL, actionBody); err != nil {
		log.Fatalf("post action: %v", err)
	}

	// Step 5: Receive the forwarded WebSocket event.
	expectedEvent := "custom_" + pluginID + "_socket_mode_envelope"
	fmt.Printf("Waiting for %s...\n", expectedEvent)
	event, err := waitForEvent(ws, expectedEvent, 15*time.Second)
	if err != nil {
		log.Fatalf("wait for websocket event: %v", err)
	}
	eventJSON, _ := json.MarshalIndent(event.GetData(), "", "  ")
	fmt.Printf("Received %s:\n%s\n", event.EventType(), eventJSON)
}

type envelope struct {
	Protocol        string          `json:"protocol"`
	Version         int             `json:"version"`
	AppID           string          `json:"app_id"`
	Route           string          `json:"route"`
	EnvelopeID      string          `json:"envelope_id"`
	TargetUserID    string          `json:"target_user_id"`
	IssuedAt        int64           `json:"issued_at"`
	ExpiresAt       int64           `json:"expires_at"`
	ExpectsResponse bool            `json:"expects_response"`
	Payload         json.RawMessage `json:"payload"`
	PayloadSHA256   string          `json:"payload_sha256"`
	Sig             string          `json:"sig"`
}

func buildEnvelope(appID, route string, secret []byte) envelope {
	now := time.Now()
	payload := json.RawMessage(`{"message":"hello from example client"}`)
	payloadHash := sha256Hex(payload)

	e := envelope{
		Protocol:        "mattermost.socket_mode",
		Version:         1,
		AppID:           appID,
		Route:           route,
		EnvelopeID:      fmt.Sprintf("example-%d", now.UnixNano()),
		TargetUserID:    mustEnv("TARGET_USER_ID"),
		IssuedAt:        now.Unix(),
		ExpiresAt:       now.Add(300 * time.Second).Unix(),
		ExpectsResponse: false,
		Payload:         payload,
		PayloadSHA256:   payloadHash,
	}
	e.Sig = computeSig(secret, e)
	return e
}

func computeSig(secret []byte, e envelope) string {
	// Canonical signing string — must match server/domain/sign.go exactly.
	lines := []string{
		"mattermost.socket_mode.v1",
		"app_id:" + e.AppID,
		"route:" + e.Route,
		"envelope_id:" + e.EnvelopeID,
		"target_user_id:" + e.TargetUserID,
		"issued_at:" + strconv.FormatInt(e.IssuedAt, 10),
		"expires_at:" + strconv.FormatInt(e.ExpiresAt, 10),
		"expects_response:false",
		"payload_sha256:" + e.PayloadSHA256,
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(strings.Join(lines, "\n")))
	return fmt.Sprintf("%x", mac.Sum(nil))
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum)
}

func webSocketURL(mmURL string) string {
	mmURL = strings.TrimRight(mmURL, "/")
	switch {
	case strings.HasPrefix(mmURL, "https://"):
		return "wss://" + strings.TrimPrefix(mmURL, "https://")
	case strings.HasPrefix(mmURL, "http://"):
		return "ws://" + strings.TrimPrefix(mmURL, "http://")
	default:
		return mmURL
	}
}

func waitForEvent(ws *model.WebSocketClient, eventType string, timeout time.Duration) (*model.WebSocketEvent, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	for {
		select {
		case event, ok := <-ws.EventChannel:
			if !ok {
				return nil, fmt.Errorf("websocket event channel closed: %v", ws.ListenError)
			}
			if event.EventType() == eventType {
				return event, nil
			}
		case <-ws.PingTimeoutChannel:
			return nil, fmt.Errorf("websocket ping timeout")
		case <-timer.C:
			return nil, fmt.Errorf("timed out waiting for %s", eventType)
		}
	}
}

func registerApp(mmURL, token, appID, secretB64 string) error {
	mmURL = strings.TrimRight(mmURL, "/")
	body, _ := json.Marshal(map[string]interface{}{
		"app_id": appID, "display_name": appID, "enabled": true,
		"target_user_id": mustEnv("TARGET_USER_ID"),
		"secret": secretB64, "allowed_routes": []string{"example.route"},
	})
	req, _ := http.NewRequest(http.MethodPost,
		mmURL+"/plugins/"+pluginID+"/api/v1/apps",
		bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("register failed (%d): %s", resp.StatusCode, b)
	}
	return nil
}

func postAction(mmURL string, body interface{}) error {
	mmURL = strings.TrimRight(mmURL, "/")
	data, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost,
		mmURL+"/plugins/"+pluginID+"/actions",
		bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("post action failed (%d): %s", resp.StatusCode, b)
	}
	return nil
}

func mustEnv(key string) string {
	v := os.Getenv(key)
	if v == "" {
		log.Fatalf("required environment variable %s is not set", key)
	}
	return v
}
```

- [ ] **Step 2: Verify compile**

```bash
cd examples/client && go build .
```

- [ ] **Step 3: Commit**

```bash
git add examples/client/main.go
git commit -m "feat: Go sample client demonstrating registration, signing, dispatch, and WebSocket receipt"
```

---

## Task 15: Final wiring and acceptance check

- [ ] **Step 1: Run full test suite**

```bash
cd server && go test ./... -v 2>&1 | grep -E "^(ok|FAIL|---)"
```

Expected: all packages report `ok`.

- [ ] **Step 2: Vet all packages**

```bash
cd server && go vet ./...
```

Expected: no output.

- [ ] **Step 3: Build the sample client**

```bash
cd examples/client && go build .
```

- [ ] **Step 4: Run release packaging check**

```bash
make dist
test -s com.yountlabs.socket-mode-1.0.0.tar.gz
test -s com.yountlabs.socket-mode-1.0.0.tar.gz.sha256
tar -tzf com.yountlabs.socket-mode-1.0.0.tar.gz | sort
shasum -a 256 -c com.yountlabs.socket-mode-1.0.0.tar.gz.sha256
```

Expected: archive contains `plugin.json`, `server/dist/plugin-linux-amd64`, and `server/dist/plugin-linux-arm64`; checksum verification passes.

- [ ] **Step 5: Manual live smoke test before release**

Install the release bundle on a self-hosted Mattermost instance and run:

```bash
cd examples/client && \
  MM_URL="$MM_URL" \
  MM_TOKEN="$MM_TOKEN" \
  TARGET_TOKEN="$TARGET_TOKEN" \
  TARGET_USER_ID="$TARGET_USER_ID" \
  APP_ID="example-app" \
  APP_SECRET="$APP_SECRET" \
  ./client
```

Expected: the sample client prints `Received custom_com.yountlabs.socket-mode_socket_mode_envelope` and exits successfully.

If no Mattermost instance is available in the implementation environment, do not mark the release-ready acceptance gate complete. Record the missing environment as a skipped manual E2E check in the PR or handoff notes.

- [ ] **Step 6: Verify acceptance criteria against the spec**

Manually confirm:
- `domain.ValidateEnvelope` rejects wrong protocol, bad sig, expired, not-yet-valid, wrong target user, non-null Level 2 reserved fields, and route not allowed — covered by `sign_test.go`
- `ForwardAction` rejects disabled apps, replayed envelopes, team/channel not allowed, and publisher failures — covered by `forward_action_test.go`
- `GET /api/v1/apps/{id}` response never includes secret field — covered by `TestGetApp_SecretOmitted`
- Admin routes return `403` for non-admin users — covered by `TestRegisterApp_AdminOnly`
- `/actions` returns `400` for bad signature — covered by `TestForwardAction_BadSignature`
- HTTP admin and action handlers emit structured outcome events without secrets, signatures, raw bodies, or payloads — covered by `TestRegisterApp_LogsOutcomeWithoutSecrets` and `TestForwardAction_LogsOutcomeWithoutSecrets`
- `make dist` emits a release archive and `.sha256` checksum — covered by Step 4
- `examples/client` can receive the Level 1 WebSocket event during live smoke testing — covered by Step 5

- [ ] **Step 7: Final commit**

Check status first and stage only intended source, docs, and config files:

```bash
git status --short
git add .gitignore go.mod go.sum plugin.json Makefile server examples/client/main.go
git commit -m "chore: final wiring, vet clean, all acceptance criteria covered"
```

---

## Self-Review

**Spec coverage check:**

| Spec section | Covered by |
|---|---|
| §3.1 App type + unexported fields + mutation methods | Task 2 |
| §3.2 AppRepository interface | Task 2 (`domain/app.go`) |
| §3.3 Envelope + ParseEnvelope | Task 3 (`domain/types.go`) |
| §3.4 ValidateEnvelope + canonical string + Level 2 reserved-field rejection | Task 3 (`domain/sign.go`, `sign_test.go`) |
| §3.5 ActionRequest | Task 3 (`domain/types.go`) |
| §3.6 ActionEvent + MattermostActionContext | Task 3 (`domain/types.go`) |
| §3.7 ReplayCache interface | Task 3 (`domain/types.go`) |
| §3.8 Typed domain errors | Task 2 (`domain/errors.go`) |
| §4 Application + Commands + Queries | Task 4 |
| §4.3 ForwardAction sequence | Task 7 |
| §4.5 AppView (Secret omitted) | Task 6 |
| §5.1 Admin REST API + /actions ingress | Tasks 11, 12 |
| §5.2 WebSocket publisher + event type | Task 10 |
| §6.1 KV store adapter | Task 8 |
| §6.2 Replay cache + sweep goroutine | Task 9 |
| §7 Plugin lifecycle composition root | Task 13 |
| §8 Testing tiers | Tasks 2-12 |
| §9 Makefile + plugin.json + checksums | Tasks 1, 15 |
| §10 Sample client receives WebSocket event | Tasks 14, 15 |
| §12 Security: no secrets logged, constant-time sig | Tasks 3, 11, 12 (`hmac.Equal`, structured-log tests) |
| §13 Acceptance criteria | Task 15 |

**Review finding coverage:**

- Go 1.21 router compatibility: Task 11 uses path registrations plus method dispatch.
- Level 2 reserved-field fail-closed behavior: Task 3 parses and rejects non-null reserved fields.
- Sample client WebSocket receive path: Task 14 opens a WebSocket and waits for the custom event; Task 15 makes live receipt a release gate.
- Secret omission: Task 6 removes `Secret` from `AppView`, adds JSON tags, and tests the serialized shape; Task 11 tests the HTTP response keys.
- Target user invariant: Tasks 2, 5, and 11 reject missing `TargetUserID`.
- Observability: Tasks 11 and 12 emit structured, non-secret outcome events.
- Release artifact hygiene: Tasks 1 and 15 generate and verify checksums, ignore generated artifacts, and avoid blanket staging.
