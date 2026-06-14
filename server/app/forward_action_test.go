package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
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
	ctx := context.Background()
	now := time.Date(2026, 6, 14, 12, 0, 0, 0, time.UTC)
	secret := []byte("secret")
	repo := newMockRepo()
	require.NoError(t, repo.Save(ctx, mustAppConfig(domain.AppConfig{
		AppID:             "app1",
		Enabled:           true,
		TargetUserID:      "target-user",
		Secret:            secret,
		AllowedRoutes:     []string{"route1"},
		AllowedTeamIDs:    []string{"team1"},
		AllowedChannelIDs: []string{"chan1"},
	})))
	replay := newMockReplay()
	publisher := &mockPublisher{}
	handler := app.NewForwardActionHandler(repo, replay, publisher)

	err := handler.Handle(ctx, buildForwardCmd("app1", secret, "route1", now))

	require.NoError(t, err)
	require.Len(t, publisher.published, 1)
	assert.Equal(t, "target-user", publisher.published[0].userID)
	event := publisher.published[0].event
	require.NotNil(t, event)
	assert.Equal(t, "env-001", event.EnvelopeID)
	assert.Equal(t, "app1", event.AppID)
	assert.Equal(t, "route1", event.Route)
	assert.Equal(t, "target-user", event.TargetUserID)
	assert.Equal(t, now, event.IssuedAt)
	assert.Equal(t, now.Add(300*time.Second), event.ExpiresAt)
	assert.False(t, event.ExpectsResponse)
	assert.JSONEq(t, `{"k":"v"}`, string(event.Payload))
	assert.Equal(t, domain.SHA256Hex(json.RawMessage(`{"k":"v"}`)), event.PayloadSHA256)
	assert.Equal(t, domain.MattermostActionContext{
		TeamID:    "team1",
		ChannelID: "chan1",
		PostID:    "post1",
		UserID:    "user1",
		UserName:  "alice",
	}, event.Mattermost)
	assert.True(t, replay.seen["app1|env-001"])

	encoded, err := json.Marshal(event)
	require.NoError(t, err)
	assert.NotContains(t, strings.ToLower(string(encoded)), "sig")
}

func TestForwardAction_AppNotFound(t *testing.T) {
	handler := app.NewForwardActionHandler(newMockRepo(), newMockReplay(), &mockPublisher{})
	now := time.Date(2026, 6, 14, 12, 0, 0, 0, time.UTC)

	err := handler.Handle(context.Background(), buildForwardCmd("missing", []byte("secret"), "route1", now))

	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func TestForwardAction_AppDisabled(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 6, 14, 12, 0, 0, 0, time.UTC)
	secret := []byte("secret")
	repo := newMockRepo()
	require.NoError(t, repo.Save(ctx, mustAppConfig(domain.AppConfig{
		AppID:         "app1",
		Enabled:       false,
		TargetUserID:  "target-user",
		Secret:        secret,
		AllowedRoutes: []string{"route1"},
	})))
	publisher := &mockPublisher{}
	handler := app.NewForwardActionHandler(repo, newMockReplay(), publisher)

	err := handler.Handle(ctx, buildForwardCmd("app1", secret, "route1", now))

	assert.ErrorIs(t, err, domain.ErrAppDisabled)
	assert.Empty(t, publisher.published)
}

func TestForwardAction_Replayed(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 6, 14, 12, 0, 0, 0, time.UTC)
	secret := []byte("secret")
	repo := newMockRepo()
	require.NoError(t, repo.Save(ctx, mustForwardActionApp(secret)))
	replay := newMockReplay()
	replay.seen["app1|env-001"] = true
	publisher := &mockPublisher{}
	handler := app.NewForwardActionHandler(repo, replay, publisher)

	err := handler.Handle(ctx, buildForwardCmd("app1", secret, "route1", now))

	assert.ErrorIs(t, err, domain.ErrReplayed)
	assert.Empty(t, publisher.published)
}

func TestForwardAction_TeamNotAllowed(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 6, 14, 12, 0, 0, 0, time.UTC)
	secret := []byte("secret")
	repo := newMockRepo()
	require.NoError(t, repo.Save(ctx, mustAppConfig(domain.AppConfig{
		AppID:          "app1",
		Enabled:        true,
		TargetUserID:   "target-user",
		Secret:         secret,
		AllowedRoutes:  []string{"route1"},
		AllowedTeamIDs: []string{"other-team"},
	})))
	publisher := &mockPublisher{}
	handler := app.NewForwardActionHandler(repo, newMockReplay(), publisher)

	err := handler.Handle(ctx, buildForwardCmd("app1", secret, "route1", now))

	assert.ErrorIs(t, err, domain.ErrTeamNotAllowed)
	assert.Empty(t, publisher.published)
}

