# 12. Username and password login, no e-mail

Date: 2026-12-22 · Status: Accepted (pairing amended by [0015](0015-device-shows-pairing-code.md)) · Supersedes [0007](0007-passwordless-login.md) and [0011](0011-email-resend.md)

## Context
E-mail codes (0007) need a sending domain and a provider (0011). For the first users the maintainer prefers the
simplest thing: no e-mail at all.

## Decision
- People sign in with a username and a password. Passwords are stored only as Argon2id hashes.
- Devices are still linked with a pairing code (unchanged from 0007): the site shows it, the person types it when
  installing the agent, and the agent keeps a revocable device token.
- No e-mail is collected or sent.

## Consequences
- No external service is needed to sign in.
- A forgotten password cannot be reset by e-mail. At sign-up the site shows a one-time recovery code; without it,
  only the server operator can reset the account.
- Login attempts are rate-limited per account and per IP; sessions are HTTP-only, secure cookies.
- E-mail login can come back later as a new decision, if needed.
