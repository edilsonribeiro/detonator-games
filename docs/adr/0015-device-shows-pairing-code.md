# 15. The handheld shows the pairing code; the person types it on the site

Date: 2026-12-22 · Status: Accepted · Amends the pairing part of [0012](0012-username-password-login.md)

## Context
In 0007 and 0012 the site showed a code and the person typed it on the handheld. Typing on a handheld (a D-pad
and an on-screen keyboard, or SSH) is the hard part; a phone or computer is where typing is easy.

## Decision
Use the device authorization flow (the one TVs use, RFC 8628):

1. The agent asks the server to start a pairing and receives a short code and a secret poll token.
2. The handheld shows the code. The signed-in person types it on the site, which links the pairing to the account.
3. The agent polls with its secret and, once the code was claimed, receives the device token, a single time.

## Consequences
- Nothing is typed on the handheld.
- Starting a pairing needs no account, so it is rate-limited per address and pairings expire in 10 minutes.
- Guessing a code could attach someone else's handheld to the guesser's account and show them its game. Codes have
  40 bits, are short-lived and single-use, and wrong guesses are limited per account (10 in 15 minutes).
- Tricking a person into claiming an attacker's code only adds the attacker's device to the victim's account.
  The agent only sends, so the attacker learns nothing; the victim sees a device they do not know and can remove it.
