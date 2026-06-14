package websocket

import (
	"context"
	"testing"
	"time"

	"github.com/mattermost/mattermost-server/v6/model"
	"github.com/mattermost/mattermost-server/v6/plugin/plugintest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func TestPublisherPublishSendsActionEventAsTargetedWebSocketEvent(t *testing.T) {
	api := &plugintest.API{}
	event := &domain.ActionEvent{
		EnvelopeID:      "env-1",
		AppID:           "app-1",
		Route:           "route-a",
		TargetUserID:    "target-user",
		IssuedAt:        time.Unix(1_700_000_000, 0).UTC(),
		ExpiresAt:       time.Unix(1_700_000_060, 0).UTC(),
		ExpectsResponse: true,
		Payload:         []byte(`{"action":"approve","count":2}`),
		PayloadSHA256:   "payload-hash",
		Mattermost: domain.MattermostActionContext{
			TeamID:    "team-1",
			ChannelID: "channel-1",
			PostID:    "post-1",
			UserID:    "actor-user",
			UserName:  "actor-name",
		},
	}

	api.On(
		"PublishWebSocketEvent",
		EventType,
		mock.MatchedBy(func(data map[string]any) bool {
			assert.Equal(t, "mattermost.socket_mode", data["protocol"])
			assert.Equal(t, 1, data["version"])
			assert.Equal(t, "app-1", data["app_id"])
			assert.Equal(t, "route-a", data["route"])
			assert.Equal(t, "env-1", data["envelope_id"])
			assert.Equal(t, "target-user", data["target_user_id"])
			assert.Equal(t, int64(1_700_000_000), data["issued_at"])
			assert.Equal(t, int64(1_700_000_060), data["expires_at"])
			assert.Equal(t, true, data["expects_response"])
			assert.Equal(t, "payload-hash", data["payload_sha256"])
			assert.NotContains(t, data, "sig")
			assert.NotContains(t, data, "signature")
			assert.NotContains(t, data, "secret")

			mattermost, ok := data["mattermost"].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, "team-1", mattermost["team_id"])
			assert.Equal(t, "channel-1", mattermost["channel_id"])
			assert.Equal(t, "post-1", mattermost["post_id"])
			assert.Equal(t, "actor-user", mattermost["user_id"])
			assert.Equal(t, "actor-name", mattermost["user_name"])

			payload, ok := data["payload"].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, "approve", payload["action"])
			assert.Equal(t, float64(2), payload["count"])
			return true
		}),
		mock.MatchedBy(func(broadcast *model.WebsocketBroadcast) bool {
			return assert.Equal(t, "target-user", broadcast.UserId)
		}),
	).Return()

	publisher := NewPublisher(api)
	require.NoError(t, publisher.Publish(context.Background(), "target-user", event))
	api.AssertExpectations(t)
}

func TestPublisherPublishPreservesInvalidJSONPayloadAsString(t *testing.T) {
	api := &plugintest.API{}
	event := &domain.ActionEvent{
		EnvelopeID:    "env-1",
		AppID:         "app-1",
		Route:         "route-a",
		TargetUserID:  "target-user",
		IssuedAt:      time.Unix(1_700_000_000, 0).UTC(),
		ExpiresAt:     time.Unix(1_700_000_060, 0).UTC(),
		Payload:       []byte(`{"broken":`),
		PayloadSHA256: "payload-hash",
	}

	api.On(
		"PublishWebSocketEvent",
		EventType,
		mock.MatchedBy(func(data map[string]any) bool {
			return assert.Equal(t, `{"broken":`, data["payload"])
		}),
		mock.MatchedBy(func(broadcast *model.WebsocketBroadcast) bool {
			return assert.Equal(t, "target-user", broadcast.UserId)
		}),
	).Return()

	publisher := NewPublisher(api)
	require.NoError(t, publisher.Publish(context.Background(), "target-user", event))
	api.AssertExpectations(t)
}
