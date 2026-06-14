package domain

import (
	"context"
	"fmt"
)

// AppConfig is both the constructor input and the storage round-trip DTO.
type AppConfig struct {
	AppID               string
	DisplayName         string
	Enabled             bool
	TargetUserID        string
	Secret              []byte
	AllowedRoutes       []string
	AllowedTeamIDs      []string
	AllowedChannelIDs   []string
	SkewSeconds         int
	ReplayWindowSeconds int
}

// App is a registered application. All fields are unexported; use getters and
// validated mutation methods. ValidateEnvelope can read secret because it lives
// in the same package.
type App struct {
	appID               string
	displayName         string
	enabled             bool
	targetUserID        string
	secret              []byte
	allowedRoutes       []string
	allowedTeamIDs      []string
	allowedChannelIDs   []string
	skewSeconds         int
	replayWindowSeconds int
}

func NewApp(cfg AppConfig) (*App, error) {
	if cfg.AppID == "" {
		return nil, fmt.Errorf("app_id is required: %w", ErrInvalidApp)
	}
	if len(cfg.Secret) == 0 {
		return nil, fmt.Errorf("secret is required: %w", ErrInvalidApp)
	}
	if cfg.TargetUserID == "" {
		return nil, fmt.Errorf("target_user_id is required: %w", ErrInvalidApp)
	}
	if len(cfg.AllowedRoutes) == 0 {
		return nil, fmt.Errorf("at least one allowed_route is required: %w", ErrInvalidApp)
	}
	skew := cfg.SkewSeconds
	if skew <= 0 {
		skew = 300
	}
	replay := cfg.ReplayWindowSeconds
	if replay <= 0 {
		replay = 300
	}
	return &App{
		appID:               cfg.AppID,
		displayName:         cfg.DisplayName,
		enabled:             cfg.Enabled,
		targetUserID:        cfg.TargetUserID,
		secret:              append([]byte{}, cfg.Secret...),
		allowedRoutes:       append([]string{}, cfg.AllowedRoutes...),
		allowedTeamIDs:      append([]string{}, cfg.AllowedTeamIDs...),
		allowedChannelIDs:   append([]string{}, cfg.AllowedChannelIDs...),
		skewSeconds:         skew,
		replayWindowSeconds: replay,
	}, nil
}

func (a *App) AppID() string            { return a.appID }
func (a *App) DisplayName() string      { return a.displayName }
func (a *App) Enabled() bool            { return a.enabled }
func (a *App) TargetUserID() string     { return a.targetUserID }
func (a *App) SkewSeconds() int         { return a.skewSeconds }
func (a *App) ReplayWindowSeconds() int { return a.replayWindowSeconds }
func (a *App) AllowedRoutes() []string  { return append([]string{}, a.allowedRoutes...) }
func (a *App) AllowedTeamIDs() []string { return append([]string{}, a.allowedTeamIDs...) }
func (a *App) AllowedChannelIDs() []string {
	return append([]string{}, a.allowedChannelIDs...)
}

func (a *App) Rename(displayName string) error {
	if displayName == "" {
		return fmt.Errorf("display_name is required: %w", ErrInvalidApp)
	}
	a.displayName = displayName
	return nil
}

func (a *App) SetEnabled(enabled bool) { a.enabled = enabled }

func (a *App) SetTargetUser(id string) error {
	if id == "" {
		return fmt.Errorf("target_user_id is required: %w", ErrInvalidApp)
	}
	a.targetUserID = id
	return nil
}

func (a *App) RotateSecret(secret []byte) error {
	if len(secret) == 0 {
		return fmt.Errorf("secret must not be empty: %w", ErrInvalidApp)
	}
	a.secret = append([]byte{}, secret...)
	return nil
}

func (a *App) SetAllowedRoutes(routes []string) error {
	if len(routes) == 0 {
		return fmt.Errorf("at least one allowed_route is required: %w", ErrInvalidApp)
	}
	a.allowedRoutes = append([]string{}, routes...)
	return nil
}

func (a *App) SetAllowedTeams(ids []string) error {
	a.allowedTeamIDs = append([]string{}, ids...)
	return nil
}

func (a *App) SetAllowedChannels(ids []string) error {
	a.allowedChannelIDs = append([]string{}, ids...)
	return nil
}

func (a *App) SetTiming(skewSeconds, replayWindowSeconds int) error {
	if skewSeconds <= 0 || replayWindowSeconds <= 0 {
		return fmt.Errorf("skew_seconds and replay_window_seconds must be positive: %w", ErrInvalidApp)
	}
	a.skewSeconds = skewSeconds
	a.replayWindowSeconds = replayWindowSeconds
	return nil
}

// Data returns all fields including secret for storage round-trips.
func (a *App) Data() AppConfig {
	return AppConfig{
		AppID:               a.appID,
		DisplayName:         a.displayName,
		Enabled:             a.enabled,
		TargetUserID:        a.targetUserID,
		Secret:              append([]byte{}, a.secret...),
		AllowedRoutes:       append([]string{}, a.allowedRoutes...),
		AllowedTeamIDs:      append([]string{}, a.allowedTeamIDs...),
		AllowedChannelIDs:   append([]string{}, a.allowedChannelIDs...),
		SkewSeconds:         a.skewSeconds,
		ReplayWindowSeconds: a.replayWindowSeconds,
	}
}

// AppRepository is the storage port. Interface defined here (consumer side);
// implemented in adapters/kvstore.
type AppRepository interface {
	Get(ctx context.Context, appID string) (*App, error)
	Save(ctx context.Context, app *App) error
	Delete(ctx context.Context, appID string) error
	List(ctx context.Context) ([]*App, error)
}
