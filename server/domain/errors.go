package domain

import "errors"

var (
	ErrInvalidApp        = errors.New("invalid app configuration")
	ErrNotFound          = errors.New("app not found")
	ErrAppDisabled       = errors.New("app is disabled")
	ErrRouteNotAllowed   = errors.New("route not allowed")
	ErrTeamNotAllowed    = errors.New("team not allowed")
	ErrChannelNotAllowed = errors.New("channel not allowed")
	ErrSignatureInvalid  = errors.New("invalid signature")
	ErrExpired           = errors.New("envelope expired or not yet valid")
	ErrReplayed          = errors.New("envelope already processed")
)
