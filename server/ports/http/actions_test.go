package http

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

type actionReplayCache struct {
	seen map[string]bool
}

func newActionReplayCache() *actionReplayCache {
	return &actionReplayCache{seen: map[string]bool{}}
}

func (c *actionReplayCache) Seen(_ context.Context, appID, envelopeID string) (bool, error) {
	return c.seen[appID+"|"+envelopeID], nil
}

func (c *actionReplayCache) Mark(_ context.Context, appID, envelopeID string, _ time.Time) error {
	c.seen[appID+"|"+envelopeID] = true
	return nil
}

type actionPublisher struct {
	published []*domain.ActionEvent
}

func (p *actionPublisher) Publish(_ context.Context, _ string, event *domain.ActionEvent) error {
	p.published = append(p.published, event)
	return nil
}

func newActionTestApplication(t *testing.T, appID string, secret []byte, routes ...string) (app.Application, *actionReplayCache, *actionPublisher) {
	t.Helper()

	return newActionTestApplicationConfig(t, domain.AppConfig{
		AppID:             appID,
		Enabled:           true,
		TargetUserID:      "target-user",
		Secret:            secret,
		AllowedRoutes:     routes,
		AllowedTeamIDs:    []string{"team-1"},
		AllowedChannelIDs: []string{"channel-1"},
	})
}

func newActionTestApplicationConfig(t *testing.T, cfg domain.AppConfig) (app.Application, *actionReplayCache, *actionPublisher) {
	t.Helper()

	repo := newMemoryRepo()
	registered, err := domain.NewApp(cfg)
	if err != nil {
		t.Fatalf("build app: %v", err)
	}
	if err := repo.Save(context.Background(), registered); err != nil {
		t.Fatalf("save app: %v", err)
	}
	replay := newActionReplayCache()
	publisher := &actionPublisher{}
	application := newTestApplication(repo)
	application.Commands.ForwardAction = app.NewForwardActionHandler(repo, replay, publisher)
	return application, replay, publisher
}

func buildActionBody(appID string, secret []byte, route string) []byte {
	payload := json.RawMessage(`{"button":"approve"}`)
	return buildActionBodyWithPayloadValue(appID, secret, route, payload, payload)
}

func buildActionBodyWithPayloadValue(appID string, secret []byte, route string, signedPayload json.RawMessage, deliveredPayload any) []byte {
	now := time.Now().UTC().Truncate(time.Second)
	payloadHash, err := domain.PayloadSHA256Hex(signedPayload)
	if err != nil {
		panic(err)
	}
	envelope := &domain.Envelope{
		Protocol:      "mattermost.socket_mode",
		Version:       1,
		AppID:         appID,
		Route:         route,
		EnvelopeID:    "env-001",
		TargetUserID:  "target-user",
		IssuedAt:      now,
		ExpiresAt:     now.Add(5 * time.Minute),
		Payload:       signedPayload,
		PayloadSHA256: payloadHash,
	}
	envelope.Sig = domain.ComputeSig(secret, envelope)

	body, err := json.Marshal(map[string]any{
		"user_id":    "click-user",
		"user_name":  "alice",
		"channel_id": "channel-1",
		"team_id":    "team-1",
		"post_id":    "post-1",
		"context": map[string]any{
			"protocol":         envelope.Protocol,
			"version":          envelope.Version,
			"app_id":           envelope.AppID,
			"route":            envelope.Route,
			"envelope_id":      envelope.EnvelopeID,
			"target_user_id":   envelope.TargetUserID,
			"issued_at":        envelope.IssuedAt.Unix(),
			"expires_at":       envelope.ExpiresAt.Unix(),
			"expects_response": envelope.ExpectsResponse,
			"payload":          deliveredPayload,
			"payload_sha256":   envelope.PayloadSHA256,
			"sig":              envelope.Sig,
		},
	})
	if err != nil {
		panic(err)
	}
	return body
}

func buildActionBodyWithMattermostFields(appID string, secret []byte, route string) []byte {
	body := buildActionBody(appID, secret, route)
	var callback map[string]any
	if err := json.Unmarshal(body, &callback); err != nil {
		panic(err)
	}
	callback["channel_name"] = "town-square"
	callback["team_domain"] = "example"
	callback["trigger_id"] = "trigger-001"
	callback["type"] = "interactive_message"
	callback["data_source"] = "users"
	callback["selected_option"] = map[string]any{
		"text":  "Approve",
		"value": "approve",
	}

	body, err := json.Marshal(callback)
	if err != nil {
		panic(err)
	}
	return body
}

