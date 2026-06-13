# Mattermost Socket Mode Specification

**Status:** Draft
**License:** MIT
**Primary deployment:** self-hosted Mattermost
**Initial scope:** Level 1 Action Socket Mode

## Overview

Mattermost Socket Mode is a generic server plugin that lets self-hosted Mattermost instances
deliver selected local interaction requests to private external applications over Mattermost
WebSocket events. It is inspired by Slack Socket Mode's deployment property: the application can
receive interactive events without exposing a public HTTP callback URL.

The initial release implements **Level 1: Action Socket Mode**. Level 1 supports Mattermost
interactive message buttons and menus. It does not attempt to proxy arbitrary HTTP traffic, block
while waiting for app responses, or emulate every HTTP callback behavior.

The protocol is shaped so **Level 2: HTTP Socket Mode** can add synchronous request/response
bridging as an additive extension without changing Level 1 envelopes.

## Non-Goals

- No public Mattermost Marketplace submission is required for the initial release.
- No Mattermost Cloud support is promised. The target is self-hosted Mattermost where admins can
  install custom plugins.
- No Fabro-specific protocol fields. Fabro can be a client, but the plugin must remain generic.
- No arbitrary HTTP request/response tunneling in Level 1.
- No remote proxy, tunnel, or hosted relay service.

## Levels

### Level 1: Action Socket Mode

Level 1 handles Mattermost interactive message action requests.

Flow:

1. An external app posts a Mattermost message containing an interactive action.
2. The action `integration.url` points to the plugin route:
   `/plugins/<plugin_id>/actions`.
3. The action context contains a signed Socket Mode envelope.
4. Mattermost calls the plugin route when the user clicks the action.
5. The plugin validates the app registration, signature, expiry, replay token, and envelope shape.
6. The plugin publishes a custom WebSocket event to the target user configured in the envelope.
7. The external app receives the event over its normal Mattermost WebSocket connection.
8. The external app handles the event asynchronously and may update posts through Mattermost REST.

Level 1 responses to Mattermost are acknowledgements only. The external app does not control the
original HTTP response body synchronously.

### Level 2: HTTP Socket Mode

Level 2 is reserved for a subsequent protocol version. It generalizes Level 1 from asynchronous
action events to request/response envelopes.

Additive Level 2 behavior:

- The plugin accepts configured local routes beyond `/actions`.
- Each request gets an `envelope_id`, deadline, route, headers, body hash, and response policy.
- The plugin stores a pending request record.
- The external app receives the request over WebSocket.
- The external app sends a signed response back to the plugin before the deadline.
- The plugin returns that status/body/headers to the original Mattermost caller.

Level 1 envelopes already include fields that make this extension possible, but Level 1 clients
must set `expects_response` to `false`.

## Plugin Identity

Default plugin id:

```text
com.yountlabs.socket-mode
```

The id may change before the first implementation, but it must not contain a Fabro-specific name.

## App Registration

The plugin maintains a set of registered apps in plugin configuration.

Each app has:

- `app_id`: stable short id, for example `fabro`
- `display_name`: admin-facing name
- `enabled`: boolean
- `target_user_id`: Mattermost user id whose WebSocket connection receives app events
- `secret`: HMAC secret used to verify envelopes and responses
- `allowed_routes`: list of route names the app may receive
- `allowed_team_ids`: optional allowlist
- `allowed_channel_ids`: optional allowlist
- `max_clock_skew_seconds`: default 300
- `replay_window_seconds`: default 300

Secrets are plugin configuration values. The plugin must never log secrets, signatures, raw
request bodies, or authorization headers.

## Level 1 Action Envelope

Mattermost action `integration.context` contains this object:

```json
{
  "protocol": "mattermost.socket_mode",
  "version": 1,
  "app_id": "fabro",
  "route": "chat.answer",
  "envelope_id": "01J00000000000000000000000",
  "target_user_id": "mattermost_bot_user_id",
  "issued_at": 1781370000,
  "expires_at": 1781370300,
  "expects_response": false,
  "payload": {
    "run_id": "run_123",
    "qid": "approve",
    "kind": "yes"
  },
  "payload_sha256": "hex-encoded-sha256-of-canonical-payload",
  "sig": "hex-encoded-hmac-sha256"
}
```

Field rules:

- `protocol` must equal `mattermost.socket_mode`.
- `version` must be `1` for the initial protocol.
- `app_id` selects the plugin app registration.
- `route` must be listed in the app's `allowed_routes`.
- `envelope_id` must be unique within the replay window.
- `target_user_id` must match the app registration unless the app registration explicitly allows
  per-envelope targets.
