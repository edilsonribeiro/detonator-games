# 21. Advice is computed by the server; guides are files

Date: 2026-12-29 · Status: Accepted

## Context
The prototype gave battle advice, showed the current map with the way to items, followed the story, and compared the
team with a written guide. The first two follow from the game's rules. The last two are someone's writing: opinions,
a chosen team, texts in one language.

## Decision
- Place, route and battle advice are part of the generation 3 decoder and of `/state`. They answer with reason codes
  and numbers; the site turns them into text in each language.
- Without a pack that has what they need, they are `null` and the rest of the page is unchanged.
- The story and the team come from an optional **guide file** ([guides.md](../guides.md)), loaded with `-guide`.
  Its conditions are data (flag, badge, item, variable), never code. Its texts carry their languages.
- The project ships no guide.
- The map is drawn by the server as two SVG pictures, the floor and what moves, so a step does not resend the floor.

## Consequences
- The page still has no script of its own ([0019](0019-server-rendered-pages-with-htmx.md)).
- Advice is an estimate: it leaves out held items, weather and most abilities.
- The route is only worked out inside the current map, and ignores people in the way and boulder puzzles.
- A guide in one language is shown in that language to everyone.
