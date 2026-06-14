package http

import (
	"net/http"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
)

func handleForwardAction(_ app.Application) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !methodOnly(w, r, http.MethodPost) {
			return
		}
		writeError(w, http.StatusNotImplemented, "not_implemented", "actions are not implemented yet")
	})
}