func TestForwardAction_ChannelNotAllowed(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 6, 14, 12, 0, 0, 0, time.UTC)
	secret := []byte("secret")
	repo := newMockRepo()
	require.NoError(t, repo.Save(ctx, mustAppConfig(domain.AppConfig{
		AppID:             "app1",
		Enabled:           true,
		TargetUserID:      "target-user",
		Secret:            secret,
		AllowedRoutes:     []string{"route1"},
		AllowedChannelIDs: []string{"other-channel"},
	})))
	publisher := &mockPublisher{}
	handler := app.NewForwardActionHandler(repo, newMockReplay(), publisher)

	err := handler.Handle(ctx, buildForwardCmd("app1", secret, "route1", now))

	assert.ErrorIs(t, err, domain.ErrChannelNotAllowed)
	assert.Empty(t, publisher.published)
}

func TestForwardAction_InvalidSignatureDoesNotMarkReplayOrPublish(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 6, 14, 12, 0, 0, 0, time.UTC)
	secret := []byte("secret")
	repo := newMockRepo()
	require.NoError(t, repo.Save(ctx, mustForwardActionApp(secret)))
	replay := newMockReplay()
	publisher := &mockPublisher{}
	handler := app.NewForwardActionHandler(repo, replay, publisher)
	cmd := buildForwardCmd("app1", secret, "route1", now)
	cmd.Request.Envelope.Sig = "not-a-valid-signature"

	err := handler.Handle(ctx, cmd)

	assert.ErrorIs(t, err, domain.ErrSignatureInvalid)
	assert.Empty(t, replay.seen)
	assert.Empty(t, publisher.published)
}

func TestForwardAction_UsesCommandClockWithoutFallback(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	secret := []byte("secret")
	repo := newMockRepo()
	require.NoError(t, repo.Save(ctx, mustForwardActionApp(secret)))
	replay := newMockReplay()
	publisher := &mockPublisher{}
	handler := app.NewForwardActionHandler(repo, replay, publisher)
	cmd := buildForwardCmd("app1", secret, "route1", now)
	cmd.Now = time.Time{}

	err := handler.Handle(ctx, cmd)

	assert.ErrorIs(t, err, domain.ErrExpired)
	assert.Empty(t, replay.seen)
	assert.Empty(t, publisher.published)
}

func TestForwardAction_ReplaySeenErrorPropagates(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 6, 14, 12, 0, 0, 0, time.UTC)
	secret := []byte("secret")
	repo := newMockRepo()
	require.NoError(t, repo.Save(ctx, mustForwardActionApp(secret)))
	replay := newMockReplay()
	replay.seenErr = errors.New("seen failed")
	publisher := &mockPublisher{}
	handler := app.NewForwardActionHandler(repo, replay, publisher)

	err := handler.Handle(ctx, buildForwardCmd("app1", secret, "route1", now))

	assert.ErrorIs(t, err, replay.seenErr)
	assert.Empty(t, publisher.published)
}

func TestForwardAction_ReplayMarkErrorPropagatesAndDoesNotPublish(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 6, 14, 12, 0, 0, 0, time.UTC)
	secret := []byte("secret")
	repo := newMockRepo()
	require.NoError(t, repo.Save(ctx, mustForwardActionApp(secret)))
	replay := newMockReplay()
	replay.markErr = errors.New("mark failed")
	publisher := &mockPublisher{}
	handler := app.NewForwardActionHandler(repo, replay, publisher)

	err := handler.Handle(ctx, buildForwardCmd("app1", secret, "route1", now))

	assert.ErrorIs(t, err, replay.markErr)
	assert.Empty(t, replay.seen)
	assert.Empty(t, publisher.published)
}

func TestForwardAction_PublisherErrorPropagatesAfterMark(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 6, 14, 12, 0, 0, 0, time.UTC)
	secret := []byte("secret")
	repo := newMockRepo()
	require.NoError(t, repo.Save(ctx, mustForwardActionApp(secret)))
	replay := newMockReplay()
	publisher := &mockPublisher{err: errors.New("publish failed")}
	handler := app.NewForwardActionHandler(repo, replay, publisher)

	err := handler.Handle(ctx, buildForwardCmd("app1", secret, "route1", now))

	assert.ErrorIs(t, err, publisher.err)
	assert.True(t, replay.seen["app1|env-001"])
	assert.Empty(t, publisher.published)
}

func mustForwardActionApp(secret []byte) *domain.App {
	return mustAppConfig(domain.AppConfig{
		AppID:         "app1",
		Enabled:       true,
		TargetUserID:  "target-user",
		Secret:        secret,
		AllowedRoutes: []string{"route1"},
	})
}
