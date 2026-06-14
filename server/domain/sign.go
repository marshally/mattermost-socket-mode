package domain

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

const (
	envelopeProtocol = "mattermost.socket_mode"
	envelopeVersion  = 1
)

// SHA256Hex returns the hex-encoded SHA-256 digest for data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// PayloadSHA256Hex returns the hex-encoded SHA-256 digest of payload's
// canonical JSON encoding.
func PayloadSHA256Hex(payload []byte) (string, error) {
	canonical, err := CanonicalJSON(payload)
	if err != nil {
		return "", err
	}
	return SHA256Hex(canonical), nil
}

// CanonicalJSON normalizes JSON so semantically identical Mattermost-remarshaled
// payloads produce the same payload digest.
func CanonicalJSON(data []byte) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, fmt.Errorf("JSON payload must contain only one value")
		}
		return nil, err
	}

	return json.Marshal(value)
}

// ComputeSig signs env's canonical string with secret using HMAC-SHA256.
func ComputeSig(secret []byte, env *Envelope) string {
	return hex.EncodeToString(computeMAC(secret, env))
}

func computeMAC(secret []byte, env *Envelope) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(canonicalString(env)))
	return mac.Sum(nil)
}

func canonicalString(env *Envelope) string {
	return strings.Join([]string{
		"mattermost.socket_mode.v1",
		"app_id:" + env.AppID,
		"route:" + env.Route,
		"envelope_id:" + env.EnvelopeID,
		"target_user_id:" + env.TargetUserID,
		"issued_at:" + strconv.FormatInt(env.IssuedAt.Unix(), 10),
		"expires_at:" + strconv.FormatInt(env.ExpiresAt.Unix(), 10),
		"expects_response:false",
		"payload_sha256:" + env.PayloadSHA256,
	}, "\n")
}

// ValidateEnvelope validates the Level 1 Socket Mode envelope for app.
func ValidateEnvelope(env *Envelope, app *App, now time.Time) error {
	if env.Protocol != envelopeProtocol || env.Version != envelopeVersion {
		return ErrSignatureInvalid
	}
	if env.AppID != app.AppID() {
		return ErrSignatureInvalid
	}
	if !routeAllowed(env.Route, app.AllowedRoutes()) {
		return ErrRouteNotAllowed
	}
	if env.TargetUserID != app.TargetUserID() {
		return ErrSignatureInvalid
	}
	if env.ExpectsResponse {
		return ErrSignatureInvalid
	}
	if len(env.ReservedFields) > 0 {
		return ErrSignatureInvalid
	}
	if now.Before(env.IssuedAt.Add(-time.Duration(app.SkewSeconds())*time.Second)) || now.After(env.ExpiresAt) {
		return ErrExpired
	}
	payloadHash, err := PayloadSHA256Hex(env.Payload)
	if err != nil || payloadHash != env.PayloadSHA256 {
		return ErrSignatureInvalid
	}

	got, err := hex.DecodeString(env.Sig)
	if err != nil || len(got) != sha256.Size {
		return ErrSignatureInvalid
	}
	expected := computeMAC(app.secret, env)
	if !hmac.Equal(got, expected) {
		return ErrSignatureInvalid
	}
	return nil
}

func routeAllowed(route string, allowedRoutes []string) bool {
	for _, allowed := range allowedRoutes {
		if route == allowed {
			return true
		}
	}
	return false
}
