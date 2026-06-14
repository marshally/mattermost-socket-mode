package domain_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func TestValidateEnvelope_Valid(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1781370000, 0)
	env := buildSignedEnvelope(t, app, now, "route")

	err := domain.ValidateEnvelope(env, app, now)

	require.NoError(t, err)
}

func TestValidateEnvelope_WrongProtocol(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1781370000, 0)
	env := buildSignedEnvelope(t, app, now, "route")
	env.Protocol = "wrong.protocol"

	err := domain.ValidateEnvelope(env, app, now)

	require.ErrorIs(t, err, domain.ErrSignatureInvalid)
}

func TestValidateEnvelope_AppIDMismatch(t *testing.T) {
	app1 := mustNewApp(t)
	app2, err := domain.NewApp(domain.AppConfig{
		AppID:         "app2",
		TargetUserID:  app1.TargetUserID(),
		Secret:        []byte("secret"),
		AllowedRoutes: []string{"route"},
	})
	require.NoError(t, err)
	now := time.Unix(1781370000, 0)
	env := buildSignedEnvelope(t, app1, now, "route")

	err = domain.ValidateEnvelope(env, app2, now)

	require.ErrorIs(t, err, domain.ErrSignatureInvalid)
}

func TestValidateEnvelope_TargetUserMismatch(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1781370000, 0)
	env := buildSignedEnvelope(t, app, now, "route")
	env.TargetUserID = "other-user"
	env.Sig = domain.ComputeSig([]byte("secret"), env)

	err := domain.ValidateEnvelope(env, app, now)

	require.ErrorIs(t, err, domain.ErrSignatureInvalid)
}

func TestValidateEnvelope_Expired(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1781370000, 0)
	env := buildSignedEnvelope(t, app, now, "route")

	err := domain.ValidateEnvelope(env, app, env.ExpiresAt.Add(time.Second))

	require.ErrorIs(t, err, domain.ErrExpired)
}

func TestValidateEnvelope_NotYetValid(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1781370000, 0)
	env := buildSignedEnvelope(t, app, now, "route")

	err := domain.ValidateEnvelope(env, app, env.IssuedAt.Add(-301*time.Second))

	require.ErrorIs(t, err, domain.ErrExpired)
}

func TestValidateEnvelope_BadSignature(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1781370000, 0)
	env := buildSignedEnvelope(t, app, now, "route")
	env.Sig = "bad-signature"

	err := domain.ValidateEnvelope(env, app, now)

	require.ErrorIs(t, err, domain.ErrSignatureInvalid)
}

func TestValidateEnvelope_MalformedSignature(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1781370000, 0)

	for _, tc := range []struct {
		name string
		sig  string
	}{
		{name: "not hex", sig: "not-hex"},
		{name: "too short", sig: "abcd"},
		{name: "too long", sig: domain.ComputeSig([]byte("secret"), buildSignedEnvelope(t, app, now, "route")) + "00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := buildSignedEnvelope(t, app, now, "route")
			env.Sig = tc.sig

			err := domain.ValidateEnvelope(env, app, now)

			require.ErrorIs(t, err, domain.ErrSignatureInvalid)
		})
	}
}

func TestValidateEnvelope_RouteNotAllowed(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1781370000, 0)
	env := buildSignedEnvelope(t, app, now, "route")
	env.Route = "not.allowed"
	env.Sig = domain.ComputeSig([]byte("secret"), env)

	err := domain.ValidateEnvelope(env, app, now)

	require.ErrorIs(t, err, domain.ErrRouteNotAllowed)
}

func TestValidateEnvelope_PayloadHashMismatch(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1781370000, 0)
	env := buildSignedEnvelope(t, app, now, "route")
	env.PayloadSHA256 = domain.SHA256Hex([]byte(`{"different":true}`))
	env.Sig = domain.ComputeSig([]byte("secret"), env)

	err := domain.ValidateEnvelope(env, app, now)

	require.ErrorIs(t, err, domain.ErrSignatureInvalid)
}

func TestValidateEnvelope_PayloadHashUsesCanonicalJSON(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1781370000, 0)
	payloadBeforeMattermostRemarshal := json.RawMessage(`{ "b": 2, "a": 1 }`)
	payloadAfterMattermostRemarshal := json.RawMessage(`{"a":1,"b":2}`)
	payloadHash, err := domain.PayloadSHA256Hex(payloadBeforeMattermostRemarshal)
	require.NoError(t, err)
	env := buildSignedEnvelope(t, app, now, "route")
	env.Payload = payloadAfterMattermostRemarshal
	env.PayloadSHA256 = payloadHash
	env.Sig = domain.ComputeSig([]byte("secret"), env)

	err = domain.ValidateEnvelope(env, app, now)

	require.NoError(t, err)
}

func TestValidateEnvelope_ExpectsResponseTrue(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1781370000, 0)
	env := buildSignedEnvelope(t, app, now, "route")
	env.ExpectsResponse = true
	env.Sig = domain.ComputeSig([]byte("secret"), env)

	err := domain.ValidateEnvelope(env, app, now)

	require.ErrorIs(t, err, domain.ErrSignatureInvalid)
}

