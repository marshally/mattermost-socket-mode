package http

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mattermost/mattermost-server/v6/model"
	"github.com/mattermost/mattermost-server/v6/plugin/plugintest"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

type memoryRepo struct {
	apps    map[string]*domain.App
	saveErr error
}

func newMemoryRepo() *memoryRepo {
	return &memoryRepo{apps: map[string]*domain.App{}}
}

func cloneTestApp(a *domain.App) *domain.App {
	cloned, err := domain.NewApp(a.Data())
	if err != nil {
		panic(err)
	}
	return cloned
}

func (r *memoryRepo) Get(_ context.Context, appID string) (*domain.App, error) {
	a, ok := r.apps[appID]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return cloneTestApp(a), nil
}

func (r *memoryRepo) Save(_ context.Context, a *domain.App) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	r.apps[a.AppID()] = cloneTestApp(a)
	return nil
}

func (r *memoryRepo) Delete(_ context.Context, appID string) error {
	if _, ok := r.apps[appID]; !ok {
		return domain.ErrNotFound
	}
	delete(r.apps, appID)
	return nil
}

func (r *memoryRepo) List(_ context.Context) ([]*domain.App, error) {
	apps := make([]*domain.App, 0, len(r.apps))
	for _, a := range r.apps {
		apps = append(apps, cloneTestApp(a))
	}
	return apps, nil
}

func newTestApplication(repo domain.AppRepository) app.Application {
	return app.Application{
		Commands: app.Commands{
			RegisterApp: app.NewRegisterAppHandler(repo),
			UpdateApp:   app.NewUpdateAppHandler(repo),
			DeleteApp:   app.NewDeleteAppHandler(repo),
		},
		Queries: app.Queries{
			GetApp:   app.NewGetAppHandler(repo),
			ListApps: app.NewListAppsHandler(repo),
		},
	}
}

func newTestAPI(t *testing.T) *plugintest.API {
	t.Helper()

	api := &plugintest.API{}
	api.On("GetUser", "admin-user").Return(&model.User{Id: "admin-user", Roles: model.SystemAdminRoleId}, (*model.AppError)(nil)).Maybe()
	api.On("GetUser", "regular-user").Return(&model.User{Id: "regular-user", Roles: model.SystemUserRoleId}, (*model.AppError)(nil)).Maybe()
	api.On("GetUser", "unknown-user").Return((*model.User)(nil), model.NewAppError("GetUser", "not_found", nil, "", http.StatusNotFound)).Maybe()
	return api
}

func registerPayload(appID, targetUserID, secret string) string {
	return `{
		"app_id": ` + quote(appID) + `,
		"display_name": "Example App",
		"enabled": true,
		"target_user_id": ` + quote(targetUserID) + `,
		"secret": ` + quote(base64.StdEncoding.EncodeToString([]byte(secret))) + `,
		"allowed_routes": ["deploy", "rollback"],
		"allowed_team_ids": ["team-1"],
		"allowed_channel_ids": ["channel-1"]
	}`
}

func quote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func performRequest(handler http.Handler, method, path, userID, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if userID != "" {
		req.Header.Set("Mattermost-User-Id", userID)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestRegisterApp_AdminOnly(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))

	rec := performRequest(handler, http.MethodPost, "/api/v1/apps", "regular-user", registerPayload("app-1", "target-user", "secret-value"))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusForbidden, rec.Body.String())
	}
}

func TestRegisterApp_MissingMattermostUserID(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))

	rec := performRequest(handler, http.MethodPost, "/api/v1/apps", "", registerPayload("app-1", "target-user", "secret-value"))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusUnauthorized, rec.Body.String())
	}
}

func TestRegisterApp_Success(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))

	rec := performRequest(handler, http.MethodPost, "/api/v1/apps", "admin-user", registerPayload("app-1", "target-user", "secret-value"))

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	got, err := repo.Get(context.Background(), "app-1")
	if err != nil {
		t.Fatalf("registered app not saved: %v", err)
	}
	if got.TargetUserID() != "target-user" {
		t.Fatalf("target user = %q, want target-user", got.TargetUserID())
	}
}

func TestRegisterApp_LogsOutcomeWithoutSecrets(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))
	submittedSecret := base64.StdEncoding.EncodeToString([]byte("secret-value"))
	body := `{
		"app_id": "app-logs",
		"target_user_id": "target-user",
		"secret": ` + quote(submittedSecret) + `,
		"allowed_routes": ["deploy"]
	}`

	rec := performRequest(handler, http.MethodPost, "/api/v1/apps", "admin-user", body)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	logText := logs.String()
	for _, want := range []string{"admin_register_app", "app-logs", "target-user", `"status":201`} {
		if !strings.Contains(logText, want) {
			t.Fatalf("log %q does not contain %q", logText, want)
		}
	}
	for _, forbidden := range []string{submittedSecret, "secret", "sig"} {
		if strings.Contains(logText, forbidden) {
			t.Fatalf("log %q contains forbidden value %q", logText, forbidden)
		}
	}
}

