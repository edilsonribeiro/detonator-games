# 7. Passwordless login: e-mail code for people, pairing code for devices

Date: 2026-12-22 · Status: Superseded by [0012](0012-username-password-login.md)

## Context
Each person must see only their own devices, securely, with the simplest possible login.

## Decision
- People sign in with a one-time code sent by e-mail. No passwords are stored.
- A device is linked to an account with a pairing code: the site shows it, the person types it when installing the
  agent. The agent then keeps its own device token.

## Consequences
- An e-mail provider is required.
- Codes are short-lived, single-use and rate-limited; device tokens can be revoked from the site.
- Losing access to the e-mail means losing the account.
