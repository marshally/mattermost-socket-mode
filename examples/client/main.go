package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/mattermost/mattermost-server/v6/model"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

const (
	pluginID         = "com.yountlabs.socket-mode"
	eventType        = "custom_" + pluginID + "_socket_mode_envelope"
	sampleRoute      = "sample.action"
	requestTimeout   = 15 * time.Second
	websocketWait    = 30 * time.Second
	envelopeLifetime = 5 * time.Minute
)

type config struct {
	MattermostURL string
	AdminToken    string
	TargetToken   string
	AppID         string
	AppSecretB64  string
	AppSecret     []byte
	TargetUserID  string
}

type registerAppRequest struct {
	AppID               string   `json:"app_id"`
	DisplayName         string   `json:"display_name"`
	Enabled             bool     `json:"enabled"`
	TargetUserID        string   `json:"target_user_id"`
	Secret              string   `json:"secret"`
	AllowedRoutes       []string `json:"allowed_routes"`
	AllowedTeamIDs      []string `json:"allowed_team_ids"`
	AllowedChannelIDs   []string `json:"allowed_channel_ids"`
	SkewSeconds         int      `json:"skew_seconds"`
	ReplayWindowSeconds int      `json:"replay_window_seconds"`
}

type updateAppRequest struct {
	DisplayName         string   `json:"display_name"`
	Enabled             *bool    `json:"enabled"`
	TargetUserID        string   `json:"target_user_id"`
	Secret              string   `json:"secret"`
	AllowedRoutes       []string `json:"allowed_routes"`
	AllowedTeamIDs      []string `json:"allowed_team_ids"`
	AllowedChannelIDs   []string `json:"allowed_channel_ids"`
	SkewSeconds         int      `json:"skew_seconds"`
	ReplayWindowSeconds int      `json:"replay_window_seconds"`
}

type actionCallbackRequest struct {
	UserID    string          `json:"user_id"`
	UserName  string          `json:"user_name"`
	ChannelID string          `json:"channel_id"`
	TeamID    string          `json:"team_id"`
	PostID    string          `json:"post_id"`
	Context   json.RawMessage `json:"context"`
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

func main() {
	cfg := loadConfig()
	client := &http.Client{Timeout: requestTimeout}
	ctx := context.Background()

	if err := registerApp(ctx, client, cfg); err != nil {
		log.Fatalf("register app: %v", err)
	}
	log.Printf("registered app %q for target user %q", cfg.AppID, cfg.TargetUserID)

	ws, err := openWebSocket(cfg)
	if err != nil {
		log.Fatalf("open Mattermost WebSocket: %v", err)
	}
	defer ws.Close()
	ws.Listen()
	log.Printf("opened target-user WebSocket and waiting for %q", eventType)

	env, err := buildEnvelope(cfg, []byte(`{"example":"hello from the Go sample client"}`))
	if err != nil {
		log.Fatalf("build signed envelope: %v", err)
	}

	if err := postActionCallback(ctx, client, cfg, env); err != nil {
		log.Fatalf("post action callback: %v", err)
	}
	log.Printf("posted signed action callback for envelope %q", env.EnvelopeID)

	event, err := waitForSocketModeEvent(ws, env.EnvelopeID, websocketWait)
	if err != nil {
		log.Fatalf("wait for WebSocket event: %v", err)
	}

	pretty, err := json.MarshalIndent(event.GetData(), "", "  ")
	if err != nil {
		log.Fatalf("format WebSocket event: %v", err)
	}
	fmt.Printf("received %s:\n%s\n", event.EventType(), pretty)
}

func loadConfig() config {
	mmURL := requiredEnv("MM_URL", "set MM_URL to the Mattermost site URL, for example http://localhost:8065")
	normalizedURL, err := normalizeMattermostURL(mmURL)
	if err != nil {
		log.Fatalf("MM_URL is invalid: %v", err)
	}

	secretB64 := requiredEnv("APP_SECRET", "set APP_SECRET to the base64-encoded shared HMAC secret for APP_ID")
	secret, err := base64.StdEncoding.DecodeString(secretB64)
	if err != nil || len(secret) == 0 {
		log.Fatalf("APP_SECRET must be a non-empty base64-encoded shared HMAC secret")
	}

	return config{
		MattermostURL: normalizedURL,
		AdminToken:    requiredEnv("MM_TOKEN", "set MM_TOKEN to a Mattermost system-admin personal access token"),
		TargetToken:   requiredEnv("TARGET_TOKEN", "set TARGET_TOKEN to a personal access token for TARGET_USER_ID"),
		AppID:         requiredEnv("APP_ID", "set APP_ID to the socket-mode app id to register"),
		AppSecretB64:  secretB64,
		AppSecret:     secret,
		TargetUserID:  requiredEnv("TARGET_USER_ID", "set TARGET_USER_ID to the user id that should receive WebSocket events"),
	}
}

func requiredEnv(name, hint string) string {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		log.Fatalf("%s is required; %s", name, hint)
	}
	return value
}

