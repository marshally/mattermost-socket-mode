package http

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

type adminHandlers struct {
	application app.Application
}

type errorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message"`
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
	DisplayName         string    `json:"display_name"`
	Enabled             *bool     `json:"enabled"`
	TargetUserID        string    `json:"target_user_id"`
	Secret              string    `json:"secret"`
	AllowedRoutes       []string  `json:"allowed_routes"`
	AllowedTeamIDs      *[]string `json:"allowed_team_ids"`
	AllowedChannelIDs   *[]string `json:"allowed_channel_ids"`
	SkewSeconds         int       `json:"skew_seconds"`
	ReplayWindowSeconds int       `json:"replay_window_seconds"`
}

func (h *adminHandlers) apps(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		h.registerApp(w, r)
	case http.MethodGet:
		h.listApps(w, r)
	default:
		methodOnly(w, r, http.MethodGet, http.MethodPost)
	}
}

func (h *adminHandlers) appByID(w http.ResponseWriter, r *http.Request) {
	appID := strings.TrimPrefix(r.URL.Path, "/api/v1/apps/")
	if appID == "" || strings.Contains(appID, "/") {
		http.NotFound(w, r)
		return
	}

	switch r.Method {
	case http.MethodGet:
		h.getApp(w, r, appID)
	case http.MethodPut:
		h.updateApp(w, r, appID)
	case http.MethodDelete:
		h.deleteApp(w, r, appID)
	default:
		methodOnly(w, r, http.MethodGet, http.MethodPut, http.MethodDelete)
	}
}

func (h *adminHandlers) registerApp(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	status := http.StatusCreated
	fields := map[string]any{"context": r.Context()}
	defer func() { recordOutcome("admin_register_app", started, status, fields) }()

	var req registerAppRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		status = http.StatusBadRequest
		fields["error_class"] = "invalid_json"
		writeError(w, status, "invalid_json", "invalid JSON request body")
		return
	}
	fields["app_id"] = req.AppID
	fields["target_user_id"] = req.TargetUserID
	fields["route_count"] = len(req.AllowedRoutes)
	fields["team_allowlist_count"] = len(req.AllowedTeamIDs)
	fields["channel_allowlist_count"] = len(req.AllowedChannelIDs)

	secret, err := decodeOptionalSecret(req.Secret)
	if err != nil || len(secret) == 0 {
		status = http.StatusBadRequest
		fields["error_class"] = "invalid_credential"
		writeError(w, status, "invalid_secret", "secret must be valid base64")
		return
	}

	err = h.application.Commands.RegisterApp.Handle(r.Context(), app.RegisterAppCommand{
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
	})
	if err != nil {
		status = statusForError(err)
		fields["error_class"] = errorClass(err)
		writeAppError(w, status, fields["error_class"].(string), err)
		return
	}

	writeJSON(w, status, map[string]string{"app_id": req.AppID})
}

func (h *adminHandlers) listApps(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	status := http.StatusOK
	fields := map[string]any{"context": r.Context()}
	defer func() { recordOutcome("admin_list_apps", started, status, fields) }()

	apps, err := h.application.Queries.ListApps.Handle(r.Context())
	if err != nil {
		status = statusForError(err)
		fields["error_class"] = errorClass(err)
		writeAppError(w, status, fields["error_class"].(string), err)
		return
	}
	writeJSON(w, status, apps)
}

func (h *adminHandlers) getApp(w http.ResponseWriter, r *http.Request, appID string) {
	started := time.Now()
	status := http.StatusOK
	fields := map[string]any{"context": r.Context(), "app_id": appID}
	defer func() { recordOutcome("admin_get_app", started, status, fields) }()

	view, err := h.application.Queries.GetApp.Handle(r.Context(), appID)
	if err != nil {
		status = statusForError(err)
		fields["error_class"] = errorClass(err)
		writeAppError(w, status, fields["error_class"].(string), err)
		return
	}
	writeJSON(w, status, view)
}