func TestValidateEnvelope_RejectsLevel2ReservedFields(t *testing.T) {
	app := mustNewApp(t)
	now := time.Unix(1781370000, 0)

	for _, field := range []string{
		"reply_to",
		"deadline_ms",
		"request_method",
		"request_path",
		"request_headers",
		"request_body_sha256",
		"response_mode",
	} {
		t.Run(field, func(t *testing.T) {
			env := buildSignedEnvelope(t, app, now, "route")
			env.ReservedFields = map[string]json.RawMessage{
				field: json.RawMessage(`"reserved"`),
			}

			err := domain.ValidateEnvelope(env, app, now)

			require.ErrorIs(t, err, domain.ErrSignatureInvalid)
		})
	}
}

func TestParseEnvelope_RoundTrip(t *testing.T) {
	data := []byte(`{
		"protocol":"mattermost.socket_mode",
		"version":1,
		"app_id":"app",
		"route":"route",
		"envelope_id":"eid",
		"target_user_id":"target-user",
		"issued_at":1781370000,
		"expires_at":1781370300,
		"expects_response":false,
		"payload":{"key":"value"},
		"payload_sha256":"abc",
		"sig":"xyz"
	}`)

	env, err := domain.ParseEnvelope(data)

	require.NoError(t, err)
	assert.Equal(t, "mattermost.socket_mode", env.Protocol)
	assert.Equal(t, 1, env.Version)
	assert.Equal(t, "app", env.AppID)
	assert.Equal(t, "route", env.Route)
	assert.Equal(t, "eid", env.EnvelopeID)
	assert.Equal(t, "target-user", env.TargetUserID)
	assert.Equal(t, time.Unix(1781370000, 0).UTC(), env.IssuedAt)
	assert.Equal(t, time.Unix(1781370300, 0).UTC(), env.ExpiresAt)
	assert.Equal(t, time.UTC, env.IssuedAt.Location())
	assert.Equal(t, time.UTC, env.ExpiresAt.Location())
	assert.False(t, env.ExpectsResponse)
	assert.JSONEq(t, `{"key":"value"}`, string(env.Payload))
	assert.Equal(t, "abc", env.PayloadSHA256)
	assert.Equal(t, "xyz", env.Sig)
	assert.Empty(t, env.ReservedFields)
}

func TestParseEnvelope_AllowsNullReservedFields(t *testing.T) {
	data := []byte(`{
		"protocol":"mattermost.socket_mode",
		"version":1,
		"app_id":"app",
		"route":"route",
		"envelope_id":"eid",
		"target_user_id":"target-user",
		"issued_at":1781370000,
		"expires_at":1781370300,
		"expects_response":false,
		"payload":{"key":"value"},
		"payload_sha256":"abc",
		"sig":"xyz",
		"reply_to": null,
		"deadline_ms": null,
		"request_method": null,
		"request_path": null,
		"request_headers": null,
		"request_body_sha256": null,
		"response_mode": null
	}`)

	env, err := domain.ParseEnvelope(data)

	require.NoError(t, err)
	assert.Empty(t, env.ReservedFields)
}

func TestParseEnvelope_CapturesNonNullReservedFields(t *testing.T) {
	data := []byte(`{
		"protocol":"mattermost.socket_mode",
		"version":1,
		"app_id":"app",
		"route":"route",
		"envelope_id":"eid",
		"target_user_id":"target-user",
		"issued_at":1781370000,
		"expires_at":1781370300,
		"expects_response":false,
		"payload":{"key":"value"},
		"payload_sha256":"abc",
		"sig":"xyz",
		"reply_to": "abc",
		"request_headers": {"x-test":["one"]}
	}`)

	env, err := domain.ParseEnvelope(data)

	require.NoError(t, err)
	require.Contains(t, env.ReservedFields, "reply_to")
	require.Contains(t, env.ReservedFields, "request_headers")
	assert.JSONEq(t, `"abc"`, string(env.ReservedFields["reply_to"]))
	assert.JSONEq(t, `{"x-test":["one"]}`, string(env.ReservedFields["request_headers"]))
}

func buildSignedEnvelope(t *testing.T, app *domain.App, now time.Time, route string) *domain.Envelope {
	t.Helper()
	payload := json.RawMessage(`{"key":"value"}`)
	env := &domain.Envelope{
		Protocol:        "mattermost.socket_mode",
		Version:         1,
		AppID:           app.AppID(),
		Route:           route,
		EnvelopeID:      "test-envelope-001",
		TargetUserID:    app.TargetUserID(),
		IssuedAt:        now,
		ExpiresAt:       now.Add(300 * time.Second),
		ExpectsResponse: false,
		Payload:         payload,
		PayloadSHA256:   domain.SHA256Hex(payload),
	}
	env.Sig = domain.ComputeSig([]byte("secret"), env)
	return env
}
