# HTTP API (version 0, unstable)

JSON in, JSON out. Errors are `{"error":"<code>"}` with a stable code that the page translates.
`POST` bodies must be `Content-Type: application/json`.

## Accounts

| Request | Body | Answer |
|---|---|---|
| `POST /v0/signup` | `username`, `password` | `201` `username`, `recovery_code` (shown once); signs in |
| `POST /v0/login` | `username`, `password` | `200` `username`; signs in |
| `POST /v0/recover` | `username`, `recovery_code`, `new_password` | `200` `username`, new `recovery_code`; signs out everywhere else |
| `POST /v0/logout` | | `204` |
| `GET /v0/me` | | `200` `username` |

Usernames: 3–32 of `a-z 0-9 _ -`, case-insensitive. Passwords: 8–128 characters, stored as Argon2id hashes.
The session is an HTTP-only, `Secure`, `SameSite=Strict` cookie valid for 30 days.

## Devices

| Request | Who | Body | Answer |
|---|---|---|---|
| `POST /v0/pairing-codes` | signed in | `{}` | `201` `code` (8 characters, 10 minutes, single use), `expires_at` |
| `POST /v0/devices/pair` | agent | `code`, `name` | `201` `device_id`, `name`, `token` (shown once) |
| `GET /v0/device` | agent, `Authorization: Bearer <token>` | | `200` `device_id`, `name` |
| `GET /v0/devices` | signed in | | `200` `devices`: `id`, `name`, `created_at`, `last_seen` |
| `DELETE /v0/devices/{id}` | signed in | | `204`; `404` if it is not yours |

An account holds at most 10 devices. Asking for a new pairing code cancels the pending one.

## Other

`GET /healthz` → `ok`. `GET /v0/about` → name, license and where the source of this server is published.

## Limits

| What | Limit |
|---|---|
| Failed logins or recoveries, per username | 10 in 15 minutes |
| Failed logins or recoveries, per address | 30 in 15 minutes |
| Sign-ups, per address | 10 per hour |
| Wrong pairing codes, per address | 10 in 15 minutes |

Over the limit the answer is `429 too_many_attempts`. Limits live in memory and reset when the server restarts.

## Error codes

`bad_request`, `json_required`, `invalid_username`, `invalid_password`, `username_taken`, `invalid_login`,
`invalid_recovery`, `not_signed_in`, `too_many_attempts`, `invalid_code`, `invalid_name`, `too_many_devices`,
`invalid_device_token`, `not_found`, `internal`.
