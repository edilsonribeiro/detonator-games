# 11. Login e-mails through Resend

Date: 2026-12-22 · Status: Superseded by [0012](0012-username-password-login.md)

## Context
Passwordless login (0007) needs to send one-time codes by e-mail, reliably, from a domain with SPF, DKIM and DMARC.
The maintainer already operates Resend for another project.

## Decision
Send login codes through Resend's HTTP API, behind a small `Mailer` interface in the server.

## Consequences
- Self-hosters can plug another provider (or SMTP) by implementing the interface.
- The free tier limits daily volume; enough for the first users.
- The sending domain still needs to be chosen and configured.
