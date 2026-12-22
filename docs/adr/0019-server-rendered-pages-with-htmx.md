# 19. The site is HTML built by the server, with htmx and server-sent events

Date: 2026-12-22 · Status: Accepted

## Context
The site needs a few forms (sign up, sign in, reset the password, add a handheld) and one page that changes
by itself: the game being played. [0017](0017-http-sync-and-sse.md) already chose server-sent events for the
live part. The server runs on a phone and the project should be easy to build and to read.

## Decision
- The Go server builds the HTML with `html/template`. Templates, the stylesheet and the texts are embedded in
  the binary: the server stays one file.
- [htmx](https://htmx.org) 2 and its SSE extension are the only JavaScript, vendored unmodified in
  `server/internal/httpapi/web/static/` (0BSD license, checksums in the README there). The project writes no
  JavaScript of its own and has no front-end build step.
- The device page is split into parts (summary, battle, party, bag, PC). `GET /d/{id}/events` renders them
  once a second and sends a part only when its HTML changed; a comment line every 15 seconds keeps tunnels
  and proxies from closing or buffering the stream.
- Pages and the JSON API call the same operations; they differ only in how they answer.
- Texts live in one JSON file per language (`web/locales/`). The language is `?lang=`, then a cookie, then
  the browser's `Accept-Language`, then English. A test fails when a language lacks a text.
- Forms are plain HTML and work without JavaScript; the live updates need it.

## Security
- Requests that change something must come from the site itself: `http.CrossOriginProtection` checks
  `Sec-Fetch-Site` and `Origin`, on top of the `SameSite=Strict` session cookie. Programs that are not
  browsers (the agent) send neither header and are unaffected.
- `Content-Security-Policy: default-src 'self'`, no inline script or style, htmx's `eval` features off,
  no framing.
- `html/template` escapes everything a handheld or a player can name.
- A live stream belongs to one signed-in owner, is limited to 8 per account, and re-checks the session and
  the handheld every 30 seconds, so signing out or removing the handheld ends it.

## Alternatives considered
- **Plain HTML with hand-written JavaScript** (what the prototype does): no dependency, but the live page
  would need its own rendering code in the browser, duplicating the templates.
- **A front-end framework (React, Svelte):** brings Node and a build step, for five pages.
- **templ:** typed templates, but a code generator in the build; `html/template` is enough here.
- **Polling with `hx-trigger="every 1s"`:** simpler than SSE, but re-sends everything every second.

## Consequences
- Rendering happens on the server for every open page, every second. It is cheap, and the limit per account
  bounds it, but it is work the phone does; it is the first thing to measure there.
- htmx is one more thing to keep up to date, by hand.
- With no JSON between page and server, another client (a phone app) would use the `/v0` API instead.
