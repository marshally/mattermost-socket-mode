package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"time"
)

// Envelope is the parsed Socket Mode envelope carried in Mattermost action
// context.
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

// ParseEnvelope parses integration.context JSON into an Envelope.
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
type ActionEvent struct {
	EnvelopeID      string
	AppID           string
	Route           string
	TargetUserID    string
	IssuedAt        time.Time
	ExpiresAt       time.Time
	ExpectsResponse bool
	Payload         json.RawMessage
	PayloadSHA256   string
	Mattermost      MattermostActionContext
}

// MattermostActionContext carries Mattermost-side metadata from the action.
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