- `issued_at` and `expires_at` are Unix seconds.
- `expects_response` must be `false` in Level 1.
- `payload` is app-defined JSON.
- `payload_sha256` is the SHA-256 of the canonical JSON payload.
- `sig` signs the canonical signing string defined below.

## Canonical Signing

Level 1 uses HMAC-SHA256. The canonical signing string is newline-delimited ASCII:

```text
mattermost.socket_mode.v1
app_id:<app_id>
route:<route>
envelope_id:<envelope_id>
target_user_id:<target_user_id>
issued_at:<issued_at>
expires_at:<expires_at>
expects_response:false
payload_sha256:<payload_sha256>
```

The signature is:

```text
hex(hmac_sha256(app_secret, canonical_signing_string))
```

The plugin compares signatures with a constant-time comparison.

## WebSocket Event

When validation passes, the plugin publishes a Mattermost custom WebSocket event:

```text
custom_<plugin_id>_socket_mode_envelope
```

Payload:

```json
{
  "protocol": "mattermost.socket_mode",
  "version": 1,
  "app_id": "fabro",
  "route": "chat.answer",
  "envelope_id": "01J00000000000000000000000",
  "issued_at": 1781370000,
  "expires_at": 1781370300,
  "expects_response": false,
  "mattermost": {
    "team_id": "team_id",
    "channel_id": "channel_id",
    "post_id": "post_id",
    "user_id": "clicking_user_id",
    "user_name": "alice"
  },
  "payload": {
    "run_id": "run_123",
    "qid": "approve",
    "kind": "yes"
  }
}
```

The plugin broadcasts this event to the app registration's `target_user_id`.

## Level 1 Plugin HTTP API

### `POST /plugins/<plugin_id>/actions`

Accepts Mattermost interactive action payloads.

Validation:

- request body parses as a Mattermost action payload
- context parses as a Level 1 action envelope
- registered app exists and is enabled
- route is allowed
- team/channel allowlists pass
- envelope is within the clock-skew and expiry window
- envelope id has not been seen in the replay window
- signature verifies
- `expects_response` is `false`

Success:

- publish `socket_mode_envelope` WebSocket event
- return HTTP 200 with a small Mattermost action acknowledgement

Failure:

- return a non-200 Mattermost action error response where appropriate
- log only app id, route, envelope id, validation failure class, and Mattermost request id if
  available

## Replay Protection

The plugin stores recently accepted `(app_id, envelope_id)` pairs for the replay window. A repeated
pair is rejected. Storage can start in memory for Level 1. If high availability support is added,
the replay store must move to Mattermost plugin KV storage or another shared mechanism.

## Level 2 Reserved Fields

Level 1 reserves these fields for Level 2:

- `reply_to`
- `deadline_ms`
- `request_method`
- `request_path`
- `request_headers`
- `request_body_sha256`
- `response_mode`

Level 1 clients must omit these fields or set them to null. Level 1 plugin implementations must
reject `expects_response = true` until Level 2 is implemented.

## Security Requirements

- Secrets and signatures must never be logged.
- Raw request bodies must not be logged.
- Signature checks must be constant-time.
- Expired envelopes must be rejected.
- Replayed envelopes must be rejected.
- App registrations must be disabled by default until configured by an admin.
- Route allowlists are required.
- Team/channel allowlists are recommended for production deployments.

## Self-Hosted Distribution

The project publishes Mattermost plugin bundles as GitHub release artifacts. Self-hosted admins can
install the `.tar.gz` bundle through Mattermost plugin upload or manual plugin installation.

Official Mattermost Marketplace submission is not required for initial adoption. The protocol and
plugin should not assume Marketplace signing, but release artifacts should be reproducible and
checksummed.

## Acceptance Criteria

- A self-hosted Mattermost admin can install the plugin from a release bundle.
- An admin can register an app id, target user id, secret, and allowed routes.
- A test interactive button can publish a valid WebSocket event to the target user.
- Invalid signatures, expired envelopes, replayed envelopes, unknown app ids, disabled app ids,
  and disallowed routes are rejected.
- The plugin has unit tests for canonical signing, replay protection, route validation, and
  WebSocket publish payloads.
- A sample client can receive a Level 1 envelope over Mattermost WebSocket.
- The protocol leaves Level 2 as an additive extension, not a rewrite.