func (h *adminHandlers) updateApp(w http.ResponseWriter, r *http.Request, appID string) {
	started := time.Now()
	status := http.StatusOK
	fields := map[string]any{"context": r.Context(), "app_id": appID}
	defer func() { recordOutcome("admin_update_app", started, status, fields) }()

	var req updateAppRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		status = http.StatusBadRequest
		fields["error_class"] = "invalid_json"
		writeError(w, status, "invalid_json", "invalid JSON request body")
		return
	}
	fields["target_user_id"] = req.TargetUserID
	fields["route_count"] = len(req.AllowedRoutes)
	if req.AllowedTeamIDs != nil {
		fields["team_allowlist_count"] = len(*req.AllowedTeamIDs)
	}
	if req.AllowedChannelIDs != nil {
		fields["channel_allowlist_count"] = len(*req.AllowedChannelIDs)
	}

	secret, err := decodeOptionalSecret(req.Secret)
	if err != nil {
		status = http.StatusBadRequest
		fields["error_class"] = "invalid_credential"
		writeError(w, status, "invalid_secret", "secret must be valid base64")
		return
	}

	cmd := app.UpdateAppCommand{
		AppID:               appID,
		DisplayName:         req.DisplayName,
		Enabled:             req.Enabled,
		TargetUserID:        req.TargetUserID,
		Secret:              secret,
		AllowedRoutes:       req.AllowedRoutes,
		SkewSeconds:         req.SkewSeconds,
		ReplayWindowSeconds: req.ReplayWindowSeconds,
	}
	if req.AllowedTeamIDs != nil {
		cmd.AllowedTeamIDs = *req.AllowedTeamIDs
	}
	if req.AllowedChannelIDs != nil {
		cmd.AllowedChannelIDs = *req.AllowedChannelIDs
	}

	err = h.application.Commands.UpdateApp.Handle(r.Context(), cmd)
	if err != nil {
		status = statusForError(err)
		fields["error_class"] = errorClass(err)
		writeAppError(w, status, fields["error_class"].(string), err)
		return
	}

	view, err := h.application.Queries.GetApp.Handle(r.Context(), appID)
	if err != nil {
		status = statusForError(err)
		fields["error_class"] = errorClass(err)
		writeAppError(w, status, fields["error_class"].(string), err)
		return
	}
	writeJSON(w, status, view)
}

func (h *adminHandlers) deleteApp(w http.ResponseWriter, r *http.Request, appID string) {
	started := time.Now()
	status := http.StatusNoContent
	fields := map[string]any{"context": r.Context(), "app_id": appID}
	defer func() { recordOutcome("admin_delete_app", started, status, fields) }()

	if err := h.application.Commands.DeleteApp.Handle(r.Context(), appID); err != nil {
		status = statusForError(err)
		fields["error_class"] = errorClass(err)
		writeAppError(w, status, fields["error_class"].(string), err)
		return
	}
	w.WriteHeader(status)
}

func decodeOptionalSecret(encoded string) ([]byte, error) {
	if encoded == "" {
		return nil, nil
	}
	return base64.StdEncoding.DecodeString(encoded)
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("request body must contain only one JSON value")
		}
		return fmt.Errorf("request body must contain only one JSON value: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorResponse{Error: code, Message: message})
}

func writeAppError(w http.ResponseWriter, status int, code string, err error) {
	if status == http.StatusInternalServerError {
		writeError(w, status, code, "internal server error")
		return
	}
	writeError(w, status, code, err.Error())
}

func statusForError(err error) int {
	switch {
	case errors.Is(err, domain.ErrInvalidApp):
		return http.StatusBadRequest
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, app.ErrAppAlreadyRegistered):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

func errorClass(err error) string {
	switch {
	case errors.Is(err, domain.ErrInvalidApp):
		return "invalid_app"
	case errors.Is(err, domain.ErrNotFound):
		return "not_found"
	case errors.Is(err, app.ErrAppAlreadyRegistered):
		return "already_registered"
	default:
		return "internal_error"
	}
}
