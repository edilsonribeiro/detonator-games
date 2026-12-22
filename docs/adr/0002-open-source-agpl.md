# 2. Open source under AGPL-3.0, funded by donations

Date: 2026-12-22 · Status: Accepted

## Context
The code is meant for anyone. The maintainer runs a public server but will not sell access. Anyone else may run
their own server. A permissive license (MIT, Apache-2.0) would let a third party improve the code privately and
offer it as a closed hosted service.

## Decision
License the code under the GNU AGPL-3.0. The maintainer's server is free and funded by donations (details later).

## Consequences
- Anyone who runs a modified server must publish the changes. The official server complies by linking to the source.
- Some companies avoid AGPL code. Acceptable: the audience is players, not companies.
- Relicensing later needs consent from every contributor (or a contributor agreement signed up front).
- Pokémon names, sprites and data belong to Nintendo. Not charging lowers the risk; the public server should not
  redistribute game assets (each operator generates them from their own copy of the decompilation projects).
