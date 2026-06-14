# Mattermost Socket Mode

Mattermost Socket Mode is a MIT-licensed Mattermost plugin that lets self-hosted Mattermost
deployments deliver selected local interaction requests to private external apps over Mattermost
WebSocket events.

The first version is intentionally narrow: **Action Socket Mode** for interactive message buttons
and menus. It is designed so a Level 2 **HTTP Socket Mode** extension can add synchronous
request/response bridging without replacing the protocol.

## Status

Level 1 Action Socket Mode is implemented for interactive message actions. The plugin validates
registered apps, HMAC-signed envelopes, expiry, replay protection, and optional team/channel
allowlists before forwarding accepted actions as Mattermost custom WebSocket events.

## Design Goals

- Keep private apps private: no public callback URL is required for supported Mattermost actions.
- Stay generic: the plugin protocol is not tied to Fabro or any other single client.
- Support self-hosted Mattermost first through manual plugin install from release artifacts.
- Keep Level 2 HTTP Socket Mode additive by versioning envelopes from the start.

## Initial Scope

Level 1 Action Socket Mode:

1. A Mattermost interactive message action points at the plugin route.
2. The plugin verifies app registration, expiry, replay protection, and an HMAC signature.
3. The plugin publishes a custom Mattermost WebSocket event to the registered target user.
4. The external app handles the action asynchronously and may update Mattermost through the REST
   API.

See [docs/superpowers/specs/2026-06-14-mattermost-socket-mode-design.md](docs/superpowers/specs/2026-06-14-mattermost-socket-mode-design.md) for the full specification.

## Build And Test

```bash
make test
make lint
make dist
```

`make dist` creates `com.yountlabs.socket-mode-1.0.0.tar.gz` and a matching `.sha256`
checksum. Generated bundles and local sample-client binaries are ignored by git.

## Self-Hosted Install Notes

Initial releases are distributed as Mattermost plugin `.tar.gz` bundles attached to GitHub Releases.
Self-hosted admins must enable plugin uploads before using **System Console -> Plugin Management -> Upload Plugin** or install the bundle with `mmctl plugin add`.

When `RequirePluginSignature` is enabled, Mattermost blocks custom plugin uploads. In that mode, use a signed internal distribution path or disable the signature requirement before installing this plugin.

## Sample Client

The Go sample client in `examples/client` registers or refreshes an app, opens a Mattermost
WebSocket as the target user, sends a signed action callback to the plugin, and waits for the
forwarded `custom_com.yountlabs.socket-mode_socket_mode_envelope` event.

```bash
cd examples/client
go build .

MM_URL="http://localhost:8065" \
MM_TOKEN="<system-admin-token>" \
TARGET_TOKEN="<target-user-token>" \
TARGET_USER_ID="<target-user-id>" \
APP_ID="example-app" \
APP_SECRET="<base64-hmac-secret>" \
./client
```