func TestRegisterApp_MissingTargetUser(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))

	rec := performRequest(handler, http.MethodPost, "/api/v1/apps", "admin-user", registerPayload("app-1", "", "secret-value"))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestRegisterApp_RejectsUnknownJSONFields(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))
	body := `{
		"app_id": "app-1",
		"target_user_id": "target-user",
		"secret": ` + quote(base64.StdEncoding.EncodeToString([]byte("secret-value"))) + `,
		"allowed_routes": ["deploy"],
		"unexpected_field": true
	}`

	rec := performRequest(handler, http.MethodPost, "/api/v1/apps", "admin-user", body)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestRegisterApp_RejectsTrailingJSON(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))
	body := registerPayload("app-1", "target-user", "secret-value") + ` {"extra":true}`

	rec := performRequest(handler, http.MethodPost, "/api/v1/apps", "admin-user", body)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestRegisterApp_InternalErrorDoesNotExposeDetails(t *testing.T) {
	repo := newMemoryRepo()
	repo.saveErr = errors.New("database password leaked in stack trace")
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))

	rec := performRequest(handler, http.MethodPost, "/api/v1/apps", "admin-user", registerPayload("app-1", "target-user", "secret-value"))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusInternalServerError, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "database password leaked") {
		t.Fatalf("500 response exposed internal error detail: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "internal server error") {
		t.Fatalf("500 response %s does not contain stable internal error message", rec.Body.String())
	}
}

func TestGetApp_SecretOmitted(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))
	performRequest(handler, http.MethodPost, "/api/v1/apps", "admin-user", registerPayload("app-1", "target-user", "secret-value"))

	rec := performRequest(handler, http.MethodGet, "/api/v1/apps/app-1", "admin-user", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	assertNoSecretFields(t, rec.Body.Bytes())
}

func TestListApps_SecretsOmitted(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))
	performRequest(handler, http.MethodPost, "/api/v1/apps", "admin-user", registerPayload("app-1", "target-user", "secret-value"))

	rec := performRequest(handler, http.MethodGet, "/api/v1/apps", "admin-user", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	assertNoSecretFields(t, rec.Body.Bytes())
}

func assertNoSecretFields(t *testing.T, body []byte) {
	t.Helper()
	for _, forbidden := range []string{"secret", "Secret", "sig", "signature"} {
		if bytes.Contains(body, []byte(forbidden)) {
			t.Fatalf("body %s contains forbidden field/value %q", body, forbidden)
		}
	}
}

