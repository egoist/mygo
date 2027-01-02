# MyGo agent plugin

Skills for coding agents that create or maintain [MyGo](https://mygo.run)
apps: the `mygo` CLI, native UI lifetimes, experimental native modules, and
`mygo-automation`.

Install from this repository's marketplace (see the root README). The same
guidance ships into new apps via `mygo init` / `mygo install-skills` under
`.agents/skills/` for maintenance and native modules; this plugin also
adds the top-level MyGo workflow and automation skills.

`mygo-maintenance`, `mygo-native-modules` and `mygo-automation` are copies.
Edit their sources, then run
`go test ./cmd/mygo -run TestMarketplaceSkills -update-marketplace`.
The same test fails when a copy differs.