func TestForwardAction_HTTPHappyPath(t *testing.T) {
	secret := []byte("secret-value")
	application, replay, publisher := newActionTestApplication(t, "app-1", secret, "r")
	handler := NewRouter(application, newTestAPI(t))

	rec := performRequest(handler, http.MethodPost, "/actions", "", string(buildActionBody("app-1", secret, "r")))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if rec.Body.String() != "" {
		t.Fatalf("body = %q, want empty", rec.Body.String())
	}
	if !replay.seen["app-1|env-001"] {
		t.Fatalf("replay cache was not marked")
	}
	if len(publisher.published) != 1 {
		t.Fatalf("published events = %d, want 1", len(publisher.published))
	}
	event := publisher.published[0]
	if event.Mattermost.UserID != "click-user" || event.Mattermost.UserName != "alice" {
		t.Fatalf("Mattermost click user = %#v, want click-user/alice", event.Mattermost)
	}
	if event.Mattermost.TeamID != "team-1" || event.Mattermost.ChannelID != "channel-1" || event.Mattermost.PostID != "post-1" {
		t.Fatalf("Mattermost metadata = %#v, want team/channel/post IDs", event.Mattermost)
	}
}

func TestForwardAction_AllowsMattermostOwnedFields(t *testing.T) {
	secret := []byte("secret-value")
	application, replay, publisher := newActionTestApplication(t, "app-1", secret, "r")
	handler := NewRouter(application, newTestAPI(t))

	rec := performRequest(handler, http.MethodPost, "/actions", "", string(buildActionBodyWithMattermostFields("app-1", secret, "r")))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if !replay.seen["app-1|env-001"] {
		t.Fatalf("replay cache was not marked")
	}
	if len(publisher.published) != 1 {
		t.Fatalf("published events = %d, want 1", len(publisher.published))
	}
}

func TestForwardAction_CanonicalPayloadSurvivesMattermostRemarshal(t *testing.T) {
	secret := []byte("secret-value")
	application, replay, publisher := newActionTestApplication(t, "app-1", secret, "r")
	handler := NewRouter(application, newTestAPI(t))
	body := buildActionBodyWithPayloadValue(
		"app-1",
		secret,
		"r",
		json.RawMessage(`{ "b": 2, "a": 1 }`),
		map[string]any{"a": 1, "b": 2},
	)

	rec := performRequest(handler, http.MethodPost, "/actions", "", string(body))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if !replay.seen["app-1|env-001"] {
		t.Fatalf("replay cache was not marked")
	}
	if len(publisher.published) != 1 {
		t.Fatalf("published events = %d, want 1", len(publisher.published))
	}
}

func TestForwardAction_BadSignature(t *testing.T) {
	secret := []byte("secret-value")
	application, _, publisher := newActionTestApplication(t, "app-1", secret, "r")
	handler := NewRouter(application, newTestAPI(t))

	rec := performRequest(handler, http.MethodPost, "/actions", "", string(buildActionBody("app-1", []byte("wrong-secret"), "r")))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "signature_invalid") {
		t.Fatalf("body = %s, want signature_invalid", rec.Body.String())
	}
	if len(publisher.published) != 0 {
		t.Fatalf("published events = %d, want 0", len(publisher.published))
	}
}

func TestForwardAction_UnknownAppDoesNotExposeRegistrationState(t *testing.T) {
	secret := []byte("secret-value")
	application, _, _ := newActionTestApplication(t, "registered-app", secret, "r")
	handler := NewRouter(application, newTestAPI(t))

	rec := performRequest(handler, http.MethodPost, "/actions", "", string(buildActionBody("missing-app", secret, "r")))

	assertOpaqueActionAuthError(t, rec, "not_found")
}

func TestForwardAction_AppDisabled(t *testing.T) {
	secret := []byte("secret-value")
	application, _, _ := newActionTestApplicationConfig(t, domain.AppConfig{
		AppID:             "app-1",
		Enabled:           false,
		TargetUserID:      "target-user",
		Secret:            secret,
		AllowedRoutes:     []string{"r"},
		AllowedTeamIDs:    []string{"team-1"},
		AllowedChannelIDs: []string{"channel-1"},
	})
	handler := NewRouter(application, newTestAPI(t))

	rec := performRequest(handler, http.MethodPost, "/actions", "", string(buildActionBody("app-1", secret, "r")))

	assertOpaqueActionAuthError(t, rec, "app_disabled")
}

