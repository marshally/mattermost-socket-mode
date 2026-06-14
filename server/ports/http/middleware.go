package http

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/mattermost/mattermost-server/v6/plugin"
)

const mattermostUserIDHeader = "Mattermost-User-Id"

func requireSysAdmin(api plugin.API, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID := r.Header.Get(mattermostUserIDHeader)
		if userID == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized", "missing Mattermost user")
			return
		}

		user, appErr := api.GetUser(userID)
		if appErr != nil || user == nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "unknown Mattermost user")
			return
		}
		if !user.IsSystemAdmin() {
			writeError(w, http.StatusForbidden, "forbidden", "system admin required")
			return
		}

		next.ServeHTTP(w, r)
	})
}

func methodOnly(w http.ResponseWriter, r *http.Request, methods ...string) bool {
	for _, method := range methods {
		if r.Method == method {
			return true
		}
	}
	w.Header().Set("Allow", strings.Join(methods, ", "))
	writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	return false
}

func recordOutcome(operation string, started time.Time, status int, fields map[string]any) {
	attrs := []slog.Attr{
		slog.String("operation", operation),
		slog.Int("status", status),
		slog.Int64("duration_ms", time.Since(started).Milliseconds()),
	}
	for _, key := range []string{
		"app_id",
		"target_user_id",
		"route",
		"envelope_id",
		"team_id",
		"channel_id",
		"post_id",
		"click_user_id",
		"route_count",
		"team_allowlist_count",
		"channel_allowlist_count",
		"error_class",
	} {
		value, ok := fields[key]
		if !ok {
			continue
		}
		attrs = append(attrs, slog.Any(key, value))
	}
	slog.LogAttrs(contextFromFields(fields), slog.LevelInfo, operation, attrs...)
}

func contextFromFields(fields map[string]any) context.Context {
	if ctx, ok := fields["context"].(context.Context); ok && ctx != nil {
		return ctx
	}
	return context.Background()
}
