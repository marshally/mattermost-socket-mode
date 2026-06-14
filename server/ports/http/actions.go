package http

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

type actionIngressRequest struct {
	UserID    string          `json:"user_id"`
	UserName  string          `json:"user_name"`
	ChannelID string          `json:"channel_id"`
	TeamID    string          `json:"team_id"`
	PostID    string          `json:"post_id"`
	Context   json.RawMessage `json:"context"`
}

func handleForwardAction(application app.Application) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !methodOnly(w, r, http.MethodPost) {
			return
		}

		started := time.Now()
		status := http.StatusOK
		fields := map[string]any{"context": r.Context()}
		defer func() { recordActionOutcome(started, status, fields) }()

		var req actionIngressRequest
		if err := decodeJSONBody(w, r, &req); err != nil {
			status = http.StatusBadRequest
			fields["error_class"] = "invalid_json"
			writeError(w, status, "invalid_json", "invalid JSON request body")
			return
		}

		envelope, err := domain.ParseEnvelope(req.Context)
		if err != nil {
			status = http.StatusBadRequest
			fields["error_class"] = "signature_invalid"
			writeError(w, status, "signature_invalid", "invalid action envelope")
			return
		}
		fields["app_id"] = envelope.AppID
		fields["route"] = envelope.Route
		fields["envelope_id"] = envelope.EnvelopeID
		fields["target_user_id"] = envelope.TargetUserID
		fields["team_id"] = req.TeamID
		fields["channel_id"] = req.ChannelID
		fields["post_id"] = req.PostID
		fields["click_user_id"] = req.UserID

		cmd := app.ForwardActionCommand{
			Request: &domain.ActionRequest{
				Envelope:  envelope,
				TeamID:    req.TeamID,
				ChannelID: req.ChannelID,
				PostID:    req.PostID,
				UserID:    req.UserID,
				UserName:  req.UserName,
			},
			Now: time.Now(),
		}
		if err := application.Commands.ForwardAction.Handle(r.Context(), cmd); err != nil {
			status = statusForActionError(err)
			fields["error_class"] = actionErrorClass(err)
			writeAppError(w, status, fields["error_class"].(string), err)
			return
		}

		w.WriteHeader(status)
	})
}

func statusForActionError(err error) int {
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

func actionErrorClass(err error) string {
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

func recordActionOutcome(started time.Time, status int, fields map[string]any) {
	recordOutcome("action_ingress", started, status, fields)

	attrs := []slog.Attr{
		slog.String("operation", "action_ingress"),
		slog.Int("status", status),
		slog.Int64("duration_ms", time.Since(started).Milliseconds()),
	}
	for _, key := range []string{
		"app_id",
		"route",
		"envelope_id",
		"target_user_id",
		"team_id",
		"channel_id",
		"post_id",
		"click_user_id",
		"error_class",
	} {
		value, ok := fields[key]
		if !ok {
			continue
		}
		attrs = append(attrs, slog.Any(key, value))
	}
	slog.LogAttrs(contextFromFields(fields), slog.LevelInfo, "action_ingress", attrs...)
}
