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

The handheld shows a code and the person types it on the site.

| Request | Who | Body | Answer |
|---|---|---|---|
| `POST /v0/devices/pairings` | agent | `name` | `201` `code` (`ABCD-EFGH`, 10 minutes), `poll_token` (secret), `expires_at`, `interval_seconds` |
| `POST /v0/devices/claim` | signed in | `code` | `200` `name` of the handheld now linked to the account |
| `POST /v0/devices/pairings/poll` | agent | `poll_token` | `202` pending · `201` `device_id`, `name`, `token` (once) · `404` expired or finished |
| `GET /v0/device` | agent, `Authorization: Bearer <token>` | | `200` `device_id`, `name` |
| `GET /v0/devices` | signed in | | `200` `devices`: `id`, `name`, `created_at`, `last_seen`, `online`, `game` |
| `GET /v0/devices/{id}/live` | signed in | | `200` `online`, `since`, `last_sync`, `agent`, `source`, `game`, `profile`, `regions` (name, address, length, `received_at`); `404` if it is not yours |
| `GET /v0/devices/{id}/state` | signed in | | `200` `online`, `game`, `profile`, `state`; `404` if it is not yours |
| `POST /v0/agent/sync` | agent, `Authorization: Bearer <token>` | binary, see [protocol.md](protocol.md) | `200` `session`, `interval_ms`, `regions` |
| `DELETE /v0/devices/{id}` | signed in | | `204`; `404` if it is not yours |

An account holds at most 10 devices.

`/state` is what the page shows: the running game decoded. `state` is `null` while the handheld is offline, the
game is not supported, or too little memory has arrived. For a generation 3 Pokémon game it has `player` (name,
gender, play time, money, coins), `badges` (8 booleans), `pokedex`, `location`, `party`, `bag` (pockets), `pc`
(boxes and stored items; `null` until the boxes arrive) and `battle` (`null` outside battles). Everything carries
ids; names are filled in when the server has a [data pack](data-pack.md). With a pack that has them, `place` is the
current map (name, what is left to pick up, exits, steps to each) and `battle.advice` is who to use, what each move
takes off and the chance of a catch. With a [guide](guides.md), `story` is what to do next and `team` is the suggested
team. Each is `null` otherwise.

`/live` is a diagnostic view: it tells which regions of memory arrived and when, never their bytes.
`profile` is the supported game the server recognized, or `null`.

## Other

`GET /healthz` → `ok`. `GET /v0/about` → name, license and where the source of this server is published.

## Limits

| What | Limit |
|---|---|
| Failed logins or recoveries, per username | 10 in 15 minutes |
| Failed logins or recoveries, per address | 30 in 15 minutes |
| Sign-ups, per address | 10 per hour |
| Pairings started, per address | 20 per hour |
| Wrong pairing codes typed, per account | 10 in 15 minutes |

Over the limit the answer is `429 too_many_attempts`. Limits live in memory and reset when the server restarts.

## Error codes

`bad_request`, `json_required`, `invalid_username`, `invalid_password`, `username_taken`, `invalid_login`,
`invalid_recovery`, `not_signed_in`, `too_many_attempts`, `invalid_code`, `invalid_pairing`, `invalid_name`, `too_many_devices`,
`invalid_device_token`, `unsupported_protocol`, `too_large`, `not_found`, `internal`.

## The site

The same server serves the pages people use. They are HTML, not part of the versioned API, and may change.

| Path | What it is |
|---|---|
| `/` | Your handhelds and the form to add one by its code. Redirects to `/login` when signed out. |
| `/login`, `/signup`, `/recover` | Forms. Signing up and resetting the password show the recovery code once. |
| `/d/{id}` | One handheld's game, live. `404` if it is not yours. |
| `/d/{id}/events` | The page's live channel: server-sent events named `summary`, `battle`, `party`, `bag` and `pc`, each carrying that part's HTML, sent only when it changed. At most 8 open per account (`429`). |
| `/static/…` | Stylesheet and htmx. |

Add `?lang=en` or `?lang=pt-BR` to any page to change the language; it is remembered in a cookie.

A `POST`, `PUT` or `DELETE` that a browser sends from another site is refused with `403`, on every path.