func registerApp(ctx context.Context, client *http.Client, cfg config) error {
	req := registerAppRequest{
		AppID:               cfg.AppID,
		DisplayName:         "Go Sample Client",
		Enabled:             true,
		TargetUserID:        cfg.TargetUserID,
		Secret:              cfg.AppSecretB64,
		AllowedRoutes:       []string{sampleRoute},
		AllowedTeamIDs:      []string{},
		AllowedChannelIDs:   []string{},
		SkewSeconds:         300,
		ReplayWindowSeconds: 300,
	}
	status, body, err := sendJSON(ctx, client, http.MethodPost, pluginURL(cfg.MattermostURL, "/api/v1/apps"), cfg.AdminToken, req)
	if err != nil {
		return err
	}
	switch status {
	case http.StatusCreated:
		return nil
	case http.StatusConflict:
		log.Printf("app %q already exists; refreshing registration with PUT", cfg.AppID)
		return updateApp(ctx, client, cfg)
	default:
		return unexpectedStatus(http.MethodPost, pluginURL(cfg.MattermostURL, "/api/v1/apps"), status, http.StatusCreated, body)
	}
}

func updateApp(ctx context.Context, client *http.Client, cfg config) error {
	enabled := true
	req := updateAppRequest{
		DisplayName:         "Go Sample Client",
		Enabled:             &enabled,
		TargetUserID:        cfg.TargetUserID,
		Secret:              cfg.AppSecretB64,
		AllowedRoutes:       []string{sampleRoute},
		AllowedTeamIDs:      []string{},
		AllowedChannelIDs:   []string{},
		SkewSeconds:         300,
		ReplayWindowSeconds: 300,
	}
	endpoint := pluginURL(cfg.MattermostURL, "/api/v1/apps/"+url.PathEscape(cfg.AppID))
	status, body, err := sendJSON(ctx, client, http.MethodPut, endpoint, cfg.AdminToken, req)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return unexpectedStatus(http.MethodPut, endpoint, status, http.StatusOK, body)
	}
	return nil
}

func openWebSocket(cfg config) (*model.WebSocketClient, error) {
	wsURL, err := websocketBaseURL(cfg.MattermostURL)
	if err != nil {
		return nil, err
	}
	return model.NewWebSocketClient4(wsURL, cfg.TargetToken)
}

func buildEnvelope(cfg config, payload json.RawMessage) (*envelope, error) {
	now := time.Now().UTC().Truncate(time.Second)
	envelopeID, err := randomEnvelopeID()
	if err != nil {
		return nil, err
	}

	env := &envelope{
		Protocol:        "mattermost.socket_mode",
		Version:         1,
		AppID:           cfg.AppID,
		Route:           sampleRoute,
		EnvelopeID:      envelopeID,
		TargetUserID:    cfg.TargetUserID,
		IssuedAt:        now.Unix(),
		ExpiresAt:       now.Add(envelopeLifetime).Unix(),
		ExpectsResponse: false,
		Payload:         payload,
	}
	payloadHash, err := domain.PayloadSHA256Hex(payload)
	if err != nil {
		return nil, fmt.Errorf("hash canonical payload: %w", err)
	}
	env.PayloadSHA256 = payloadHash
	env.Sig = computeSig(cfg.AppSecret, env)
	return env, nil
}