func TestUpdateApp_EnabledOmittedPreservesAndExplicitFalseDisables(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))
	performRequest(handler, http.MethodPost, "/api/v1/apps", "admin-user", registerPayload("app-1", "target-user", "secret-value"))

	rec := performRequest(handler, http.MethodPut, "/api/v1/apps/app-1", "admin-user", `{"display_name":"Renamed"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	got, err := repo.Get(context.Background(), "app-1")
	if err != nil {
		t.Fatalf("get app: %v", err)
	}
	if !got.Enabled() {
		t.Fatal("omitted enabled disabled the app")
	}

	rec = performRequest(handler, http.MethodPut, "/api/v1/apps/app-1", "admin-user", `{"enabled":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	got, err = repo.Get(context.Background(), "app-1")
	if err != nil {
		t.Fatalf("get app: %v", err)
	}
	if got.Enabled() {
		t.Fatal("explicit enabled=false did not disable the app")
	}
}

func TestUpdateApp_TeamAndChannelOmittedPreserveAndExplicitEmptyClears(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))
	performRequest(handler, http.MethodPost, "/api/v1/apps", "admin-user", registerPayload("app-1", "target-user", "secret-value"))

	rec := performRequest(handler, http.MethodPut, "/api/v1/apps/app-1", "admin-user", `{"display_name":"Renamed"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	got, err := repo.Get(context.Background(), "app-1")
	if err != nil {
		t.Fatalf("get app: %v", err)
	}
	if len(got.AllowedTeamIDs()) != 1 || got.AllowedTeamIDs()[0] != "team-1" {
		t.Fatalf("omitted teams = %#v, want preserved team-1", got.AllowedTeamIDs())
	}
	if len(got.AllowedChannelIDs()) != 1 || got.AllowedChannelIDs()[0] != "channel-1" {
		t.Fatalf("omitted channels = %#v, want preserved channel-1", got.AllowedChannelIDs())
	}

	rec = performRequest(handler, http.MethodPut, "/api/v1/apps/app-1", "admin-user", `{"allowed_team_ids":[],"allowed_channel_ids":[]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	got, err = repo.Get(context.Background(), "app-1")
	if err != nil {
		t.Fatalf("get app: %v", err)
	}
	if len(got.AllowedTeamIDs()) != 0 {
		t.Fatalf("teams = %#v, want cleared", got.AllowedTeamIDs())
	}
	if len(got.AllowedChannelIDs()) != 0 {
		t.Fatalf("channels = %#v, want cleared", got.AllowedChannelIDs())
	}
}

func TestUpdateApp_RejectsUnknownJSONFields(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))
	performRequest(handler, http.MethodPost, "/api/v1/apps", "admin-user", registerPayload("app-1", "target-user", "secret-value"))

	rec := performRequest(handler, http.MethodPut, "/api/v1/apps/app-1", "admin-user", `{"enabled":true,"unexpected_field":true}`)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestUpdateApp_RejectsTrailingJSON(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))
	performRequest(handler, http.MethodPost, "/api/v1/apps", "admin-user", registerPayload("app-1", "target-user", "secret-value"))

	rec := performRequest(handler, http.MethodPut, "/api/v1/apps/app-1", "admin-user", `{"enabled":true} {"extra":true}`)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestUpdateApp_InvalidSecretBase64ReturnsBadRequest(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))
	performRequest(handler, http.MethodPost, "/api/v1/apps", "admin-user", registerPayload("app-1", "target-user", "secret-value"))

	rec := performRequest(handler, http.MethodPut, "/api/v1/apps/app-1", "admin-user", `{"secret":"not base64"}`)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestUpdateApp_SecretRotatesWhenProvided(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))
	performRequest(handler, http.MethodPost, "/api/v1/apps", "admin-user", registerPayload("app-1", "target-user", "old-secret"))
	newSecret := []byte("new-secret")

	rec := performRequest(handler, http.MethodPut, "/api/v1/apps/app-1", "admin-user", `{"secret":`+quote(base64.StdEncoding.EncodeToString(newSecret))+`}`)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	got, err := repo.Get(context.Background(), "app-1")
	if err != nil {
		t.Fatalf("get app: %v", err)
	}
	if string(got.Data().Secret) != string(newSecret) {
		t.Fatalf("secret was not rotated")
	}
}

func TestDeleteApp_Success(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))
	performRequest(handler, http.MethodPost, "/api/v1/apps", "admin-user", registerPayload("app-1", "target-user", "secret-value"))

	rec := performRequest(handler, http.MethodDelete, "/api/v1/apps/app-1", "admin-user", "")

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}
	if _, err := repo.Get(context.Background(), "app-1"); err == nil {
		t.Fatal("app still exists after delete")
	}
}

func TestMethodNotAllowedReturnsAllowHeader(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))

	rec := performRequest(handler, http.MethodPatch, "/api/v1/apps", "admin-user", `{}`)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusMethodNotAllowed, rec.Body.String())
	}
	if got := rec.Header().Get("Allow"); got != "GET, POST" {
		t.Fatalf("Allow = %q, want %q", got, "GET, POST")
	}
}

func TestUnknownUserGetsUnauthorized(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))

	rec := performRequest(handler, http.MethodPost, "/api/v1/apps", "unknown-user", registerPayload("app-1", "target-user", "secret-value"))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusUnauthorized, rec.Body.String())
	}
}

func TestWriteJSONSetsContentType(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))
	performRequest(handler, http.MethodPost, "/api/v1/apps", "admin-user", registerPayload("app-1", "target-user", "secret-value"))

	rec := performRequest(handler, http.MethodGet, "/api/v1/apps/app-1", "admin-user", "")

	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
}

func TestActionsPlaceholderDoesNotBreakBuild(t *testing.T) {
	repo := newMemoryRepo()
	handler := NewRouter(newTestApplication(repo), newTestAPI(t))

	rec := performRequest(handler, http.MethodPost, "/actions", "", `{}`)

	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusNotImplemented, rec.Body.String())
	}
}

func TestHandleForwardActionPlaceholderIsReplaceable(t *testing.T) {
	repo := newMemoryRepo()
	handler := handleForwardAction(newTestApplication(repo))

	rec := performRequest(handler, http.MethodPost, "/actions", "", `{}`)

	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusNotImplemented, rec.Body.String())
	}
}
