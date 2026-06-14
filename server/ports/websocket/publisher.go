package websocket

import (
	"context"
	"encoding/json"

	"github.com/mattermost/mattermost-server/v6/model"
	"github.com/mattermost/mattermost-server/v6/plugin"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

const EventType = "socket_mode_envelope"

var _ app.WebSocketPublisher = (*Publisher)(nil)

type Publisher struct {
	api plugin.API
}

func NewPublisher(api plugin.API) *Publisher {
	return &Publisher{api: api}
}

func (p *Publisher) Publish(_ context.Context, userID string, event *domain.ActionEvent) error {
	data := map[string]any{
		"protocol":         "mattermost.socket_mode",
		"version":          1,
		"app_id":           event.AppID,
		"route":            event.Route,
		"envelope_id":      event.EnvelopeID,
		"target_user_id":   event.TargetUserID,
		"issued_at":        event.IssuedAt.Unix(),
		"expires_at":       event.ExpiresAt.Unix(),
		"expects_response": event.ExpectsResponse,
		"payload_sha256":   event.PayloadSHA256,
		"mattermost": map[string]any{
			"team_id":    event.Mattermost.TeamID,
			"channel_id": event.Mattermost.ChannelID,
			"post_id":    event.Mattermost.PostID,
			"user_id":    event.Mattermost.UserID,
			"user_name":  event.Mattermost.UserName,
		},
		"payload": decodedPayload(event.Payload),
	}

	p.api.PublishWebSocketEvent(EventType, data, &model.WebsocketBroadcast{UserId: userID})
	return nil
}

func decodedPayload(raw json.RawMessage) any {
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return string(raw)
	}
	return payload
}