func postActionCallback(ctx context.Context, client *http.Client, cfg config, env *envelope) error {
	contextJSON, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("marshal envelope: %w", err)
	}

	body := actionCallbackRequest{
		UserID:    "sample-click-user",
		UserName:  "sample-client",
		ChannelID: "sample-channel",
		TeamID:    "sample-team",
		PostID:    "sample-post",
		Context:   contextJSON,
	}
	endpoint := pluginURL(cfg.MattermostURL, "/actions")
	status, responseBody, err := sendJSON(ctx, client, http.MethodPost, endpoint, "", body)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return unexpectedStatus(http.MethodPost, endpoint, status, http.StatusOK, responseBody)
	}
	return nil
}

func sendJSON(ctx context.Context, client *http.Client, method, endpoint, bearerToken string, body any) (int, string, error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return 0, "", fmt.Errorf("marshal request body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return 0, "", fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, "", fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	responseBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return resp.StatusCode, strings.TrimSpace(string(responseBody)), nil
}

func unexpectedStatus(method, endpoint string, got, want int, responseBody string) error {
	if responseBody == "" {
		return fmt.Errorf("%s %s returned %d, want %d", method, endpoint, got, want)
	}
	return fmt.Errorf("%s %s returned %d, want %d: %s", method, endpoint, got, want, responseBody)
}

func pluginURL(base, path string) string {
	root := strings.TrimRight(base, "/")
	return root + "/plugins/" + pluginID + path
}

func normalizeMattermostURL(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("parse MM_URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("scheme must be http or https")
	}
	if parsed.Host == "" {
		return "", fmt.Errorf("host is required")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func websocketBaseURL(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("parse MM_URL: %w", err)
	}
	switch parsed.Scheme {
	case "http":
		parsed.Scheme = "ws"
	case "https":
		parsed.Scheme = "wss"
	default:
		return "", fmt.Errorf("MM_URL must use http or https scheme")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func randomEnvelopeID() (string, error) {
	var randomBytes [16]byte
	if _, err := rand.Read(randomBytes[:]); err != nil {
		return "", fmt.Errorf("generate envelope id: %w", err)
	}
	return "sample-" + hex.EncodeToString(randomBytes[:]), nil
}

func computeSig(secret []byte, env *envelope) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(canonicalString(env)))
	return hex.EncodeToString(mac.Sum(nil))
}

func canonicalString(env *envelope) string {
	return strings.Join([]string{
		"mattermost.socket_mode.v1",
		"app_id:" + env.AppID,
		"route:" + env.Route,
		"envelope_id:" + env.EnvelopeID,
		"target_user_id:" + env.TargetUserID,
		"issued_at:" + fmt.Sprintf("%d", env.IssuedAt),
		"expires_at:" + fmt.Sprintf("%d", env.ExpiresAt),
		"expects_response:false",
		"payload_sha256:" + env.PayloadSHA256,
	}, "\n")
}

func waitForSocketModeEvent(ws *model.WebSocketClient, envelopeID string, timeout time.Duration) (*model.WebSocketEvent, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	for {
		select {
		case event, ok := <-ws.EventChannel:
			if !ok {
				return nil, errors.New("Mattermost WebSocket event channel closed")
			}
			if event.EventType() != eventType {
				continue
			}
			if fmt.Sprint(event.GetData()["envelope_id"]) != envelopeID {
				continue
			}
			return event, nil
		case response, ok := <-ws.ResponseChannel:
			if !ok {
				return nil, errors.New("Mattermost WebSocket response channel closed")
			}
			if response.Status == model.StatusFail {
				return nil, fmt.Errorf("Mattermost WebSocket response failed: %v", response.Error)
			}
		case timedOut, ok := <-ws.PingTimeoutChannel:
			if ok && timedOut {
				return nil, errors.New("Mattermost WebSocket ping timeout")
			}
		case <-timer.C:
			if ws.ListenError != nil {
				return nil, fmt.Errorf("Mattermost WebSocket listen error: %v", ws.ListenError)
			}
			return nil, fmt.Errorf("timed out after %s waiting for %s envelope %q", timeout, eventType, envelopeID)
		}
	}
}
