package app

import (
	"context"
	"errors"
	"time"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

var errInvalidForwardAction = errors.New("invalid forward action command")

type ForwardActionCommand struct {
	Request *domain.ActionRequest
	Now     time.Time
}

type forwardActionHandler struct {
	repo      domain.AppRepository
	replay    domain.ReplayCache
	publisher WebSocketPublisher
}

func NewForwardActionHandler(repo domain.AppRepository, replay domain.ReplayCache, publisher WebSocketPublisher) ForwardActionHandler {
	return &forwardActionHandler{repo: repo, replay: replay, publisher: publisher}
}

func (h *forwardActionHandler) Handle(ctx context.Context, cmd ForwardActionCommand) error {
	req := cmd.Request
	if req == nil || req.Envelope == nil {
		return errInvalidForwardAction
	}
	env := req.Envelope

	registered, err := h.repo.Get(ctx, env.AppID)
	if err != nil {
		return err
	}
	if registered == nil {
		return errInvalidForwardAction
	}
	if !registered.Enabled() {
		return domain.ErrAppDisabled
	}

	now := cmd.Now
	if now.IsZero() {
		now = time.Now()
	}
	if err := domain.ValidateEnvelope(env, registered, now); err != nil {
		return err
	}
	if !allowlistContainsIfSet(req.TeamID, registered.AllowedTeamIDs()) {
		return domain.ErrTeamNotAllowed
	}
	if !allowlistContainsIfSet(req.ChannelID, registered.AllowedChannelIDs()) {
		return domain.ErrChannelNotAllowed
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
		TargetUserID:    env.TargetUserID,
		IssuedAt:        env.IssuedAt,
		ExpiresAt:       env.ExpiresAt,
		ExpectsResponse: env.ExpectsResponse,
		Payload:         append([]byte{}, env.Payload...),
		PayloadSHA256:   env.PayloadSHA256,
		Mattermost: domain.MattermostActionContext{
			TeamID:    req.TeamID,
			ChannelID: req.ChannelID,
			PostID:    req.PostID,
			UserID:    req.UserID,
			UserName:  req.UserName,
		},
	}

	return h.publisher.Publish(ctx, registered.TargetUserID(), event)
}

func allowlistContainsIfSet(value string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}