func TestForwardAction_RouteNotAllowed(t *testing.T) {
	secret := []byte("secret-value")
	application, _, _ := newActionTestApplication(t, "app-1", secret, "other-route")
	handler := NewRouter(application, newTestAPI(t))

	rec := performRequest(handler, http.MethodPost, "/actions", "", string(buildActionBody("app-1", secret, "r")))

	assertOpaqueActionAuthError(t, rec, "route_not_allowed")
}

func assertOpaqueActionAuthError(t *testing.T, rec *httptest.ResponseRecorder, leaked string) {
	t.Helper()

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "signature_invalid") {
		t.Fatalf("body = %s, want opaque signature_invalid", body)
	}
	if strings.Contains(body, leaked) {
		t.Fatalf("body = %s, must not leak %q", body, leaked)
	}
}

func TestForwardAction_Replay(t *testing.T) {
	secret := []byte("secret-value")
	application, replay, _ := newActionTestApplication(t, "app-1", secret, "r")
	replay.seen["app-1|env-001"] = true
	handler := NewRouter(application, newTestAPI(t))

	rec := performRequest(handler, http.MethodPost, "/actions", "", string(buildActionBody("app-1", secret, "r")))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "replayed") {
		t.Fatalf("body = %s, want replayed", rec.Body.String())
	}
}

func TestForwardAction_LogsOutcomeWithoutSecrets(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	secret := []byte("secret-value")
	body := buildActionBody("app-logs", secret, "r")
	application, _, _ := newActionTestApplication(t, "app-logs", secret, "r")
	handler := NewRouter(application, newTestAPI(t))

	rec := performRequest(handler, http.MethodPost, "/actions", "", string(body))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var actionLogs []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		if line == "" {
			continue
		}
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log line is not JSON: %v; line: %s", err, line)
		}
		if entry["operation"] == "action_ingress" {
			actionLogs = append(actionLogs, entry)
		}
	}

	if len(actionLogs) != 1 {
		t.Fatalf("action_ingress log count = %d, want 1; logs: %s", len(actionLogs), logs.String())
	}
	actionLog := actionLogs[0]
	for key, want := range map[string]any{
		"operation":      "action_ingress",
		"status":         float64(200),
		"app_id":         "app-logs",
		"route":          "r",
		"envelope_id":    "env-001",
		"target_user_id": "target-user",
		"team_id":        "team-1",
		"channel_id":     "channel-1",
		"post_id":        "post-1",
		"click_user_id":  "click-user",
	} {
		if got := actionLog[key]; got != want {
			t.Fatalf("action log %s = %#v, want %#v; log: %#v", key, got, want, actionLog)
		}
	}
	for _, forbidden := range []string{"secret", "sig", "signature", "payload", "body"} {
		if _, ok := actionLog[forbidden]; ok {
			t.Fatalf("action log contains forbidden key %q: %#v", forbidden, actionLog)
		}
	}
	logText := logs.String()
	for _, forbidden := range []string{"secret-value", string(body), "approve"} {
		if strings.Contains(logText, forbidden) {
			t.Fatalf("log %q contains forbidden value %q", logText, forbidden)
		}
	}
}

func TestForwardAction_InvalidBody(t *testing.T) {
	secret := []byte("secret-value")
	application, _, _ := newActionTestApplication(t, "app-1", secret, "r")
	handler := NewRouter(application, newTestAPI(t))

	rec := performRequest(handler, http.MethodPost, "/actions", "", `{bad-json`)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestForwardAction_InvalidEnvelopeJSONInContext(t *testing.T) {
	secret := []byte("secret-value")
	application, _, _ := newActionTestApplication(t, "app-1", secret, "r")
	handler := NewRouter(application, newTestAPI(t))
	body := `{"user_id":"click-user","channel_id":"channel-1","team_id":"team-1","post_id":"post-1","context":"not an object"}`

	rec := performRequest(handler, http.MethodPost, "/actions", "", body)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestActions_MethodNotAllowed(t *testing.T) {
	secret := []byte("secret-value")
	application, _, _ := newActionTestApplication(t, "app-1", secret, "r")
	handler := NewRouter(application, newTestAPI(t))

	rec := performRequest(handler, http.MethodGet, "/actions", "", "")

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusMethodNotAllowed, rec.Body.String())
	}
}
