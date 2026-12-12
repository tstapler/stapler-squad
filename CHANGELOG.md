# Changelog

## [2.12.0](https://github.com/tstapler/stapler-squad/compare/v2.11.1...v2.12.0) (2026-12-12)


### Features

* **remote:** add the command-transport kernel, remote spec types and policy gate ([f14be12](https://github.com/tstapler/stapler-squad/commit/f14be123ff60047f1c81cf82a9395c15247773f6))
* **remote:** command-transport kernel, remote spec types and policy gate ([3dca343](https://github.com/tstapler/stapler-squad/commit/3dca343233127a97466c93fc480f4e86cf6a4d86))


### Bug Fixes

* **ci:** fail the Bazel e2e job when a test fails ([9c06a9d](https://github.com/tstapler/stapler-squad/commit/9c06a9dc09775ff807a0bfda736c3f2b210a4c57))
* **ci:** fail the Bazel e2e job when a test fails ([cfd30c8](https://github.com/tstapler/stapler-squad/commit/cfd30c89371d28c8fa546ac7c764f52321cd57ec))
* **ci:** keep the advisory steps inside the runner's disk and time budget ([e229d58](https://github.com/tstapler/stapler-squad/commit/e229d5801e72861656d84bda51831f03b687b417))
* **ci:** keep the Android SDK on the runner and use the budget-check form the guard test expects ([b0c1a6e](https://github.com/tstapler/stapler-squad/commit/b0c1a6e2e20af7321eff2b6999bb7c06918dec1d))
* **ci:** keep the e2e trim cap under the runner's limit, widen triggers, and record the S9 verdict gap ([e77296f](https://github.com/tstapler/stapler-squad/commit/e77296f88249e38cdbac96d8234194bd545fbfc7))
* **ci:** make the advisory Bazel steps runnable and non-vacuous ([4728f48](https://github.com/tstapler/stapler-squad/commit/4728f487a355de92820f943131ea643ba8275472))
* **ci:** save the Bazel disk cache only on main so PR runs start warm ([1318991](https://github.com/tstapler/stapler-squad/commit/13189913720cb3096f984396f8013d8221be337b))
* **ci:** save the Bazel disk cache only on main so PR runs start warm ([4d6e797](https://github.com/tstapler/stapler-squad/commit/4d6e79770a65e5278d8769af6170a08594133a15))
* **e2e:** limit the serial-follower skip to specs that run serially ([78e6a45](https://github.com/tstapler/stapler-squad/commit/78e6a453f39e354345d5b6f392960932f7e13aa0))
* **e2e:** retry every drag-select in the terminal popover spec ([f9696a2](https://github.com/tstapler/stapler-squad/commit/f9696a26c63b1a7795436b69c44a273be0041f73))
* **e2e:** skip serial followers of baseline-fail tests on PR runs ([a000a3a](https://github.com/tstapler/stapler-squad/commit/a000a3a97b5c0d276f9f3c916db0f10440f62b39))
* **e2e:** skip serial followers of baseline-fail tests on PR runs ([e56e96a](https://github.com/tstapler/stapler-squad/commit/e56e96a8b19a94f72007cd7c2a719a3b0b91d12f))
* **remote:** keep the kernel slice green on its own: scandata entries and exempt config-surface rows for the new flags ([82f04d6](https://github.com/tstapler/stapler-squad/commit/82f04d65c086e499fbd8b0d8af8fb840bef2ffa4))
* **triage:** continue once after "Waiting for agents" output and cap parse_error respawns ([1eaf4dc](https://github.com/tstapler/stapler-squad/commit/1eaf4dc9ce7d7873bdc9e3046a45764757e62be8))
* **triage:** one inline continuation after 'Waiting...' output, parse_error retry cap, no-subagent prompt ([37358e9](https://github.com/tstapler/stapler-squad/commit/37358e9ea1c4a8e304e0fa306ef32303f15b5413))

## [2.11.1](https://github.com/tstapler/stapler-squad/compare/v2.11.0...v2.11.1) (2026-12-10)


### Bug Fixes

* **build:** cover the script and C compiler in the build ID; pin the 256-char scan limit ([7184707](https://github.com/tstapler/stapler-squad/commit/7184707e5839c862f4e1a73fc8f4ea6441eb5a15))
* **build:** make the otel-woven binary's build ID independent of the exec root ([e64171e](https://github.com/tstapler/stapler-squad/commit/e64171e4c7fd4b2f30dc504d4a0e91a328436e78))
* **build:** make the woven binary deterministic and remove two nightly flakes ([ff5561e](https://github.com/tstapler/stapler-squad/commit/ff5561ec41946c3b575d0c2d9f7264ef7e4a6228))
* **build:** run gen-gate first in make build ([1b7de55](https://github.com/tstapler/stapler-squad/commit/1b7de550fea4e41c562d31d848fa2639692f2ee3))
* **e2e:** close stale-clipboard and unverified-selection holes in the popover spec ([23e391f](https://github.com/tstapler/stapler-squad/commit/23e391f15078893766dec8944a94e1b20acee06e))
* **e2e:** match whole-URL popover links and the switcher's combobox role ([749bfcf](https://github.com/tstapler/stapler-squad/commit/749bfcfeb45c0ab8163ded61177d8c69c931c4fb))
* **git:** never give two worktrees the same path suffix ([cf2ab59](https://github.com/tstapler/stapler-squad/commit/cf2ab59307956a10264d838e46d6bc63ad6738b8))
* **tmux:** match client to embedded tmux-&lt;hash&gt; server; embed tmux+tymuxd in make build ([cac2552](https://github.com/tstapler/stapler-squad/commit/cac2552701fad3ac7d29dd8b48ae24eb108132db))
* **tmux:** match hashed tmux-&lt;hash&gt; server binaries in ResolveClientForSocket ([8c9dec0](https://github.com/tstapler/stapler-squad/commit/8c9dec0787244c95ef9b615c68eb63bb787f93c3))

## [2.11.0](https://github.com/tstapler/stapler-squad/compare/v2.10.0...v2.11.0) (2026-12-09)


### Features

* **approvals:** make the domain-age check opt-in via STAPLER_SQUAD_DOMAIN_AGE_CHECK ([2e7de00](https://github.com/tstapler/stapler-squad/commit/2e7de00bda6dd1dd1afa2a7fa7a880e6cf29ea19))
* **auth:** gate passkey registration to live sessions off the remote listener ([3a8fe97](https://github.com/tstapler/stapler-squad/commit/3a8fe97ccf0258e0f7175c528c75af105c4e1cea))
* **auth:** harden RegisterOrigin, scope credentials by RP ID, mint per-RP sessions ([bc5b09f](https://github.com/tstapler/stapler-squad/commit/bc5b09fe3ae44105d8ca40a85ce814718e10bb64))
* **auth:** list the RP ID on each stored passkey ([732ca94](https://github.com/tstapler/stapler-squad/commit/732ca94c2a923815648ca82cd51a59a7380f25ae))
* **auth:** passkeys on the trusted proxy origin (behind passkey_proxy_enabled) ([baf10ce](https://github.com/tstapler/stapler-squad/commit/baf10cea9a02c1a293e42cee7328713a538e64e2))
* **auth:** require user verification on proxy RP IDs ([07db050](https://github.com/tstapler/stapler-squad/commit/07db0502e43be11121f143c6ab5556da4659713c))
* **auth:** wire passkeys on proxy origins behind passkey_proxy_enabled ([44911ff](https://github.com/tstapler/stapler-squad/commit/44911ff2c37436f5830477c48bedae443ece57ed))
* **autonomous:** detect repeated-action loops, steer once, then park ([1da611b](https://github.com/tstapler/stapler-squad/commit/1da611bf0d8cc4b772225ae3cf8b24d681007c22))
* **autonomous:** stuck-loop detection steers once then parks on repeated actions ([aff34d5](https://github.com/tstapler/stapler-squad/commit/aff34d510b3d5ade377a67a91e7a7d8490f66f07))
* **backlog:** epic items decompose into a dispatchable DAG of child items ([33d2e65](https://github.com/tstapler/stapler-squad/commit/33d2e653c36f84a40b7355886293299d5e4d6964))
* **backlog:** record end_reason and ended_at on session exits ([b7bc7c6](https://github.com/tstapler/stapler-squad/commit/b7bc7c632c24d11e9f65eea87289b6a5aa82b5ba))
* **classifier:** auto-allow python stdin heredocs with stdlib-only imports ([cd1a908](https://github.com/tstapler/stapler-squad/commit/cd1a90875f6857eafac725161f1ad1f90df2f16a))
* **diff:** IDE-grade Diff tab with file tree, wrap, intra-line highlights and lazy files ([8acd828](https://github.com/tstapler/stapler-squad/commit/8acd828c9c3739c791346fce486924edff5c632b))
* **github:** expand environment variables in external PR source commands ([#2013](https://github.com/tstapler/stapler-squad/issues/2013)) ([9141e03](https://github.com/tstapler/stapler-squad/commit/9141e03500fe7186f4629fd209c24193c52d684c))
* **github:** import gh CLI accounts by delegating requests to gh api ([6dc40a0](https://github.com/tstapler/stapler-squad/commit/6dc40a09f783f270e2123fb1e5c7a175b4c55d3d))
* **github:** REST fallback and pluggable per-host PR sources ([b89294e](https://github.com/tstapler/stapler-squad/commit/b89294e2cacb4ed1a87daa9e2dfd4e880cdcbdfd))
* **tymux:** refuse enabling tymux when tymuxd binary is missing ([#1987](https://github.com/tstapler/stapler-squad/issues/1987)) ([f6b7988](https://github.com/tstapler/stapler-squad/commit/f6b798896f4d9b440a25a7e914954407a2c3aa9f))
* **web:** add a passkey for the proxy address and sign in with it ([d7a3041](https://github.com/tstapler/stapler-squad/commit/d7a3041061f71f3b7e2c6c0bbdb49851f25990a0))
* **web:** workspace auto layout, sessions switcher, window-&gt;workspace copy ([ca46966](https://github.com/tstapler/stapler-squad/commit/ca469662de5b43593b7fe30dba57b7021c071ab7))
* **web:** workspace auto layout, sessions switcher, window-&gt;workspace copy ([d777d41](https://github.com/tstapler/stapler-squad/commit/d777d4137c7b54d528c716f77e0f4b2a04d5ec1b))


### Bug Fixes

* accept branch URLs containing "%" and pull request links with a query or anchor ([2520a6b](https://github.com/tstapler/stapler-squad/commit/2520a6b281b92d1a13839c8e4b7d052b28a0125b))
* **approvals:** stop domain-age escalations, batch analytics writes, allow uptime ([e1ab29f](https://github.com/tstapler/stapler-squad/commit/e1ab29fbac376454e91a9e9d3368e90582fa012c))
* **approvals:** stop domain-age escalations, batch analytics writes, allow uptime ([8ea0c38](https://github.com/tstapler/stapler-squad/commit/8ea0c38a980866104aa19882dae55c4ee1e0400c))
* **auth:** always mark the proxy RP ID session cookie Secure ([a035a05](https://github.com/tstapler/stapler-squad/commit/a035a054a9d116ce5069886cba1ba796237d8e86))
* **auth:** confine proxy sessions and ceremonies to their origin ([36a751d](https://github.com/tstapler/stapler-squad/commit/36a751d71f28f8429ea19efc883f017cf4c1b127))
* **auth:** keep minting a fresh session on LAN passkey registration with a live session ([7000a4a](https://github.com/tstapler/stapler-squad/commit/7000a4a005ee2ad5cc34cc9134e5e4d5faaaf333))
* **auth:** origin-check every state-changing POST and scope proxy sessions' privileges ([cdc4c47](https://github.com/tstapler/stapler-squad/commit/cdc4c47123ec03fecc000180dced178d5404e49c))
* **auth:** print the :8444 setup token when only proxy passkeys exist ([e461b69](https://github.com/tstapler/stapler-squad/commit/e461b69aea2329d9bdbb7e4c5df4686344108213))
* **auth:** register proxy passkey origins before the routes mount and fail closed on trusted hosts ([c4a2e62](https://github.com/tstapler/stapler-squad/commit/c4a2e62639ee7a83f2a2aeaf39dd562aa8d042e7))
* **auth:** register proxy RP IDs from the cached passkey_proxy_enabled decision ([c22e163](https://github.com/tstapler/stapler-squad/commit/c22e16325f806cc21950ef9b54a922d498b01f3d))
* **auth:** scope last-credential revocation, status, session binding and ceremonies per RP ID ([184f54e](https://github.com/tstapler/stapler-squad/commit/184f54e340ac8020bbc24c7cbf167c5d729f7d51))
* **auth:** serve a JSON auth-off /auth/status when no auth is configured ([3267b5a](https://github.com/tstapler/stapler-squad/commit/3267b5ae11bd4641d7904da19ddc22faaa7a8ea1))
* **auth:** stamp proxy sessions with the same normalised RP ID the lookup uses ([208cd2c](https://github.com/tstapler/stapler-squad/commit/208cd2c9b8ce25f370f31823a09499202dc4c381))
* **autonomous:** exempt failing sleep N&gt;=10 polls from loop detection ([01cf00d](https://github.com/tstapler/stapler-squad/commit/01cf00d57e9924931e94270ee8f66d39c8fcc9ae))
* **autonomous:** harden loop detector fingerprints; raise scoping budgets ([a6c4963](https://github.com/tstapler/stapler-squad/commit/a6c4963867bb17e6b5a2d5096906890eb88da259))
* **autonomous:** keep parked loop sessions parked; harden detector reads ([c565829](https://github.com/tstapler/stapler-squad/commit/c565829eb5b1430cea746255cf9c5c91c79389a9))
* **autonomous:** per-field loop threshold defaults, accurate steer outcome, UTF-8-safe truncate ([d9c4688](https://github.com/tstapler/stapler-squad/commit/d9c4688f6f9f26eecb8506508b93c4f8f725b25e))
* **autonomous:** require diverse actions to re-arm steer; narrow sleep exemption ([5a4ca4c](https://github.com/tstapler/stapler-squad/commit/5a4ca4c146ffa8eabfc636e66682bf493a9bfab2))
* **autonomous:** stop loop detector tripping on polling, hash image results, re-arm steer, no failed outcome on park ([32f4084](https://github.com/tstapler/stapler-squad/commit/32f40845edfebefcb6ead616221fa55711e1578f))
* **autonomous:** tagged switch for lint, register wake-tool mentions in polling guard ([7c59465](https://github.com/tstapler/stapler-squad/commit/7c59465d0d92525eca8b8df15f137404e76499ac))
* **backlog:** apply epic holds when a session attaches to or an agent starts a child ([0d0c26c](https://github.com/tstapler/stapler-squad/commit/0d0c26c69f315bb406aa01a1483e88522ce3463b))
* **backlog:** check superseded PRs against the resolved default branch ([d565f75](https://github.com/tstapler/stapler-squad/commit/d565f752a1f29b9a710b6154bd67603c1653e539))
* **backlog:** close a superseded PR only when it targets the default branch ([da232a1](https://github.com/tstapler/stapler-squad/commit/da232a18eecbe8fe6e821e9dc50e35b709a5669d))
* **backlog:** close the remaining routes out of a landed-PR hold and keep tests offline ([22da1ea](https://github.com/tstapler/stapler-squad/commit/22da1ea853b20421375cb31f4c0aa88883949b8d))
* **backlog:** credit earlier work sessions only within the current attempt ([cde9ff1](https://github.com/tstapler/stapler-squad/commit/cde9ff1187ce9fb81398c7e3e5296a32c05c3663))
* **backlog:** do not flag a re-claimed item as stopped before its session row exists ([a6102e3](https://github.com/tstapler/stapler-squad/commit/a6102e3419ac5176aaa6a0f29bfb04d94184257f))
* **backlog:** do not rerun a ship whose failure a retry cannot fix ([0aa2912](https://github.com/tstapler/stapler-squad/commit/0aa291230fe48ef4d7d0f8975df78154282a6f43))
* **backlog:** don't treat a git merge main fast-forward as shipped work ([a795750](https://github.com/tstapler/stapler-squad/commit/a795750260816724cf0408d5080cdd2002bb9cde))
* **backlog:** don't treat a git merge main fast-forward as shipped work ([48b0ce7](https://github.com/tstapler/stapler-squad/commit/48b0ce74670cc8f5675aa3ec042e9cd47515f507))
* **backlog:** finish a superseded PR later when the done write fails, and tidy hold notices ([2ffc11d](https://github.com/tstapler/stapler-squad/commit/2ffc11d6a743946285744ab516b2bde9acdaee20))
* **backlog:** give the landed-PR hold its own stuck reason with no retry action ([828ca6f](https://github.com/tstapler/stapler-squad/commit/828ca6f69ea18597622d0ea5bb482ac4d5f2fe42))
* **backlog:** hold a landed PR into another branch instead of starting a fix session ([4b270a7](https://github.com/tstapler/stapler-squad/commit/4b270a7ab8dcc87d441624d4dc79ea8f655ab828))
* **backlog:** hold a ship whose output PR could not be checked ([adad52d](https://github.com/tstapler/stapler-squad/commit/adad52dfc93b854df032d6ff32b9ad0f4fe92c54))
* **backlog:** judge authorship across every work session on the branch ([a9889d1](https://github.com/tstapler/stapler-squad/commit/a9889d11b1f2a622eced52dfa219098aad7cb147))
* **backlog:** keep epic items a no-op while off and fix epic planning and checks ([390c756](https://github.com/tstapler/stapler-squad/commit/390c75666d3f2b5ad7b2c127ecc7d13989391993))
* **backlog:** keep stopped and hibernated work from going unnoticed ([8f98c86](https://github.com/tstapler/stapler-squad/commit/8f98c86cc032d70dab4e870e82a044f3d93a0faa))
* **backlog:** keep the stopped-work row when the claim lookup fails ([f907d00](https://github.com/tstapler/stapler-squad/commit/f907d00f59cb8ad5f9ea238509a6dd57632232a3))
* **backlog:** make epic items work end to end, behind epic_items_enabled ([5c1f9f4](https://github.com/tstapler/stapler-squad/commit/5c1f9f42f2ff037a74c2d7e229d45581f50e37a0))
* **backlog:** make Shutdown wait for epic dispatch and event goroutines ([565508a](https://github.com/tstapler/stapler-squad/commit/565508a9a259afe5b98f9636d81d95a1ac0caf07))
* **backlog:** push rework for a tracked cross-repo PR and match such PRs strictly ([2ceada3](https://github.com/tstapler/stapler-squad/commit/2ceada35bf2ceff565680807b706dc03f602ca48))
* **backlog:** query a tracked PR in the repo its URL names ([28463bd](https://github.com/tstapler/stapler-squad/commit/28463bd6d23ac92b2b75f48ff127f11cc9282538))
* **backlog:** re-check authorship against the branch before closing ([74b1ae6](https://github.com/tstapler/stapler-squad/commit/74b1ae68bbaf3d8adb8fa38bf30c6f2390d94f8c))
* **backlog:** record truthful session end reasons for our own kills and stops ([669ed5f](https://github.com/tstapler/stapler-squad/commit/669ed5f505c98e3bbb03345d4d9b01829880dbf3))
* **backlog:** retry failed same-repo ships and keep cross-repo holds through a snooze ([2a755b8](https://github.com/tstapler/stapler-squad/commit/2a755b8b0b92daa062b3951f0d185949f36b5b59))
* **backlog:** stop repeating a held cross-repo ship and report PRs that are not recorded ([3439120](https://github.com/tstapler/stapler-squad/commit/3439120e5d40793b34f4f25972f1a3bfd4ce3ce1))
* **bazel:** regenerate the otel overlay after ssh_config became a direct dependency ([589b9b3](https://github.com/tstapler/stapler-squad/commit/589b9b3b74b0ee222fd93cb4882b53cb1f29e536))
* bound retries of a failed PASS ship with the push_failed backoff ([1a4e46d](https://github.com/tstapler/stapler-squad/commit/1a4e46d08abb43777f28ce30ccadc0e5d625440a))
* **build:** add gpython to the otel weave overlay; split callShapeProblem ([8763065](https://github.com/tstapler/stapler-squad/commit/8763065aec718cca9b943e5b903280e88e6d864a))
* **build:** list ssh_config as a direct dependency in the otel overlay ([3e59c64](https://github.com/tstapler/stapler-squad/commit/3e59c64e748c0cd79546585c7854bf5211183746))
* **build:** list ssh_config as a direct dependency in the otel overlay ([3c33bb9](https://github.com/tstapler/stapler-squad/commit/3c33bb9cd2419d418ca6c04f6ddc55d2e4d34b0e))
* **bzl:** quote EXEC assignment in wrapper_test to clear shellcheck SC2209 from main ([52d283a](https://github.com/tstapler/stapler-squad/commit/52d283aaab0326dca75b63baaf97eafb4222da95))
* **bzl:** quote the EXEC value so make lint-shell passes (SC2209) ([2f681cc](https://github.com/tstapler/stapler-squad/commit/2f681ccadf0df1759ca1aeb2285a08bdde45f6a9))
* **capacity:** skip polling providers without credentials and show 'not configured' ([#2003](https://github.com/tstapler/stapler-squad/issues/2003)) ([6d44d53](https://github.com/tstapler/stapler-squad/commit/6d44d537793b61b8269ba954d76517fd0a332d58))
* **cdp:** bound Chrome-wait loop with backoff, add Unavailable state and retry ([#1993](https://github.com/tstapler/stapler-squad/issues/1993)) ([a6f5e36](https://github.com/tstapler/stapler-squad/commit/a6f5e36ff90c2b774f5d52b8979704d8840be528))
* **cdp:** guard remaining stale state writes and connection handoff on loop supersession ([4f3c6ab](https://github.com/tstapler/stapler-squad/commit/4f3c6ab2dc6b6f7cf95a6b85a7d9c99b22a77e85))
* **cdp:** make give-up/Retry atomic; show Retry only when unavailable ([1eb5872](https://github.com/tstapler/stapler-squad/commit/1eb587219e48cb665cf78af822fe1d13c803f06b))
* **cdp:** make give-up/Retry atomic; show Retry only when unavailable ([e60683c](https://github.com/tstapler/stapler-squad/commit/e60683cf5ab2c7875e536ae35e38f32717607375))
* **cdp:** single live loop per manager, Stop-safe state writes, track Retry/Send to Agent ([6c5d660](https://github.com/tstapler/stapler-squad/commit/6c5d660045be28ecb23b22569ff2b084c5fe1e24))
* **ci:** clear the lint and package budget failures left on main by [#2003](https://github.com/tstapler/stapler-squad/issues/2003) ([ec80b07](https://github.com/tstapler/stapler-squad/commit/ec80b0713355873a77f0912db9d3479b1fed8d02))
* **ci:** compare protos with the merge base, not main's tip ([9fabe37](https://github.com/tstapler/stapler-squad/commit/9fabe37bf122976aa16363ce9ffa297b9a3be7db))
* **ci:** isolate proto-check git calls, run its buf test in lint, guard the Makefile ([83986b7](https://github.com/tstapler/stapler-squad/commit/83986b7b961ee0f23410b6dcf41e230598dab50f))
* **ci:** run buf breaking against the merge base, not main's tip ([50eebf6](https://github.com/tstapler/stapler-squad/commit/50eebf60fbc574544c57eb58c7cbb68f259b4d1d))
* **ci:** run main's proto check on branches that predate it ([748a86a](https://github.com/tstapler/stapler-squad/commit/748a86a6c9f05a2541e4b10baf3c9c669df7fc1d))
* **ci:** torn-ref flake, mislabelled budget overruns, PTY race step that could not fail ([7d6bc34](https://github.com/tstapler/stapler-squad/commit/7d6bc3443ea081e67a5d500b479b9bbd8039c90c))
* claim Up Next is clean only after every tracked repo has answered ([468f05a](https://github.com/tstapler/stapler-squad/commit/468f05a0789637a103eaebfce9976bef05eaa873))
* claim Up Next is clean only after every tracked repo has answered ([e4d0f30](https://github.com/tstapler/stapler-squad/commit/e4d0f30d00f01f7df9e03924bf344785f658ab90))
* **classifier:** allow user class names only as call targets in python allowlist ([b313faa](https://github.com/tstapler/stapler-squad/commit/b313faa03e7354c59ac90ac1aef4bc06040a50b6))
* **classifier:** AST allowlist for auto-allowed python (-c and stdin heredoc) ([5158ecb](https://github.com/tstapler/stapler-squad/commit/5158ecb8452630576d5c1a8aeef0d9cf6df97703))
* **classifier:** AST allowlist for auto-allowed python (-c and stdin heredoc) ([979e203](https://github.com/tstapler/stapler-squad/commit/979e203dbb17c13785bfe20fe702c18c72f725af))
* **classifier:** close PEP 263 cookie and unbound Path.replace bypasses in python allowlist ([aa04095](https://github.com/tstapler/stapler-squad/commit/aa04095f48b329efb07b2bc988f67e2f1f2f051f))
* **classifier:** judge the original python sub-command in compounds; drop printf/test from plant-free set ([eff819b](https://github.com/tstapler/stapler-squad/commit/eff819bfef23a20dd2a341ce5037224957092aa2))
* **classifier:** module aliases never resolve as values; reject argparse namespace= ([ddfd873](https://github.com/tstapler/stapler-squad/commit/ddfd8739525f2991045d1872348a4071b6dd135f))
* **classifier:** never auto-allow python behind a recursive-eval wrapper; pin each guard layer ([c9fbc21](https://github.com/tstapler/stapler-squad/commit/c9fbc216d5764967d2d3d77771bae825afa39d50))
* **classifier:** reject \N named-character escapes and backslashes in format templates ([843ed91](https://github.com/tstapler/stapler-squad/commit/843ed9150469f1abf65ba0af6cc4fb84ed96433a))
* **classifier:** reject aliased argparse parse_args(namespace) and pin parser-drift syntax ([c421cb7](https://github.com/tstapler/stapler-squad/commit/c421cb7b51f7ffd858fc88ce6719ff926f55af84))
* **classifier:** reject class statements and decorators in python allowlist ([6b615fe](https://github.com/tstapler/stapler-squad/commit/6b615fef1482fcc9a3beb8aea46f89f8c1700ccd))
* **classifier:** reject expanding shell words and planted-module compounds for python ([72b982c](https://github.com/tstapler/stapler-squad/commit/72b982c6ba6093de83eb65cb5b134bf5b2028db5))
* **classifier:** require -I for python -c, escalate unparseable python commands, treat &gt;&file as a file redirect ([6582a25](https://github.com/tstapler/stapler-squad/commit/6582a251973cac9c90d04f914a87aabc7a154aa5))
* **classifier:** whitelist the shell shape around auto-allowed python runs ([4774c4a](https://github.com/tstapler/stapler-squad/commit/4774c4a7fc2974117a1066fc562d0ae642c67989))
* **config:** harden confined path checks for the Claude config dir ([286ddb8](https://github.com/tstapler/stapler-squad/commit/286ddb8e8061c789dcf8682bed044f447aaa8b8f))
* **credkit,uploads:** don't read an expired Claude token as 'not configured'; close uploads dir race ([9f1a89f](https://github.com/tstapler/stapler-squad/commit/9f1a89fec0571fff45e551ac802fb3a6474ffa51))
* **credkit,uploads:** expired Claude token is not 'not configured'; close uploads dir race ([4256c81](https://github.com/tstapler/stapler-squad/commit/4256c8175d4f15f133cade6dc24528490ec9859d))
* **credkit:** log expired-token errors once, label credential_expired, add regression tests ([005ff0c](https://github.com/tstapler/stapler-squad/commit/005ff0c46d325864ace250a964c6637b4b7591ad))
* **demo:** always write the claude stand-in and a failing gh stand-in ([d78f261](https://github.com/tstapler/stapler-squad/commit/d78f2610fe08d6aadf5b501067388c20621bf0e4))
* **demo:** refuse the seeder's own home before every RPC seed using only read-only calls ([6ce0309](https://github.com/tstapler/stapler-squad/commit/6ce03096055523452c62247f0b55925d64c11f3b))
* **diff:** narrow layout, content-aware viewed marks and large-diff fixes ([ade8f14](https://github.com/tstapler/stapler-squad/commit/ade8f1430164c5710cdec4952455beb9d507cfc1))
* **diff:** open header-only file sections and judge more-below by the content's context ([6b97681](https://github.com/tstapler/stapler-squad/commit/6b976815b3242c13238b540cc315278accb7aaa2))
* **diff:** report real blob ids in the working-tree diff and close viewer gaps ([abcf4db](https://github.com/tstapler/stapler-squad/commit/abcf4db3ba36e28d4b2a4f9a57f5b80ec7121322))
* **diff:** satisfy current lint, e2e isolation and media guards ([9a53514](https://github.com/tstapler/stapler-squad/commit/9a53514c6934e2e38b962a6d8987b03d942c4197))
* do not leave a pane running for a session retired during health recovery ([9ccf35f](https://github.com/tstapler/stapler-squad/commit/9ccf35f18150e78794df2a49abdae4266f83a27b))
* do not leave a pane running for a session retired during health recovery ([81013ea](https://github.com/tstapler/stapler-squad/commit/81013ea8274a0452003bb7cf73cef7da2bd58929))
* **epics:** close review findings on agent moves, holds, deletion and the flag ([6953b45](https://github.com/tstapler/stapler-squad/commit/6953b4579e82ed77e4887ffd55199f56eb021759))
* **epics:** drop the deadline on a started dequeue claim ([2053800](https://github.com/tstapler/stapler-squad/commit/205380016f4e43e19e4dd434416052c2289af8e0))
* **epics:** keep the archive refusal message for epics ([91119af](https://github.com/tstapler/stapler-squad/commit/91119afdb226a9433282cf24c1f51cccd504d69d))
* **epics:** narrow the integration-check hold exemption and cancel dispatch on shutdown ([5b2dcd2](https://github.com/tstapler/stapler-squad/commit/5b2dcd26731060b0f084b330080fc16245eef1ad))
* **epics:** narrow the integration-check hold exemption and cancel dispatch on shutdown ([9f26b2e](https://github.com/tstapler/stapler-squad/commit/9f26b2e5769bcb53895611e6d6e4646e1762b52a))
* **epics:** run a started dequeue claim to completion across shutdown ([95395d6](https://github.com/tstapler/stapler-squad/commit/95395d6fa0e5946b6674e6c791ef5dfc46aa76de))
* **git:** allow removing a worktree whose submodules hold nothing to lose ([ab01127](https://github.com/tstapler/stapler-squad/commit/ab011274ee1bc9e0efac7ab0328500043877c2f7))
* **git:** bump go-git fork to v5.19.3-ssq.7 so readers never see an empty ref ([f3c5f2b](https://github.com/tstapler/stapler-squad/commit/f3c5f2b04a14937dce5da9ecb5eebeadd5bdd5a9))
* **git:** check submodule git dirs before removing a clean worktree ([6374db1](https://github.com/tstapler/stapler-squad/commit/6374db14824804304de2eaaa1e346b032ebb07d9))
* **git:** count a non-empty index on an unborn HEAD as uncommitted work ([bddf436](https://github.com/tstapler/stapler-squad/commit/bddf4368709d7d8eae3d41a02dbe6cfc9bd89612))
* **git:** do not HTML-escape rewritten settings ([bdabd41](https://github.com/tstapler/stapler-squad/commit/bdabd4138201b4f30f251f7dca5d9a1711960329))
* **github:** fall back to a 0600 file when no OS keyring is available ([1da930a](https://github.com/tstapler/stapler-squad/commit/1da930abe7f2bb4f8f50c9e874eef6033fe4182d))
* **github:** harden REST fallback, keychain fallback and delegated accounts ([5be828f](https://github.com/tstapler/stapler-squad/commit/5be828fdd0e43f9f66cfea91287faa8a3e1b34cf))
* **github:** never hand the gh-cli delegation marker to non-ghHTTPClient consumers ([d58b1a6](https://github.com/tstapler/stapler-squad/commit/d58b1a6ca830be01cb045940ce6ae1956354bc7b))
* **github:** scope hour-long primary limits to the exhausted resource ([4cf66aa](https://github.com/tstapler/stapler-squad/commit/4cf66aa5e9d776283b54dbbfa8df2d9acff734a9))
* **github:** scope rate-limit fail-fast to the host that reported it ([15a4e89](https://github.com/tstapler/stapler-squad/commit/15a4e899c4771c1f1bddca5f5d2c5075beedcdf2))
* **github:** stop reporting gateway 403s as secondary rate limits; reject placeholder gh tokens ([e4d16e3](https://github.com/tstapler/stapler-squad/commit/e4d16e3ffd38272effdee603786dde86ac3286f4))
* **github:** tag device-flow code/token requests as interactive ([748a4e3](https://github.com/tstapler/stapler-squad/commit/748a4e3e68954e5c4ff717ed340723d5527912ac))
* **github:** tag device-flow login and cache login resolution as interactive ([3c63fc5](https://github.com/tstapler/stapler-squad/commit/3c63fc5ac514b20eee1077bd39f1c8be0224d494))
* **github:** tag token-import /user validation as interactive ([5df1f93](https://github.com/tstapler/stapler-squad/commit/5df1f93a97a5c3b7ed51222e979db00502b9f73a))
* **github:** tag token-import /user validation as interactive ([c6b7545](https://github.com/tstapler/stapler-squad/commit/c6b7545e17bc8cc3f5c049a02bc0c40a572cbaa5))
* **git:** keep a worktree whose removed submodules hold unpushed commits ([ab2b47f](https://github.com/tstapler/stapler-squad/commit/ab2b47f73d599678f394c3bf6605bacd2ec10f3b))
* **git:** keep the user's empty hook events when stripping injected hooks ([4823957](https://github.com/tstapler/stapler-squad/commit/48239575e47cef7da107239114f8d927f2ef9547))
* **git:** let worktrees with never-initialized submodules be paused and removed ([f430c0b](https://github.com/tstapler/stapler-squad/commit/f430c0b17cee334e6eed8ef8e7a6adbda3432f65))
* **git:** never commit a settings file the user's git excludes ignore ([57cbeec](https://github.com/tstapler/stapler-squad/commit/57cbeecc958559078f193e48d508c6c08081ff03))
* **git:** never lose user content when keeping injected hooks out of commits ([0806cef](https://github.com/tstapler/stapler-squad/commit/0806cef80153bc9d12ff23f98782b9752f620a38))
* **git:** save git-ignored settings aside instead of blocking worktree removal ([1269d20](https://github.com/tstapler/stapler-squad/commit/1269d2061bf26c513cbea453b17ea0f58ea91336))
* **git:** unstage injected hooks when a settings file makes the commit fail ([5d5b5e5](https://github.com/tstapler/stapler-squad/commit/5d5b5e53279c6a3f4c24ee630e86abe0c91a2776))
* **hibernation:** apply the fresh-capture clock update through the actor, test all working statuses ([92bb363](https://github.com/tstapler/stapler-squad/commit/92bb363a87fa44f666dafe658948e9ec5724de38))
* **hibernation:** don't hibernate working sessions on a stale idle clock ([66156a6](https://github.com/tstapler/stapler-squad/commit/66156a6f0c78c0a1d7e5edd0495dae31edac66c8))
* hold a PASS verdict whose status write failed ([c65a4e3](https://github.com/tstapler/stapler-squad/commit/c65a4e3d80b57f07a3caf0279854db92a80f08c7))
* keep a failed rework push on record through drift recovery ([c5f0d2b](https://github.com/tstapler/stapler-squad/commit/c5f0d2bc83e9431dd0aec504a88b4c49dab545d9))
* keep a recovering repo unanswered until its results are published ([8b364bc](https://github.com/tstapler/stapler-squad/commit/8b364bcfe379141d1aef667ff870659aa221c46a))
* keep branch names containing "#" and accept only repository web addresses as paths ([8d01b90](https://github.com/tstapler/stapler-squad/commit/8d01b9068993ffdddef2ff0b034fc55a3ef378f8))
* keep the logs still at its fixture rows under the live tail ([8d88d8c](https://github.com/tstapler/stapler-squad/commit/8d88d8cbcf54d01f65ef3a3af4a91665182268ab))
* **logs:** count queued lines through the active level and search filters ([c6081ab](https://github.com/tstapler/stapler-squad/commit/c6081ab41e7b58970e644d7c6024f8c321fb4e6f))
* **logs:** keep announcing new lines to screen readers once the buffer is full ([dad7b65](https://github.com/tstapler/stapler-squad/commit/dad7b6512081d20287c9dda94272ab7a447b432b))
* **logs:** list pattern examples newest first now that the log list is oldest first ([76b164f](https://github.com/tstapler/stapler-squad/commit/76b164f9715ca1a3ce9599cf8fbd662ca739d23e))
* **logs:** re-seed the buffer instead of leaving a hole when a poll overflows ([1ef215d](https://github.com/tstapler/stapler-squad/commit/1ef215d0f4942d4b38610a41d7466bb538d98e99))
* **logs:** read each live-tail poll in one request so late-stamped writes are not skipped ([bc645c7](https://github.com/tstapler/stapler-squad/commit/bc645c7f35bf09fea364b649eafcfe2a950d124a))
* **logs:** recompute a relative time range on refresh ([fe56721](https://github.com/tstapler/stapler-squad/commit/fe56721d8c484ce88687a4fc3b7838b52187a866))
* **logs:** start keyboard row selection at the newest line ([9fff790](https://github.com/tstapler/stapler-squad/commit/9fff7905051a65a6e0344b5aca8dd427ed1505fd))
* **logs:** stop appending instead of trimming under a paused reader ([df84a1a](https://github.com/tstapler/stapler-squad/commit/df84a1acbb240b44499a9bb430397a066a9718a2))
* **metrics:** catalog nanos_forced_hashes_total so it stops erroring every export ([fc0f218](https://github.com/tstapler/stapler-squad/commit/fc0f2185b66d63e6c6e769a113104e68505009ae))
* **metrics:** catalog nanos_forced_hashes_total so it stops erroring every export ([ff8ab0f](https://github.com/tstapler/stapler-squad/commit/ff8ab0f7a156f7c76ac9d559ddd2c0bdbafd1e79))
* **omnibar:** accept the top slash command on Enter instead of submitting half of one ([7142b18](https://github.com/tstapler/stapler-squad/commit/7142b1809057ca16da030e312f991fca3c73f11e))
* **omnibar:** let Escape close the @ list first and arrow keys reach workflows ([1215c52](https://github.com/tstapler/stapler-squad/commit/1215c521c47462314ab07f0b16fe3f1bbab52565))
* **promo:** key the OCR allow-list by media name and floor words per file ([9a0ee10](https://github.com/tstapler/stapler-squad/commit/9a0ee10e6c4e9d288f101b2938aea950b78e967c))
* **promo:** run the leak patterns over OCR text and every captioned screen ([c691e10](https://github.com/tstapler/stapler-squad/commit/c691e1053ebff1da55a6db892d70ea2d7d69551e))
* **promo:** tolerate OCR slips in the fictional home and stop flagging .env.local ([4e9720c](https://github.com/tstapler/stapler-squad/commit/4e9720c24ea952da00d1bc483a5ad26b66c2f268))
* prove the diff stills against the new diff viewer layout ([d738e53](https://github.com/tstapler/stapler-squad/commit/d738e5340831b6da145197cf4961bd2f25269806))
* recover UUID-less rows, and keep panes the health check cannot attribute ([0de9775](https://github.com/tstapler/stapler-squad/commit/0de97756438d97b32a83a5e0505843547c76a503))
* repair the e2e failures that pull requests hide, and two contrast bugs ([1be85c8](https://github.com/tstapler/stapler-squad/commit/1be85c81fe16bc4ccf29723b9f0cf8ca610abde7))
* repair the e2e failures that pull requests hide, and two contrast bugs they found ([912e28d](https://github.com/tstapler/stapler-squad/commit/912e28df3e20d41e438e4d1885ecac3126d276c3))
* repair UI and session bugs found while auditing the website demos ([6e82a7c](https://github.com/tstapler/stapler-squad/commit/6e82a7c55741d1300360dbb89b709d9836834033))
* resolve the GitHub URL again when retrying a creation that never cloned ([265c589](https://github.com/tstapler/stapler-squad/commit/265c58904af64dfed51171d75bd4cab49585e42d))
* resolve the GitHub URL again when retrying a creation that never cloned ([ed090fa](https://github.com/tstapler/stapler-squad/commit/ed090fac91c2c4997c86506ade0464effee4b6b6))
* **review-queue:** apply one approval eligibility filter to verdict, metadata and startup sync ([a1ca5ba](https://github.com/tstapler/stapler-squad/commit/a1ca5bac4dd5b3b88aeb113e52eb1946a040ec56))
* **review-queue:** let a waiting hook approval through the post-acknowledgment grace ([6459f93](https://github.com/tstapler/stapler-squad/commit/6459f93546dd146eff2c7cc2d130062ca588f18e))
* **review-queue:** replace the whole approval metadata set on read ([65b9147](https://github.com/tstapler/stapler-squad/commit/65b91477c5d86409290aa5f1b5fdc4776b799a40))
* **review-queue:** tell filtered stream clients when an item leaves their view ([2c90c78](https://github.com/tstapler/stapler-squad/commit/2c90c786f221853c49e0f3fc4d9caa2b0eacd5d9))
* say Up Next is loading or failed instead of claiming all repos are clean ([7f2b5e2](https://github.com/tstapler/stapler-squad/commit/7f2b5e29b08cefaed56a60653ce30b89f7378687))
* **scoping:** repair session/autonomous budget row formatting ([fe74d40](https://github.com/tstapler/stapler-squad/commit/fe74d409897295fd92f4d0331053a6924b44cff0))
* **session:** back off and log once when a worktree's git status check keeps failing ([#1994](https://github.com/tstapler/stapler-squad/issues/1994)) ([490a179](https://github.com/tstapler/stapler-squad/commit/490a179a1199e7c18d43054609f9bfda9757fe20))
* **session:** keep the worktree when content is still uncommitted after the commit ([24bb745](https://github.com/tstapler/stapler-squad/commit/24bb7450b6772972c6e3025787f438dc3dfa8873))
* **sessions:** announce each exit once and run health recoveries on the live instance ([8192894](https://github.com/tstapler/stapler-squad/commit/819289419c887545c9e95df87b230e68d533c2d1))
* **sessions:** cut health recovery on the live instance ([2202eb0](https://github.com/tstapler/stapler-squad/commit/2202eb0fe59992ef1bc1183c9bc05ba24583a33f))
* stop display servers when closing a retired session's recovered pane ([178801b](https://github.com/tstapler/stapler-squad/commit/178801b6a4ac5aa0514ea37f870e1a88d5761dd8))
* stop dropping scans when many repos are tracked ([1509f08](https://github.com/tstapler/stapler-squad/commit/1509f0887ea7d1200b489db64fb8b84b5a7db1a6))
* stop reapplying a PASS verdict after its ship failed ([64719ae](https://github.com/tstapler/stapler-squad/commit/64719aec6b98b6448e7408db67248ecefcb54a5f))
* **telemetry:** match metric upload errors, limit per error class, keep OTEL export on when service.env requests it ([d1bbdb7](https://github.com/tstapler/stapler-squad/commit/d1bbdb791e90c90d90f24485d449a737075a140e))
* **telemetry:** match metric upload errors, limit per error class; keep OTEL export on when service.env requests it ([150ff12](https://github.com/tstapler/stapler-squad/commit/150ff128cdc5a1457c1cb835f1baa8dd719e4c57))
* **telemetry:** per-key none default, exact opt-in rules, narrower export-error matching ([78c5f5a](https://github.com/tstapler/stapler-squad/commit/78c5f5ae969cdf76abfbd031b8111e1243d07944))
* **telemetry:** rate-limit OTLP export errors and default them off without a collector ([#1997](https://github.com/tstapler/stapler-squad/issues/1997)) ([a87c016](https://github.com/tstapler/stapler-squad/commit/a87c016aae6d69f8e57a4c837a1290a871109336))
* walk a linked claudeDir inside home from home, and test the open-time identity check ([a01324c](https://github.com/tstapler/stapler-squad/commit/a01324c7cff53d47adeacbc6e46c734347b1fae7))
* walk the confined config path without links when judging and using a file ([4b249b7](https://github.com/tstapler/stapler-squad/commit/4b249b745f406b98826ccbb32dc18d1ba72465ae))
* **web-app:** Safari IME Enter, combobox role, persist toolbar under desktop override ([3899802](https://github.com/tstapler/stapler-squad/commit/389980292eb9e673b39a40497df4d0be9b067c14))
* **web-app:** workspace switcher a11y/keyboard and per-pane compact toolbar toggle ([44ada8d](https://github.com/tstapler/stapler-squad/commit/44ada8ddfceb98e7949d4b4bb399db484af79f88))
* **web-app:** workspace switcher keyboard/a11y and per-pane compact toolbar toggle ([5022393](https://github.com/tstapler/stapler-squad/commit/5022393819557009ae5343f51dcb62d5b04c2531))
* **web:** acknowledge a review item only after Approve or Deny succeeds ([5b6f1d3](https://github.com/tstapler/stapler-squad/commit/5b6f1d32a6ddfd31ed024dc8199daebee2ba59d6))
* **web:** address review of workspace auto layout ([14130e6](https://github.com/tstapler/stapler-squad/commit/14130e672956fedfb7c6df7a377d4f5a2da55e97))
* **web:** clean up the terminal copy popover and add link actions ([e5d96f7](https://github.com/tstapler/stapler-squad/commit/e5d96f7a628f0a4976c7b64824a3cd45dfda5484))
* **web:** clean up the terminal copy popover and add link actions ([399a5cd](https://github.com/tstapler/stapler-squad/commit/399a5cdd105d663dc6c79205547068ad2de8a158))
* **web:** clear eslint-gate warnings in workspace tab strip and window manager ([e129eb4](https://github.com/tstapler/stapler-squad/commit/e129eb444b8d1f6222a4dafb066e3ad6437f7137))
* **web:** compact defaults follow pane width; no-op viewport updates; resize stability test ([32732ea](https://github.com/tstapler/stapler-squad/commit/32732ea38b94e50a7b33c38bd11a6343fa41bf0e))
* **web:** dialog a11y, typed passkey errors and shared capability check for proxy passkeys ([a00ec38](https://github.com/tstapler/stapler-squad/commit/a00ec389f6f60f214f46c19ff92a12a1f67c8efd))
* **web:** focus a pane when its pooled terminal is pressed ([a25f4e9](https://github.com/tstapler/stapler-squad/commit/a25f4e97dc5138c2c637622dff6d8958619e3734))
* **web:** hide the passkey button without stored passkeys and disable revoke for other addresses ([6a382a6](https://github.com/tstapler/stapler-squad/commit/6a382a624e46996c31c15fd9e9db73d1e186449d))
* **web:** highlight the alias that Enter accepts in bare @ browse mode ([247296c](https://github.com/tstapler/stapler-squad/commit/247296c858affd62deb3fdbf8f14f13cadd47982))
* **web:** ignore non-primary clicks on the popover and skip no-op claims ([5110997](https://github.com/tstapler/stapler-squad/commit/5110997a8b99512bb0bdcba6bec0f214f85af3a4))
* **web:** keep phone key row and saved layout across screen changes ([8c246bb](https://github.com/tstapler/stapler-squad/commit/8c246bb28f209a51dd469496cba9fa82c4801ce5))
* **web:** keep the diagnostic fallback for clean and unknown end reasons ([97890ca](https://github.com/tstapler/stapler-squad/commit/97890ca8aaf28db504a065babc71997290668b7a))
* **web:** keep the selected history card readable under the pointer ([88c7183](https://github.com/tstapler/stapler-squad/commit/88c71834cc612ce4b75176cdb065d47ae324aebb))
* **web:** let a dismissed toast leave while the pointer or focus is still on it ([7b9e7b4](https://github.com/tstapler/stapler-squad/commit/7b9e7b4d2503bdc29dc4174c2eb7ff1ad8ae1d12))
* **web:** mark BrowserTab buttons analytics-exempt so lint warning gate passes ([094ae53](https://github.com/tstapler/stapler-squad/commit/094ae53a3a15d75295cb7beee78d810692df912c))
* **web:** meet AA contrast on tray Approve/Deny and the active backlog view tab ([0d59cde](https://github.com/tstapler/stapler-squad/commit/0d59cdef86f528750b8a0a9d5ac44a6d80ff4f30))
* **web:** redirect focus to session list when focused session is deleted ([#1961](https://github.com/tstapler/stapler-squad/issues/1961)) ([8be0ea9](https://github.com/tstapler/stapler-squad/commit/8be0ea9e4861a5b5db33f516a3ef05a5ed3ff8d2))
* **web:** remove automatic pane re-flow on resize ([a3915a2](https://github.com/tstapler/stapler-squad/commit/a3915a2dbe5733aae5f5045799c64bfdcfa00c1a))
* **web:** scope the account passkey UI to the serving address and tidy the modal focus ([44f66c0](https://github.com/tstapler/stapler-squad/commit/44f66c09d090679e3aa6c30cae765a5a45968abd))
* **website:** find the fixture log row by content, whatever order the viewer uses ([8241401](https://github.com/tstapler/stapler-squad/commit/824140109f88bf084d581a6c5eb2f9ffd2a4ab92))
* **website:** give the recording server an allow-listed environment and wait for its processes ([41ed3ab](https://github.com/tstapler/stapler-squad/commit/41ed3ab128ebbf618f453c6093f0f3a71a3af7f9))
* **website:** keep the capture host out of recorded media and refresh apt before installs ([255a494](https://github.com/tstapler/stapler-squad/commit/255a494b2c7cf1d805c49ca21de007f4b5933230))
* **website:** match the Grimdark red-high to the app's error text ([04a0371](https://github.com/tstapler/stapler-squad/commit/04a037192c967c56b48bfb0e380e4a95bb08fd14))
* **website:** record only against a seeded demo server and delete only sessions a scene created ([0555886](https://github.com/tstapler/stapler-squad/commit/0555886a24e92826b14620cc83952578f58a162e))
* **website:** serve fixed rows to the Logs Viewer still ([5534d24](https://github.com/tstapler/stapler-squad/commit/5534d24180cf775d52186b38c39145d4e479b8ce))
* **website:** serve fixed rows to the Logs Viewer still and filter server-info with a query ([96c1cf0](https://github.com/tstapler/stapler-squad/commit/96c1cf0a1b72ebe17ffa3499e8c118faa782b3da))
* **website:** unblock the site deploy and capture only fictional host data ([635bb00](https://github.com/tstapler/stapler-squad/commit/635bb00d2ef52221936f1ad67fd189065a0448f3))
* **web:** stop F6 reaching the PTY and accept wrapped whole-selection URLs ([8ac6eca](https://github.com/tstapler/stapler-squad/commit/8ac6ecae99686f67e2d18486c4af19346067c901))
* **web:** terminal popover touch/keyboard behavior and whole-URL links ([e5ff644](https://github.com/tstapler/stapler-squad/commit/e5ff6448c0a39114685ad2dd19c277a981b1006b))
* **workflows:** scope a run error to its workflow's dialog ([7e9546f](https://github.com/tstapler/stapler-squad/commit/7e9546fca8162cee829c1e5e6ac2f71d834b4e1d))


### Performance Improvements

* **git:** discount injected hooks inside the fast dirty check ([6bf7f91](https://github.com/tstapler/stapler-squad/commit/6bf7f910a7ae5c8219c7067a8407293cc49c5793))


### Reverts

* move the Up Next loading and error state to its own pull request ([5fd8799](https://github.com/tstapler/stapler-squad/commit/5fd8799d2018b81f24abc001afae5f7274c9913c))

## [2.10.0](https://github.com/tstapler/stapler-squad/compare/v2.9.0...v2.10.0) (2026-11-25)


### Features

* **backlog:** add an attempted-but-target-not-met AC outcome (report_progress not_met) ([a505444](https://github.com/tstapler/stapler-squad/commit/a505444fcdabada553f2415133f7c91ac8c737ff))
* **backlog:** teach work and review prompts the not_met AC outcome ([c9584c3](https://github.com/tstapler/stapler-squad/commit/c9584c3b06f6b05a319b61311830a868da2d8979))
* **history:** enrich streamed search results per batch; configurable sync interval ([442c1a5](https://github.com/tstapler/stapler-squad/commit/442c1a5bd08f071439a02bd528dfd28f838cdd3b))
* **history:** send metadata-match batch before first sync on cold-start stream ([3940b37](https://github.com/tstapler/stapler-squad/commit/3940b37701b7298b2dcf41150ca3220f71ece58e))
* **history:** stream search results with cold-start preview and background index sync ([#1787](https://github.com/tstapler/stapler-squad/issues/1787)) ([fbaab23](https://github.com/tstapler/stapler-squad/commit/fbaab230175e54232021d2d1119841642631b319))
* **history:** streaming search RPC with background index sync ([#1780](https://github.com/tstapler/stapler-squad/issues/1780)) ([cec7900](https://github.com/tstapler/stapler-squad/commit/cec7900d9b3d6ca51faf772f87dc37befc14bce5))
* **history:** streaming search RPC, background index sync, history_search_streaming flag ([48846b7](https://github.com/tstapler/stapler-squad/commit/48846b7937a6ce9a7b7436cb46537ea33ab7e789))
* **history:** streaming search with background index sync ([a56cb58](https://github.com/tstapler/stapler-squad/commit/a56cb58699babce7a3d8fa7597b3a40d67ac72be))
* **mcp:** return a web UI link from create_session when STAPLER_SQUAD_PUBLIC_URL is set ([af4e142](https://github.com/tstapler/stapler-squad/commit/af4e142a1029b0065cef00f3235a5441c87c2676))
* **mcp:** return a web UI link from create_session when STAPLER_SQUAD_PUBLIC_URL is set ([d647145](https://github.com/tstapler/stapler-squad/commit/d6471452c8e56c6b4219d922dcafa9f8f5230284))
* **mcp:** return ui_url from create_session_for_pr and document STAPLER_SQUAD_PUBLIC_URL ([3e55f4b](https://github.com/tstapler/stapler-squad/commit/3e55f4b4431743fcfdca24b74746c0e9b473aeee))
* **mcp:** return ui_url from create_session_for_pr and document STAPLER_SQUAD_PUBLIC_URL ([6e3e682](https://github.com/tstapler/stapler-squad/commit/6e3e682e19cbe07607fdbd9088d51fc89dc47a97))
* **terminal:** touch drag scrolls on ghostty by replaying wheel events ([bbdc494](https://github.com/tstapler/stapler-squad/commit/bbdc4943c8376149b608706cf252feb9e0e5ffec))
* **web:** drag handle and drop highlight for pane reorder, touch reorder in mobile switcher ([43a9a3f](https://github.com/tstapler/stapler-squad/commit/43a9a3ffaa5bdceb9647c3ce52370e581dd11847))
* **web:** expandable long text in guidance requests ([#1792](https://github.com/tstapler/stapler-squad/issues/1792)) ([f0df25d](https://github.com/tstapler/stapler-squad/commit/f0df25d399136b2a901ad4e04feb2e470d1239fe))
* **web:** searchable pane switcher sheet on mobile, truncate long titles ([564b78c](https://github.com/tstapler/stapler-squad/commit/564b78c4f999f1208bcf5dee681d185892b8d7cd))
* **web:** session picker dialog to fill an empty pane ([0913b03](https://github.com/tstapler/stapler-squad/commit/0913b03d8a436f50826344c7df120113e538e8b8))


### Bug Fixes

* allow terminalstate in server/mcp import guard, hermetic hooks for server/adapters tests, drop time.Sleep from prmirror tests ([f8e7b53](https://github.com/tstapler/stapler-squad/commit/f8e7b53d9692404bc9ae8e5eff35b72bff890cb3))
* **backlog:** record an override-attached PR's head branch as ownership evidence (R4) ([c85bf53](https://github.com/tstapler/stapler-squad/commit/c85bf5307798e25d776bf15fe5e382baaf5874f0))
* **backlog:** recover a merged PR even when the work session is still live (R2) ([d3ab5aa](https://github.com/tstapler/stapler-squad/commit/d3ab5aad588850fb9a28692c2923185409eb83a9))
* **bazel:** block on full-graph analysis and sharpen the go_sources consumer guard ([4110a00](https://github.com/tstapler/stapler-squad/commit/4110a00b5a082c95f15ea6de3de7625117caf050))
* **bazel:** restore go_sources visibility for session/unfinished consumers and guard it ([da8dbad](https://github.com/tstapler/stapler-squad/commit/da8dbadbdc2ae84b6625b5877ecb3b137b1ac854))
* **bazel:** restore go_sources visibility for session/unfinished consumers and guard it ([0593632](https://github.com/tstapler/stapler-squad/commit/0593632289f1de339b78f82cf602a12b319fa18c))
* **build:** move darwin history-watcher test to importer, regenerate BUILD files ([8918599](https://github.com/tstapler/stapler-squad/commit/8918599752137dced115e1675b660310bd7ad805))
* check cancellation between boot-init steps; scope goroutine check to the test ([4a3fa2d](https://github.com/tstapler/stapler-squad/commit/4a3fa2d9eb2f15c96909b3e57d58116501343344))
* **ci:** pin Playwright-installing jobs to ubuntu-24.04 ([54ccb55](https://github.com/tstapler/stapler-squad/commit/54ccb55f36350d6537dc98eaf06be3eea545cb4e))
* **ci:** pin Playwright-installing jobs to ubuntu-24.04 ([ce28fdc](https://github.com/tstapler/stapler-squad/commit/ce28fdc9d9a6faa90e1d16e8c81ca0d4a7dbafde))
* classify StreamSearchClaudeHistory in sinkguard table and scanner map ([5441b44](https://github.com/tstapler/stapler-squad/commit/5441b448e697188fe0bf0ba1e14707cab7d8107a))
* compile the moved harness triage tests and vet every feature tag ([8517db3](https://github.com/tstapler/stapler-squad/commit/8517db3044168606b63c65a7f431688d98f30772))
* drop stale StreamSearchClaudeHistory registry file re-added by [#1787](https://github.com/tstapler/stapler-squad/issues/1787) ([fce2c35](https://github.com/tstapler/stapler-squad/commit/fce2c35208233f0475f6a23279d353c15c610788))
* drop stale StreamSearchClaudeHistory registry file re-added by [#1787](https://github.com/tstapler/stapler-squad/issues/1787) ([b708883](https://github.com/tstapler/stapler-squad/commit/b7088836a6f372a16332f5a1e57c3d452ed48562))
* **flags:** read the process registry lazily and pin constructor threading with tests ([08ebfea](https://github.com/tstapler/stapler-squad/commit/08ebfeaf54bb4cc9c755c54c174526d89c90c14b))
* **git/native:** close the prune race on a fresh worktree admin dir's first write ([ae7570d](https://github.com/tstapler/stapler-squad/commit/ae7570d83a4a8e6ea02e595fc923692fb16d71a9))
* **git/native:** close the prune race on a fresh worktree admin dir's first write ([80fe41e](https://github.com/tstapler/stapler-squad/commit/80fe41e7be09de6a1f047376f6ee67c29ba47b8c))
* give create_session rate limiting per-instance state so tests stay order-independent ([e59f1e6](https://github.com/tstapler/stapler-squad/commit/e59f1e6754e0f8ab5ffd8efab19f70031c9f7d07))
* give create_session rate limiting per-instance state so tests stay order-independent ([27ee776](https://github.com/tstapler/stapler-squad/commit/27ee776b732bfbb3a7648466775906fd2bc0c845))
* give session/unfinished tests the large timeout under Bazel ([826660d](https://github.com/tstapler/stapler-squad/commit/826660d15a10cebfffc16a7e47a9111c03191323))
* give session/unfinished tests the large timeout under Bazel ([83c56b4](https://github.com/tstapler/stapler-squad/commit/83c56b44b2a9da1150505c91e4c071f787d2933c))
* give StreamSearchClaudeHistory its own registry feature id ([5849190](https://github.com/tstapler/stapler-squad/commit/58491901b9853708bb2b15f5aad57ae1a7ba4889))
* **history:** address review findings — unary waits for first sync, reset warming/stream state ([8f42f9c](https://github.com/tstapler/stapler-squad/commit/8f42f9c821e296c612024a25ff303b56f3116aa3))
* **history:** don't replace loaded pages with a cold-start preview when appending ([bec0b05](https://github.com/tstapler/stapler-squad/commit/bec0b0582f6e3fff13200d6d3e594c25eae5c212))
* **history:** guard against double-starting the search sync loop ([19a1b4d](https://github.com/tstapler/stapler-squad/commit/19a1b4d9d26ef12356c89d521ebf801a1d59e861))
* **history:** join the search sync loop on shutdown; restore stream-search registry marker lost in merge ([a5261c9](https://github.com/tstapler/stapler-squad/commit/a5261c9ed6531f4a0d7c6ec0cb5146feaab0507f))
* **history:** skip cold-start metadata preview when request has filters or offset ([fd1f14c](https://github.com/tstapler/stapler-squad/commit/fd1f14ce54a75a28b8e2f6c858ea47f6bca3f9dc))
* let guardpaths_test see session/unfinished sources under Bazel ([8510959](https://github.com/tstapler/stapler-squad/commit/8510959b3689c2173683f9544dc01091a10911d7))
* let guardpaths_test see session/unfinished sources under Bazel ([8aa7f3d](https://github.com/tstapler/stapler-squad/commit/8aa7f3df1048b65de10820c010e252ac764f3326))
* **lint:** allow entgo.io/ent/dialect/sql in isolate_backlogstore; bound the tx atomicity test with a timeout ([158c9af](https://github.com/tstapler/stapler-squad/commit/158c9af8e263854aa68cac3d31787d78b01a2003))
* make PluginWatcher burst-collapse test deterministic ([bdb30d6](https://github.com/tstapler/stapler-squad/commit/bdb30d6c34cc9f31dbedfb15cfff9585be8d56d4))
* make PluginWatcher burst-collapse test deterministic with an injectable debounce timer ([8b52b26](https://github.com/tstapler/stapler-squad/commit/8b52b26594e46c49b0ec80eba4b8cb0eed4270b7))
* make the tymux concurrent-redraw consistency test deterministic ([fbab737](https://github.com/tstapler/stapler-squad/commit/fbab737e3e0a06eeff488da269afa41615180ec6))
* make the tymux concurrent-redraw consistency test deterministic ([7f65e9d](https://github.com/tstapler/stapler-squad/commit/7f65e9d485682fc67d847dc8f70ca692cee2c485))
* **mcp:** cover the existing-session ui_url path; tighten the dispatch how-to's access wording ([714f944](https://github.com/tstapler/stapler-squad/commit/714f944bbd022b95aba9d0f7cfcc2c3244f9874a))
* **mcp:** keep ui_url path prefix, reject userinfo, link still-creating sessions ([e2f068c](https://github.com/tstapler/stapler-squad/commit/e2f068c0e9074c04e1a70eabb43ab7afdf73c7a1))
* **mcp:** treat a base URL with a port but no hostname as unconfigured ([f3be2f2](https://github.com/tstapler/stapler-squad/commit/f3be2f2943787adb9170bcc6ab559e3dd225afce))
* repin delivery guards, leak matcher, nogo seed and explicit driver registration for session/driver ([047ce13](https://github.com/tstapler/stapler-squad/commit/047ce134ad0fa1066e8488cd269f955f836b3499))
* restore main CI after [#1780](https://github.com/tstapler/stapler-squad/issues/1780) (Sleep in test, RPC classification, scanner map) ([0ac2cd1](https://github.com/tstapler/stapler-squad/commit/0ac2cd1fef17ef0381b7094049526fa15930f4bc))
* revive the stale harness-tagged triage tests ([eb4638f](https://github.com/tstapler/stapler-squad/commit/eb4638fc74b7573ae439b9c71b5863b980b8e43b))
* revive the stale harness-tagged triage tests and vet every feature tag ([d77c9cf](https://github.com/tstapler/stapler-squad/commit/d77c9cf64cf64afbc9970d55d54bf5504ddea54a))
* scandata -fix derives aggregator visibility and covers session leaves ([f043629](https://github.com/tstapler/stapler-squad/commit/f043629dee05a3d3b6c73050b0c04cc4634b20ec))
* scandata -fix derives aggregator visibility and covers session leaves ([a3d77c5](https://github.com/tstapler/stapler-squad/commit/a3d77c529d47995cdc9f79fc3adfb35f6fdfd1ab))
* scandata detects present labels in any shape and reports/removes stale ones ([87f4c37](https://github.com/tstapler/stapler-squad/commit/87f4c379b317c2ec3364666ba41b692166629220))
* **scoping:** parse --flag=value and reject unknown flags and stray arguments ([ab0b0e8](https://github.com/tstapler/stapler-squad/commit/ab0b0e85b3286fb19a7db0b0f81e5b68af0eaf81))
* **scoping:** parse --flag=value and reject unknown flags and stray arguments ([e352806](https://github.com/tstapler/stapler-squad/commit/e35280679ea3f863da907c0f7d3a2b8de735748a))
* **search:** make IncrementalSync context-aware so shutdown can interrupt the background sync ([cfba2da](https://github.com/tstapler/stapler-squad/commit/cfba2da98a25905e418f0e0390de7592625c037c))
* **search:** publish sync-loop done channel atomically so WaitSyncLoop cannot race Start ([1a6e186](https://github.com/tstapler/stapler-squad/commit/1a6e1869a0fba55758677529a5fc055744ab1a79))
* **search:** refresh totals on cancelled sync, treat cancelled rebuild as unsynced, close WaitSyncLoop race; add tests ([6ccb7e7](https://github.com/tstapler/stapler-squad/commit/6ccb7e7eee43b9c1eb337612193026217aeb1eba))
* shut down Bazel before setup-bazel saves the disk cache ([dcce94d](https://github.com/tstapler/stapler-squad/commit/dcce94d3113e76749770284ac60a1fa4f018e0b7))
* shut down Bazel before setup-bazel saves the disk cache ([aaaf99d](https://github.com/tstapler/stapler-squad/commit/aaaf99dc8960a333c24362d073ed72220e78cb21))
* stop background writers outliving TempDir in server tests ([bed5880](https://github.com/tstapler/stapler-squad/commit/bed5880bc1f7cd080a69e37cbccfcb975c7df73c))
* stop background writers outliving TempDir in server tests ([10cfc57](https://github.com/tstapler/stapler-squad/commit/10cfc573195fa9d268ddcb88edac3b378c2a8167))
* stop check-test-tags flagging a package named like a test tag ([cc190b4](https://github.com/tstapler/stapler-squad/commit/cc190b4e08992fb0357a4d6381eb011d28929ca3))
* **terminal:** restore touch link menu and long-press selection on ghostty ([b21e70a](https://github.com/tstapler/stapler-squad/commit/b21e70a826442661e693b485423848d29d104fbe))
* **test:** BacklogItem SetStatus guard scans leaf packages, not only session/ ([cc02d1a](https://github.com/tstapler/stapler-squad/commit/cc02d1ab9ac2d46102bf57a40ab24c74e75c14e3))
* **test:** decide streamhub activity sink outcome before publishing the hint ([2256b9d](https://github.com/tstapler/stapler-squad/commit/2256b9d8cea8dbb53b43edc089e801636a2324d6))
* **test:** deflake TestHub_should_RetryTheFinalNormal_When_ItFailsAtTeardown ([316509e](https://github.com/tstapler/stapler-squad/commit/316509e77f94ad5395c0f7c9f2275f4b7f3658ed))
* **test:** ignore lumberjack mill goroutine in PR maintenance goleak checks ([2485472](https://github.com/tstapler/stapler-squad/commit/2485472e111000ea9b72f049efc95a68d37bf277))
* **test:** ignore lumberjack mill goroutine in PR maintenance goleak checks ([f2b850b](https://github.com/tstapler/stapler-squad/commit/f2b850bed3e11be54afa59909c4d75cf88fae0af))
* **test:** scan all packages for BacklogItem SetStatus bypass, not only session/ ([85d524b](https://github.com/tstapler/stapler-squad/commit/85d524b4c64df83f32b85f785d91f849e025b141))
* **test:** start lumberjack mill in InitializeForTests so goleak baselines include it ([5af6fa0](https://github.com/tstapler/stapler-squad/commit/5af6fa01a791834fa6764bd4462c8eea1a98d135))
* **test:** start lumberjack mill in InitializeForTests so goleak baselines include it ([404f27d](https://github.com/tstapler/stapler-squad/commit/404f27d866c689640281df7d8af86cfc86d641d2))
* tighten check-test-tags exclusion to single string assignments ([5b43bc3](https://github.com/tstapler/stapler-squad/commit/5b43bc31580c32ff38b16cfcac56c1d6135cd92f))
* **tymux:** never create a bare-shell session when restore races ahead of Start ([bbac98f](https://github.com/tstapler/stapler-squad/commit/bbac98f3e1ac27a3345d7c15bc2afa14dd75700e))
* wait for every redraw caller to join the in-flight capture before releasing it ([6e379e4](https://github.com/tstapler/stapler-squad/commit/6e379e4413322026c9a5e8d557966b58a45aef32))
* **web:** free-form answers and wrapping for guidance requests ([287e839](https://github.com/tstapler/stapler-squad/commit/287e83910ed3b1d61d0055d2b90786e80a1f82ff))
* **web:** give pane drag handle role=img so aria-label is allowed (axe aria-prohibited-attr) ([57bed30](https://github.com/tstapler/stapler-squad/commit/57bed30b2d889fc98696a0975a4e4f8d96121273))
* **web:** use onPrimaryFill for empty-pane button text (axe color-contrast on pink/indigo themes) ([6be8ac2](https://github.com/tstapler/stapler-squad/commit/6be8ac28641d64cef468d3fa42121dba1f5e9ad4))
* **workflows:** reap stuck workflow sessions and add unattended mode to worktree cleanup ([#1705](https://github.com/tstapler/stapler-squad/issues/1705)) ([9f44354](https://github.com/tstapler/stapler-squad/commit/9f4435467adce965ddb0a490478826868dd70d63))

## [2.9.0](https://github.com/tstapler/stapler-squad/compare/v2.8.0...v2.9.0) (2026-11-02)


### Features

* **db:** per-use-case SQLite registry (session/dbpool) with WAL enforcement (ADR-036 PR 1) ([865b28a](https://github.com/tstapler/stapler-squad/commit/865b28a5fb3987b34d30f9b26e17c4007f505873))
* **matview:** event-fed materialized view package (ADR-034 step 3, PR 1/5) ([#1312](https://github.com/tstapler/stapler-squad/issues/1312)) ([7e040c9](https://github.com/tstapler/stapler-squad/commit/7e040c96b7ccbf9bb1211d901971efb636378a94))
* **observability:** database dashboard and per-call-site DB metrics ([#1296](https://github.com/tstapler/stapler-squad/issues/1296)) ([606a1a5](https://github.com/tstapler/stapler-squad/commit/606a1a5449afc0ac6bf06105490f0ebb3ae03fb8))
* **observability:** Go runtime panel, per-request DB statement budget, long-tail latency buckets ([36bcdeb](https://github.com/tstapler/stapler-squad/commit/36bcdebfd9841f7e0c60a0c3c26aa5592230750b))
* **observability:** listener, fd, stream-age and client-abort metrics ([#1304](https://github.com/tstapler/stapler-squad/issues/1304)) ([65edf2b](https://github.com/tstapler/stapler-squad/commit/65edf2bb47e1bb31486213efe4ffaa1e95fc6ec7))
* **observability:** terminal stream creation stage metrics, spans and dashboard ([#1297](https://github.com/tstapler/stapler-squad/issues/1297)) ([f22790b](https://github.com/tstapler/stapler-squad/commit/f22790bc6c47603dbfdc11a97292aac631458bd6))
* **pane:** add Temporary modal option to mobile session picker ([#1336](https://github.com/tstapler/stapler-squad/issues/1336)) ([af8a951](https://github.com/tstapler/stapler-squad/commit/af8a9519be530b5ed5a659ab1edf19018d1cc1a3))
* **profiling:** show lock contention in pprof flamegraphs and serve per-interval profiles ([#1286](https://github.com/tstapler/stapler-squad/issues/1286)) ([8b54cf3](https://github.com/tstapler/stapler-squad/commit/8b54cf3fa5fcf0f5a942b8132f4571c655a7cb00))
* **tcc:** classify TCC-protected paths (no behavior change) ([#1381](https://github.com/tstapler/stapler-squad/issues/1381)) ([382efca](https://github.com/tstapler/stapler-squad/commit/382efca5d084b04c765cd90df1e7816c01f883d9))
* **tcc:** explain protected-root enrichment before app consent ([#1391](https://github.com/tstapler/stapler-squad/issues/1391)) ([d6ea4e5](https://github.com/tstapler/stapler-squad/commit/d6ea4e5eaecc4c01dc35785a927529d8fbd4413a))
* **telemetry:** export Go mutex wait time and add a mutex panel to the pprof dashboard ([#1290](https://github.com/tstapler/stapler-squad/issues/1290)) ([db1cdc7](https://github.com/tstapler/stapler-squad/commit/db1cdc7c0e838a3a97106579c364fadb96fb2dd5))
* **terminal:** client terminal socket pool behind terminal_ws_pool (ADR-033, client) ([#1302](https://github.com/tstapler/stapler-squad/issues/1302)) ([f305e57](https://github.com/tstapler/stapler-squad/commit/f305e57ffc706ebb4da054743866ebef30e7ab49))
* **terminal:** multiplexed terminal WebSocket endpoint (ADR-033, server) ([#1285](https://github.com/tstapler/stapler-squad/issues/1285)) ([9849df8](https://github.com/tstapler/stapler-squad/commit/9849df8df5b510126687ede4d79a1257e9980770))
* **terminal:** opt-in ghostty-web renderer behind ghostty_renderer flag, with VT conformance suite and runbook ([#1365](https://github.com/tstapler/stapler-squad/issues/1365)) ([ac97589](https://github.com/tstapler/stapler-squad/commit/ac9758981b5abaf661b4ee6241099c2a7547a50a))
* **web-app:** open Jump to Session in a full-screen modal on mobile ([#1366](https://github.com/tstapler/stapler-squad/issues/1366)) ([33f46bb](https://github.com/tstapler/stapler-squad/commit/33f46bb21eb78f346da65f4f98bbbfdf891acc9f))
* **website:** WH40K theme, logo favicon, and clips recorded in the deploy ([#1298](https://github.com/tstapler/stapler-squad/issues/1298)) ([1c8b1ea](https://github.com/tstapler/stapler-squad/commit/1c8b1ea57ed094c18e008909701ccbdc371e5b7d))


### Bug Fixes

* **backlog:** key the terminal-sweep settled cache on item session count ([c251510](https://github.com/tstapler/stapler-squad/commit/c2515108bc9427d64b58fd96542f9f3ef2f27912))
* **ci:** drop the duplicate defaults key that made build.yml invalid on main ([#1397](https://github.com/tstapler/stapler-squad/issues/1397)) ([8372a60](https://github.com/tstapler/stapler-squad/commit/8372a604fbb60a468a763e5b75882485a9b20b0b))
* **ci:** prebuild e2e seed tools so Playwright-image shards need no Go ([#1345](https://github.com/tstapler/stapler-squad/issues/1345)) ([5a9c670](https://github.com/tstapler/stapler-squad/commit/5a9c670406fa906db9819d523431bc2473a35655))
* **ci:** remove duplicate Bun e2e shell defaults ([#1395](https://github.com/tstapler/stapler-squad/issues/1395)) ([bcc89ef](https://github.com/tstapler/stapler-squad/commit/bcc89efeeaa3f5f7fad6aa775529ec9eef4b4f0c))
* **ci:** restore a single bash default on e2e-bun so the comparator's pipefail works ([#1400](https://github.com/tstapler/stapler-squad/issues/1400)) ([f315d45](https://github.com/tstapler/stapler-squad/commit/f315d4534556829a38b0a91d120ef359aea709b7))
* **ci:** run e2e-bun steps under bash so the comparator's pipefail works in the container ([#1389](https://github.com/tstapler/stapler-squad/issues/1389)) ([3c92824](https://github.com/tstapler/stapler-squad/commit/3c92824f5e2f9bbfd0b22946a948d2d67c784413))
* **ci:** use Bash for Bun e2e container run steps ([#1390](https://github.com/tstapler/stapler-squad/issues/1390)) ([b3ccc6c](https://github.com/tstapler/stapler-squad/commit/b3ccc6c9585b3a31a5efc3834d2831475064cf2e))
* **e2e:** baseline-flaky specs failing on Next too are shared failures, not Bun-only ([#1377](https://github.com/tstapler/stapler-squad/issues/1377)) ([5de9cf4](https://github.com/tstapler/stapler-squad/commit/5de9cf47346c02cfa0176ac02d65a063850f8302))
* **e2e:** Bun baseline gate counts hard failures once per serial cascade, allows login-static-assets skip ([#1374](https://github.com/tstapler/stapler-squad/issues/1374)) ([eb05deb](https://github.com/tstapler/stapler-squad/commit/eb05deb5695c0a25ab1b6de0e07f499d6a29161d))
* **e2e:** fix three stale specs and stop counting test.fail() known gaps as Bun failures ([#1393](https://github.com/tstapler/stapler-squad/issues/1393)) ([a4980bf](https://github.com/tstapler/stapler-squad/commit/a4980bfae74b59cc25c6c0b040b6b3c70f73e4df))
* **e2e:** stop specs from publishing their own duplicate toasts and clicking a clipped tray card ([#1399](https://github.com/tstapler/stapler-squad/issues/1399)) ([f03ecd9](https://github.com/tstapler/stapler-squad/commit/f03ecd91c6761adabb9f82e650c55046f7b998d2))
* **git:** don't prune an in-flight worktree add's admin dir ([#1322](https://github.com/tstapler/stapler-squad/issues/1322)) ([b63a3fc](https://github.com/tstapler/stapler-squad/commit/b63a3fc5252d66eb3106d8f8ff6a767ba7139787))
* **git:** don't treat an in-flight worktree add's admin dir as prunable ([6003e30](https://github.com/tstapler/stapler-squad/commit/6003e302dd7b67eeae4be262b6d80407b47a9133))
* **git:** memoize the direct git binary per PATH instead of once per process ([b4b847a](https://github.com/tstapler/stapler-squad/commit/b4b847a92d727b3a1c5e97c200882eddbfa91635))
* **git:** resolve the direct git by walking PATH like the wrapper; test the local/network wiring ([3f9a62f](https://github.com/tstapler/stapler-squad/commit/3f9a62fe4da0b6dd56d0691ea5c04080b9750298))
* **git:** treat a future admin-dir mtime as stale; correct the git-parity comment ([4258f28](https://github.com/tstapler/stapler-squad/commit/4258f28d869bcb3bef31fed193f4f65afe12b427))
* **lint:** clear ineffassign, nilnil and prealloc findings on main ([#1340](https://github.com/tstapler/stapler-squad/issues/1340)) ([063af64](https://github.com/tstapler/stapler-squad/commit/063af64001d3b7878e09ac9db5f69be266e15bb3))
* **review:** canonical-UUID key note, recover in background refresh, race-free test gate ([e7316ee](https://github.com/tstapler/stapler-squad/commit/e7316eee9b575cc79cf282c5aa4a2ece47391c2c))
* **server:** build the windows binary: split pid-liveness and rlimit probes by OS ([#1352](https://github.com/tstapler/stapler-squad/issues/1352)) ([3e1c3f5](https://github.com/tstapler/stapler-squad/commit/3e1c3f56bde335f49ec5fd04d4cf3be5842eaf17))
* **session:** account for the capture cache TTL in the pane-activity gate; renumber ADR to 037 ([8df4810](https://github.com/tstapler/stapler-squad/commit/8df48108b0656101f7e51dfbb1a50276261c3035))
* **session:** attach write PTY on resume; confirm submit via private pane snapshot ([#1338](https://github.com/tstapler/stapler-squad/issues/1338)) ([d225104](https://github.com/tstapler/stapler-squad/commit/d22510454c77d119dd465e1af97b730d3884eb1f)), closes [#1225](https://github.com/tstapler/stapler-squad/issues/1225)
* **session:** keep tymux daemon identity and backend pin across restore, kill, and save ([#1370](https://github.com/tstapler/stapler-squad/issues/1370)) ([051f61a](https://github.com/tstapler/stapler-squad/commit/051f61af620e38461d15c0d997fabd8490a199be))
* **session:** log a persistent PTY wait error once per stream; tighten poll test ([ba5c185](https://github.com/tstapler/stapler-squad/commit/ba5c1851c4e2a94b15758d62929fe61d824dfb53))
* **session:** make the PTY response stream cancellable when deadlines are unsupported ([2f45225](https://github.com/tstapler/stapler-squad/commit/2f4522522e4dc2854f62e9a4c16a5a43f5d9dd3a))
* **session:** migrate UpdatePRStatus/ToInstanceData to sendSyncValue; harden the capture gate ([7a02434](https://github.com/tstapler/stapler-squad/commit/7a02434ecbb9319f5a6079df852a59a82baaa1c5))
* **session:** move worktree probing off the load path into a post-start enricher ([#1380](https://github.com/tstapler/stapler-squad/issues/1380)) ([76bcc72](https://github.com/tstapler/stapler-squad/commit/76bcc721741832cd571eff599ce69ba3a7e1f367))
* **session:** register driver_pane_activity_gate default via config constant and add its config-surface proof ([f6c843a](https://github.com/tstapler/stapler-squad/commit/f6c843a71caa9a0433e366b86ea80dfb414dba76))
* **session:** stop actor sync helpers sharing result variables with a running command ([d86c8ae](https://github.com/tstapler/stapler-squad/commit/d86c8ae2fd2062daf82f410b20284b852193b2e7))
* **session:** stop actor sync helpers sharing result variables with a running command ([#1321](https://github.com/tstapler/stapler-squad/issues/1321)) ([72e3f76](https://github.com/tstapler/stapler-squad/commit/72e3f76dab29f90d76e915e0970f2314c3d4d96f))
* **session:** stop the history watcher opening an fd per subagent transcript ([e922bea](https://github.com/tstapler/stapler-squad/commit/e922bead4551d15fe5e42e84d6188ad292f17ad4))
* **session:** stop the history watcher opening an fd per subagent transcript ([#1311](https://github.com/tstapler/stapler-squad/issues/1311)) ([7169c44](https://github.com/tstapler/stapler-squad/commit/7169c44dd7e87032710860ef1c60d022ef2135a9))
* **session:** treat a DEAD tymux pane as exited, not alive ([#1335](https://github.com/tstapler/stapler-squad/issues/1335)) ([74936bd](https://github.com/tstapler/stapler-squad/commit/74936bdbc8a730f6acb334be7f44968a11c6b03d))
* **session:** treat EBADF from the PTY wait as closed; make shutdown tests Linux-aware ([3504bc9](https://github.com/tstapler/stapler-squad/commit/3504bc9b55c4c7a12369cb66968221a0f22daaa1))
* **session:** widen the pane-activity gate margin for capture latency; bypass the gate for blocked instances ([477e8c0](https://github.com/tstapler/stapler-squad/commit/477e8c0a7542f9c5e05b5856d255d87241218568))
* **streamhub:** evict stalled first-paint replay, paint blank on failed capture, inject a hub clock ([#1280](https://github.com/tstapler/stapler-squad/issues/1280)) ([2dab48a](https://github.com/tstapler/stapler-squad/commit/2dab48a5843a7050baa4b42c403e15fc1768733a))
* **stream:** never fall back to tmux capture for tymux sessions; end stream when the session is gone ([#1369](https://github.com/tstapler/stapler-squad/issues/1369)) ([1c9839e](https://github.com/tstapler/stapler-squad/commit/1c9839e04f3dae242409be9b6cf9d5e0f256d485))
* **stream:** test end-on-gone wiring, honour close and replaced panes on redial, pin legacy backend to tmux ([#1375](https://github.com/tstapler/stapler-squad/issues/1375)) ([6cb15eb](https://github.com/tstapler/stapler-squad/commit/6cb15ebc7db577386c54b7add33358c3c843c600))
* **terminal:** cap the clean-server-end reconnect streak ([73ca12b](https://github.com/tstapler/stapler-squad/commit/73ca12bdda518560ee0ec1e6c27fc2420af2b977))
* **terminal:** don't flag shell exits or already-reported errors as a server close ([0a7615b](https://github.com/tstapler/stapler-squad/commit/0a7615bdf471ecfe1fd2ffabf63beb6c5928d7dd))
* **terminal:** don't wait for startup on a session that isn't starting ([1004965](https://github.com/tstapler/stapler-squad/commit/1004965d2af3b8fd5b948320ed96b390617ce059))
* **terminal:** don't wait for startup on a session that isn't starting ([#1301](https://github.com/tstapler/stapler-squad/issues/1301)) ([6e6d5ce](https://github.com/tstapler/stapler-squad/commit/6e6d5cee2097c88f149faff91c6184ca81e8f171))
* **terminal:** keep the startup wait and self-heal for Active instances ([b6b10c1](https://github.com/tstapler/stapler-squad/commit/b6b10c107bbffd7f89e5d5968bdc841dc3d3f52a))
* **terminal:** mux flushes a closing stream's tail, server pings idle sockets, connecting close raises error (ADR-033 review) ([#1318](https://github.com/tstapler/stapler-squad/issues/1318)) ([2c345a6](https://github.com/tstapler/stapler-squad/commit/2c345a6c1480d1b5804a35ca3b72436f16ffe0de))
* **terminal:** treat a server-ended stream as a lost connection for reconnect ([b041a15](https://github.com/tstapler/stapler-squad/commit/b041a15885869aac31d4b9b0deb7c3ba8e80b3b4))
* **terminal:** treat a server-ended stream as a lost connection for reconnect ([#1303](https://github.com/tstapler/stapler-squad/issues/1303)) ([bd44b79](https://github.com/tstapler/stapler-squad/commit/bd44b790e39a368d27a54f4a7114be284c09aa1d))
* **terminal:** treat transport-initiated close as a clean stream close ([#1281](https://github.com/tstapler/stapler-squad/issues/1281)) ([ab1296a](https://github.com/tstapler/stapler-squad/commit/ab1296ad777c7f6c3f5df0dc413448e676df5288))
* **test:** apply jest testTimeout globally; it was ignored inside projects[] ([#1386](https://github.com/tstapler/stapler-squad/issues/1386)) ([b6ec045](https://github.com/tstapler/stapler-squad/commit/b6ec045aa1fb10e95b5a35f7972f8b5278770a22))
* **test:** make TestGetPR count only requests to its expected path ([#1347](https://github.com/tstapler/stapler-squad/issues/1347)) ([95a3b09](https://github.com/tstapler/stapler-squad/commit/95a3b09dd4f75ed4b2d61df25e9ee0fa3aedcdbe))
* **test:** stop e2e seed sessions going stale mid-run and toasting over specs ([#1392](https://github.com/tstapler/stapler-squad/issues/1392)) ([fbf8435](https://github.com/tstapler/stapler-squad/commit/fbf84357ceec3dea229a4a8a3b6ee4d33e957e2c))
* **test:** wait for popstate instead of a fixed sleep in impl.router history tests ([#1396](https://github.com/tstapler/stapler-squad/issues/1396)) ([7bed256](https://github.com/tstapler/stapler-squad/commit/7bed2561dcafc53e03544d1fb45cb3882f0753a2))
* **tmux:** don't double-end the v2 span on the stale-reader path ([93fdcc2](https://github.com/tstapler/stapler-squad/commit/93fdcc2d8df14c01bb75a8db3005061e6fe515db))
* **tmux:** keep context errors classifiable in raw pane capture ([#1282](https://github.com/tstapler/stapler-squad/issues/1282)) ([f52e50b](https://github.com/tstapler/stapler-squad/commit/f52e50b1c804722c50a6d50ef4310a31d4e915df))
* **tmux:** keep the newest window activity per session ([d4e5c5c](https://github.com/tstapler/stapler-squad/commit/d4e5c5c07876df32a3b34950624e44afa9bdf77c))
* **tmux:** never double-close a stale control-mode generation's doneCh ([b22d9b8](https://github.com/tstapler/stapler-squad/commit/b22d9b8b4a28d8f3730f45f64c85bf8d3aee0680))
* **tmux:** never double-close a stale control-mode generation's doneCh ([#1328](https://github.com/tstapler/stapler-squad/issues/1328)) ([2d0a764](https://github.com/tstapler/stapler-squad/commit/2d0a7644844bbfc4715653d359d1dc894ca36b07))
* **tmux:** read #{window_activity} so the review poller can skip unchanged panes ([9fa5570](https://github.com/tstapler/stapler-squad/commit/9fa55700da477f8eaeab8c71ea5bfe4fdb2f8b69))
* **tmux:** read #{window_activity} so the review poller can skip unchanged panes ([#1331](https://github.com/tstapler/stapler-squad/issues/1331)) ([074033c](https://github.com/tstapler/stapler-squad/commit/074033c3f5aac853cfcdcde77410685bc7af5d77))
* **tmux:** stale control-mode reader must not clobber the newer generation ([c31ade9](https://github.com/tstapler/stapler-squad/commit/c31ade948e28ddb8009a729f492a23e0752ac6c8))
* **tmux:** stop issuing refresh-client -t &lt;session&gt;, which tmux always rejects ([2c72227](https://github.com/tstapler/stapler-squad/commit/2c7222792f59e4e5dc869eb8f223485218a2dbc8))
* **tmux:** stop issuing refresh-client -t &lt;session&gt;, which tmux always rejects ([#1332](https://github.com/tstapler/stapler-squad/issues/1332)) ([6e82114](https://github.com/tstapler/stapler-squad/commit/6e821140a309653b0bd7912e9202a5706e37f3db))
* **tymux:** clear restart-pending wherever liveness is reset; close mutant gaps ([#1376](https://github.com/tstapler/stapler-squad/issues/1376)) ([858d219](https://github.com/tstapler/stapler-squad/commit/858d219b0906e955bcc14fa77c43fa9bae881a93))
* **tymux:** let a terminal, never-started session be restarted/migrated; stop boot Start killing its live pane ([0bd8f93](https://github.com/tstapler/stapler-squad/commit/0bd8f939a0dc6d66fec76f6b1015759ce098b6f7))
* **tymux:** only restore terminal status if restart left it in Creating ([3170e12](https://github.com/tstapler/stapler-squad/commit/3170e1214bf50be4b6dbdef55e7f99042b55289e))
* **tymux:** release i.mu before syncing the label, keep prior labels, label-only live match ([#1388](https://github.com/tstapler/stapler-squad/issues/1388)) ([c65f3b6](https://github.com/tstapler/stapler-squad/commit/c65f3b60c35cf4312a5a4c0913fa8c2ce0e478ec))
* **tymux:** restore status on failed restart, recreate missing worktree, exclude Stopped ([34373a1](https://github.com/tstapler/stapler-squad/commit/34373a1436e9858086f860d95eae639b27c818c8))
* **tymux:** treat BACKOFF/RESTARTING panes as alive; clear driverRunning on last driver exit ([#1368](https://github.com/tstapler/stapler-squad/issues/1368)) ([847b620](https://github.com/tstapler/stapler-squad/commit/847b62036b38b21f9b4effdcc7d5299d47d2abff))
* **tymux:** unique daemon session per Instance; stop not_found reconnect storm ([#1339](https://github.com/tstapler/stapler-squad/issues/1339)) ([e539aff](https://github.com/tstapler/stapler-squad/commit/e539aff9652f77890de630b20194c231e5c2bb2b))
* **unfinished:** make repoCache size accounting exactly-once (negative repo_cache_current_size) ([#1348](https://github.com/tstapler/stapler-squad/issues/1348)) ([4b2ae7b](https://github.com/tstapler/stapler-squad/commit/4b2ae7b7e9b593f0d11eb8e2e766ebf076032fe6))
* **vcs:** a flight cancelled while queued must not take a freed slot ([#1275](https://github.com/tstapler/stapler-squad/issues/1275)) ([5a751d3](https://github.com/tstapler/stapler-squad/commit/5a751d351b4017cbd3f9a194109a1cef02991cf2))
* **web-app:** fix contrast on trigger badges and label the backlog source-type select ([#1383](https://github.com/tstapler/stapler-squad/issues/1383)) ([9ea0670](https://github.com/tstapler/stapler-squad/commit/9ea06702de6431eefc7c9b060851e7d18f2a6e97))
* **web-app:** provide the shared backlog watch stream on the Bun router ([#1378](https://github.com/tstapler/stapler-squad/issues/1378)) ([f37d04b](https://github.com/tstapler/stapler-squad/commit/f37d04bdfef4c30ac0b6ba0dbb391c6d789ca076))
* **web:** aggregate routine HTTP-route counts instead of one event per call ([a2380fe](https://github.com/tstapler/stapler-squad/commit/a2380fe082989a70d0555c0a5b57d7135524bfa9))
* **web:** do not let the routine-count timer hold a process open ([bd61e1a](https://github.com/tstapler/stapler-squad/commit/bd61e1ab52082272c06d2204f55cace82d7ccc84))
* **web:** keep the poll jitter to the first start; answer superseded trailing refresh; epoch for slot releases ([3c0546d](https://github.com/tstapler/stapler-squad/commit/3c0546debadf89ed5b8eb4b9e3d07e1f6b0ccb9f))
* **website:** card-aware 404 fallback e2e + noscript clip fallback ([#1371](https://github.com/tstapler/stapler-squad/issues/1371)) ([f1dfb36](https://github.com/tstapler/stapler-squad/commit/f1dfb36921be85b3731048a2c9dbaaec3e9617b9))
* **website:** lazy-load clip posters so the deploy's Lighthouse mobile run passes ([#1367](https://github.com/tstapler/stapler-squad/issues/1367)) ([ca693e8](https://github.com/tstapler/stapler-squad/commit/ca693e859ee9ad21dfc86fe994c073c0f0f1cddb))
* **website:** reap demo server before cleanup so a rm race can't fail record-clips ([#1373](https://github.com/tstapler/stapler-squad/issues/1373)) ([cce7646](https://github.com/tstapler/stapler-squad/commit/cce7646afc4f0ed9332c0be0e0a2f2ba207f0c00))
* **website:** unblock the Pages deploy and gate it on PRs ([#1278](https://github.com/tstapler/stapler-squad/issues/1278)) ([a1aab43](https://github.com/tstapler/stapler-squad/commit/a1aab43a01b03db8123a22ad4dae139b5928c06d))
* **web:** stable per-hook poll phase; test freshness flag through supersede ([2af90a5](https://github.com/tstapler/stapler-squad/commit/2af90a5be20764cf5009e56b6ff5661567654e12))


### Performance Improvements

* **analytics:** drop 5 redundant escape_events indexes and strip monotonic suffix from wall_time ([#1272](https://github.com/tstapler/stapler-squad/issues/1272)) ([fca47cd](https://github.com/tstapler/stapler-squad/commit/fca47cd485f60f9fdcac5c623cd760e85ee694f4))
* **analytics:** evict escape events with slack and chunks, group retention count, label bulk insert ([#1346](https://github.com/tstapler/stapler-squad/issues/1346)) ([9222f22](https://github.com/tstapler/stapler-squad/commit/9222f2294a442aedd947323339fee96653267ffb))
* **analytics:** record a POST /api/analytics batch in one transaction ([81ecb39](https://github.com/tstapler/stapler-squad/commit/81ecb39e6f26f5afa569f79ad6483084871870fc))
* **backlog:** batch stuck-report reads; add db.queries_per_request and Go runtime metrics ([#1292](https://github.com/tstapler/stapler-squad/issues/1292)) ([3b4d773](https://github.com/tstapler/stapler-squad/commit/3b4d773388d9a2f5515519b6f45ada2c05b713af))
* **backlog:** batch the stuck report's item-session reads and keep GitHub off its path ([b5c3b83](https://github.com/tstapler/stapler-squad/commit/b5c3b83b5cb3759fe5109364115834569d3916a0))
* **backlog:** skip already-processed terminal items in the 60s safety-net sweeps ([cd86de7](https://github.com/tstapler/stapler-squad/commit/cd86de7a63409cd723b070e0fa7a292c16cbaa62))
* **db:** cut writer and ent-read demand (persist sections, guidance cache, batched lookups) ([#1344](https://github.com/tstapler/stapler-squad/issues/1344)) ([3171f10](https://github.com/tstapler/stapler-squad/commit/3171f1065eed2ebaf91724b313e2f7d96e62476a))
* **db:** index item_sessions by backlog item; drop 4 unused classification_analytics indexes ([#1284](https://github.com/tstapler/stapler-squad/issues/1284)) ([35c9687](https://github.com/tstapler/stapler-squad/commit/35c9687b76b2bd187dbb697f9f90969c657a5fc5))
* **db:** move escape_events into its own SQLite database ([#1353](https://github.com/tstapler/stapler-squad/issues/1353)) ([6d699f8](https://github.com/tstapler/stapler-squad/commit/6d699f80c7e24ee23b7ba448ea36a467cd227989))
* **db:** run the ent write and read pools with synchronous=NORMAL ([#1289](https://github.com/tstapler/stapler-squad/issues/1289)) ([056731b](https://github.com/tstapler/stapler-squad/commit/056731bd1325c73f23f219436333cde9ff12aff5))
* **git:** run local git subcommands on the real binary, not the ssh-fallback wrapper ([4fafc49](https://github.com/tstapler/stapler-squad/commit/4fafc49db17dea56c0e37907c5b2eee231e6f558))
* **notifications:** serve List/GetUnreadCount from a published snapshot, not the store lock ([7ccaf4f](https://github.com/tstapler/stapler-squad/commit/7ccaf4ffd9c1061cbc8b9f5cd5d38ffec9b529e0))
* **notifications:** serve List/GetUnreadCount from a published snapshot, not the store lock ([#1306](https://github.com/tstapler/stapler-squad/issues/1306)) ([98eab83](https://github.com/tstapler/stapler-squad/commit/98eab83dbcd26f740f303c2404eca026519e2897))
* **server:** stop polled handlers from re-scanning the DB per call ([#1291](https://github.com/tstapler/stapler-squad/issues/1291)) ([98e62b2](https://github.com/tstapler/stapler-squad/commit/98e62b26163ae480c4c985cd3b4a1f4a50f81e98))
* **session:** resumable, coalescing, paced startup transcript backfill ([#1334](https://github.com/tstapler/stapler-squad/issues/1334)) ([385ff90](https://github.com/tstapler/stapler-squad/commit/385ff9000e6c9045af2c47af34c231a0d1609d1d))
* **session:** skip the session driver's per-tick capture-pane while the pane is unchanged ([a54671a](https://github.com/tstapler/stapler-squad/commit/a54671a21d2dd9d46d4dab5a53607055aa163684))
* **session:** stop holding one global lock across HistoryLinker detection I/O ([#1287](https://github.com/tstapler/stapler-squad/issues/1287)) ([94ac238](https://github.com/tstapler/stapler-squad/commit/94ac238494a70c4b0bdf1dd1f220e4addf14a4dd))
* **tmux:** attribute tmux spawns by subcommand and caller; add exec-gate in-flight gauge and dashboard ([c1f4a14](https://github.com/tstapler/stapler-squad/commit/c1f4a1439a0d105952c4a63d5cb5694b9b119d64))
* **tmux:** strip all closure wrapper suffixes from caller labels; document gauge scope ([694c30e](https://github.com/tstapler/stapler-squad/commit/694c30e7156d48ee1a3b499d80fff54593693548))
* **vcs:** bound shipped-commits walk to base..head, cache by SHA range, add stage metrics ([#1283](https://github.com/tstapler/stapler-squad/issues/1283)) ([c80a127](https://github.com/tstapler/stapler-squad/commit/c80a127a05c841ce18839a6dc0c087915d1e10a4))
* **web:** prefetch honors pollMode; superseding keeps the poll's freshness flag ([ac8eaf8](https://github.com/tstapler/stapler-squad/commit/ac8eaf8f66e4ec9c1a3f9774953de6d49f958833))
* **web:** route more idempotent reads over the unary WebSocket and report why a call used HTTP ([19be942](https://github.com/tstapler/stapler-squad/commit/19be942249220d6b74ef34ace5a3666261ad14ea))
* **web:** route more idempotent reads over the unary WebSocket; report why calls use HTTP ([#1300](https://github.com/tstapler/stapler-squad/issues/1300)) ([0c0faba](https://github.com/tstapler/stapler-squad/commit/0c0faba118e46382f2b12b1b88e002d7987069eb))
* **web:** stop GetVCSStatus fan-out (supersede, trailing refresh, background cap, poll jitter) ([#1299](https://github.com/tstapler/stapler-squad/issues/1299)) ([4b5e037](https://github.com/tstapler/stapler-squad/commit/4b5e03762de1a9ae4df405d2b701f9c2ff622a6a))
* **web:** stop GetVCSStatus fan-out: supersede background flights, one trailing refresh, cap background calls, jitter slow polls ([4176b9c](https://github.com/tstapler/stapler-squad/commit/4176b9c4b15b7585d79c1cb0cd97c2b323419869))

## [2.8.0](https://github.com/tstapler/stapler-squad/compare/v2.7.1...v2.8.0) (2026-10-30)


### Features

* **backlog:** bulk triage and opt-in bulk auto-implement actions ([#1080](https://github.com/tstapler/stapler-squad/issues/1080)) ([6ee25f6](https://github.com/tstapler/stapler-squad/commit/6ee25f6cdbe92160574e51903767c86bed8b1de7))
* **backlog:** dependency chip on cards, clickable dependencies in detail ([#1154](https://github.com/tstapler/stapler-squad/issues/1154)) ([3192084](https://github.com/tstapler/stapler-squad/commit/31920848948a543e72dc5476b7699ee2e7859129))
* **backlog:** enforce the workflow engine per caller class behind one gated choke point ([#1118](https://github.com/tstapler/stapler-squad/issues/1118)) ([03a56be](https://github.com/tstapler/stapler-squad/commit/03a56bed9c90ce461d3923ba670f7e1c050863ab))
* **backlog:** group the item detail accordion and show criteria and description by default ([#1082](https://github.com/tstapler/stapler-squad/issues/1082)) ([5ad3479](https://github.com/tstapler/stapler-squad/commit/5ad3479b17a3b7649314eaf15a64869fbe31eef9))
* **backlog:** jump to a backlog item's most recent session inline ([#1209](https://github.com/tstapler/stapler-squad/issues/1209)) ([e80f54f](https://github.com/tstapler/stapler-squad/commit/e80f54f75bbc4572c8d82c463224a460163026ba))
* **backlog:** store claiming host and post GitHub issue progress comments ([#1176](https://github.com/tstapler/stapler-squad/issues/1176)) ([0551de0](https://github.com/tstapler/stapler-squad/commit/0551de0b858b334a943fec89667ced4eb5f791be))
* **ci:** isolate Firefox/WebKit installs out of the 20 gating shard jobs ([#1197](https://github.com/tstapler/stapler-squad/issues/1197)) ([28b1685](https://github.com/tstapler/stapler-squad/commit/28b1685359d16f9902e7ac736bfe2bb4f39b8150))
* **classifier:** auto-deny `yes` and see through `taskpolicy` ([2b9a868](https://github.com/tstapler/stapler-squad/commit/2b9a868a4442da52973e15a30edacc29554bd9d4))
* **db:** reclaim SQLite free pages in the background ([#1271](https://github.com/tstapler/stapler-squad/issues/1271)) ([4fe93a5](https://github.com/tstapler/stapler-squad/commit/4fe93a5f1deb21434a843292d840336a17a82091))
* drag-and-drop file/image attachment into the agent prompt ([#1090](https://github.com/tstapler/stapler-squad/issues/1090)) ([148de6c](https://github.com/tstapler/stapler-squad/commit/148de6c167b79c19456b2158054e0a5e9b7b879b))
* **e2e:** Story 7.10/7.11 Bun e2e baseline comparator and gate (PR 7b) ([#1159](https://github.com/tstapler/stapler-squad/issues/1159)) ([0b0ae53](https://github.com/tstapler/stapler-squad/commit/0b0ae53ea20e2df7afd2166119a59098229dd478))
* **files:** Files tab revamp — search, tabs, editing, mobile and large-file support ([#1107](https://github.com/tstapler/stapler-squad/issues/1107)) ([0de0c95](https://github.com/tstapler/stapler-squad/commit/0de0c95c627ef160f4681078c0f5c26554dcd288))
* **fsevents:** pure-Go FSEvents binding and darwin working-tree watchers ([#1088](https://github.com/tstapler/stapler-squad/issues/1088)) ([c7c1eab](https://github.com/tstapler/stapler-squad/commit/c7c1eab2cbbc6de3a29c527651aa82c75e28885c))
* **mobile:** show one full-screen pane at a time and offer a new pane when opening a session ([ddd77e3](https://github.com/tstapler/stapler-squad/commit/ddd77e34a9538f50391d12149d28f9e669309122))
* notification inline actions, structured AskUserQuestion, agent wake triggers, Background tab fix ([#1104](https://github.com/tstapler/stapler-squad/issues/1104)) ([e7a0b25](https://github.com/tstapler/stapler-squad/commit/e7a0b251912492cfa0ce2e3f89b7be4d318980d5))
* **observability:** client network and WebSocket telemetry with a Grafana dashboard ([#1258](https://github.com/tstapler/stapler-squad/issues/1258)) ([4f2914b](https://github.com/tstapler/stapler-squad/commit/4f2914b7654fc5982fd2d81aa4b7da93f221f8b7))
* **observability:** surface Tempo traces on Grafana dashboards ([#1273](https://github.com/tstapler/stapler-squad/issues/1273)) ([78fac7e](https://github.com/tstapler/stapler-squad/commit/78fac7ef41a8a6b0569a8f5464bb8668e92b0b9d))
* **omnibar:** add Create Backlog Item button to footer in every discovery state ([#1084](https://github.com/tstapler/stapler-squad/issues/1084)) ([80017c3](https://github.com/tstapler/stapler-squad/commit/80017c36b9a3e6553d2111abfad200be2d1925c8))
* **pane:** offer 'Open existing pane' first in the session picker ([#1252](https://github.com/tstapler/stapler-squad/issues/1252)) ([f2b0681](https://github.com/tstapler/stapler-squad/commit/f2b0681e1ddd5e003ef63d27839930ce8392613c))
* parallel fan-out — run one prompt across N isolated worktree sessions, compare and merge the winner ([#1096](https://github.com/tstapler/stapler-squad/issues/1096)) ([1a1d518](https://github.com/tstapler/stapler-squad/commit/1a1d5184965bc5d2a49540b6e79c6dd067869533))
* **perf:** batch cheap idempotent reads into one HTTP request (batch_unary, default off) ([#1221](https://github.com/tstapler/stapler-squad/issues/1221)) ([2583633](https://github.com/tstapler/stapler-squad/commit/2583633333c625707235aafb099672ba7424abed))
* **prs:** PR panel details and session-less merge/close/draft actions ([#1101](https://github.com/tstapler/stapler-squad/issues/1101)) ([9acc37d](https://github.com/tstapler/stapler-squad/commit/9acc37d3364f4763f2519df532c59970b1160435))
* **prwatch:** steer sessions on PR activity from the gh-signal inbox ([#1235](https://github.com/tstapler/stapler-squad/issues/1235)) ([9cdc372](https://github.com/tstapler/stapler-squad/commit/9cdc37277316d1747ccc071856273228d351aa72))
* scriptable ssq CLI subcommands for session/worktree automation (no agent in the loop) ([#1086](https://github.com/tstapler/stapler-squad/issues/1086)) ([b3996bb](https://github.com/tstapler/stapler-squad/commit/b3996bb1135cea85cd346010755e06394f18132c))
* **session:** default-on DB observability for the ent client ([#1219](https://github.com/tstapler/stapler-squad/issues/1219)) ([f6fb4d2](https://github.com/tstapler/stapler-squad/commit/f6fb4d2115af33528ed5d6a607c43eb59bd06562))
* **session:** deliver launch prompts &gt;= 128 KiB via typed PromptDelivery ([#1168](https://github.com/tstapler/stapler-squad/issues/1168)) ([7c93a58](https://github.com/tstapler/stapler-squad/commit/7c93a581bfe349847d294489de619a7183a9daa1))
* **tymux:** detect the running daemon's version via GetServerInfo; bump tymuxd to v1.4.1 ([#1123](https://github.com/tstapler/stapler-squad/issues/1123)) ([b71adb9](https://github.com/tstapler/stapler-squad/commit/b71adb9e4f47e39c5c9c541bdcd03c4cd5785c8a))
* **tymux:** detect the running tymuxd's version and upgrade or downgrade it ([#1099](https://github.com/tstapler/stapler-squad/issues/1099)) ([1c1a027](https://github.com/tstapler/stapler-squad/commit/1c1a0275c165d4e203f01651beae5ca26ae868b6))
* **tymux:** export backend metrics, trace context and a Grafana dashboard ([#1238](https://github.com/tstapler/stapler-squad/issues/1238)) ([cff24d0](https://github.com/tstapler/stapler-squad/commit/cff24d0618ffbab50db155199a7d2c91cebd861b))
* **tymux:** pass StdinFile to tymuxd as stdin_path ([#1163](https://github.com/tstapler/stapler-squad/issues/1163)) ([7110050](https://github.com/tstapler/stapler-squad/commit/711005030dc7f9fc52bd13dc3c1916e8993039ff))
* **tymux:** send a full-state redraw as the browser's first paint ([#1249](https://github.com/tstapler/stapler-squad/issues/1249)) ([046bfd9](https://github.com/tstapler/stapler-squad/commit/046bfd98a1a0e8a1d5e269729016e94ee3726059))
* visual element inspector for Browser Passthrough (Design Mode equivalent) ([#1087](https://github.com/tstapler/stapler-squad/issues/1087)) ([68dcd1f](https://github.com/tstapler/stapler-squad/commit/68dcd1f322d365bf72e8e76358ff25a19f61d596))
* **web-app:** add Ready to merge filter to Up Next PRs ([#1157](https://github.com/tstapler/stapler-squad/issues/1157)) ([9c64717](https://github.com/tstapler/stapler-squad/commit/9c6471773679a87c2c9e4c4acda28df5bb721b3b))
* **web-app:** auto-migrate pre-existing node_modules into the shared store ([#1095](https://github.com/tstapler/stapler-squad/issues/1095)) ([b3aab26](https://github.com/tstapler/stapler-squad/commit/b3aab2627883b95c876d733b6789884ef9f4721c))
* **web-app:** background tints for editor diff changes, incl. large files ([#1139](https://github.com/tstapler/stapler-squad/issues/1139)) ([1408838](https://github.com/tstapler/stapler-squad/commit/1408838c0c30c0180c46616b8ea8bc08459c060c))
* **web-app:** Bun build pipeline behind WEB_BUILD (PR 5a) ([#1131](https://github.com/tstapler/stapler-squad/issues/1131)) ([49005ec](https://github.com/tstapler/stapler-squad/commit/49005ecbbd598cdeaa3bf1b4f22f922470af9422))
* **web-app:** Bun dev server with HMR and dev-stack support (PR 5b) ([#1140](https://github.com/tstapler/stapler-squad/issues/1140)) ([b787022](https://github.com/tstapler/stapler-squad/commit/b787022bd3cc3f8d7c420b5adf051b08aeca68b7))
* **web-app:** formatted triage/review/diagnose result panels on backlog item detail ([#1143](https://github.com/tstapler/stapler-squad/issues/1143)) ([c8fce62](https://github.com/tstapler/stapler-squad/commit/c8fce627b58700896920c4e0e6152004803a41a7))
* **web-app:** magnifier pop-up for touch selection handle drag ([#1075](https://github.com/tstapler/stapler-squad/issues/1075)) ([a44d0cb](https://github.com/tstapler/stapler-squad/commit/a44d0cbea921c238eea7395697138ba41f9d7328))
* **web-app:** React Router implementation of the nav facade and route table (PR 4) ([#1128](https://github.com/tstapler/stapler-squad/issues/1128)) ([ee2d0a3](https://github.com/tstapler/stapler-squad/commit/ee2d0a3a35c66b8e39ca4c53dc3d2049666651d7))
* **web-app:** render markdown files in the file browser ([#1155](https://github.com/tstapler/stapler-squad/issues/1155)) ([614a73b](https://github.com/tstapler/stapler-squad/commit/614a73b641f70dbac94fc596d60150abaedda293))
* **web-app:** replace shared-node-modules.sh with a portable Go tool ([584d188](https://github.com/tstapler/stapler-squad/commit/584d18879f71dbaa17a15bae7f4c04c4252cae1b))
* **web-app:** share node_modules across worktrees to curb inode pressure ([#1093](https://github.com/tstapler/stapler-squad/issues/1093)) ([ce1bbc1](https://github.com/tstapler/stapler-squad/commit/ce1bbc1fedaea15c737dd011b09a1e74a2076fe9))
* **web-app:** size budgets, workflows, Storybook, docs, built-asset walk, supply chain (PR 6b) ([#1133](https://github.com/tstapler/stapler-squad/issues/1133)) ([91c0060](https://github.com/tstapler/stapler-squad/commit/91c00609b76ed7adfdaf1ca494e6906879302b25))
* **web:** help links in tooltips, ?doc= deep link, and docs coverage gate ([#1085](https://github.com/tstapler/stapler-squad/issues/1085)) ([42adbfd](https://github.com/tstapler/stapler-squad/commit/42adbfd0fd9a804ca33ccac8645fa22f481d0cbb))
* **web:** IntelliJ-style diff parity on the VCS page ([#1217](https://github.com/tstapler/stapler-squad/issues/1217)) ([777ce49](https://github.com/tstapler/stapler-squad/commit/777ce49287da5159194ba4bad9218cbe92ce625e))
* **window:** hover preview and full-screen overview of every window's layout ([2584a0c](https://github.com/tstapler/stapler-squad/commit/2584a0c1a28828c6f1a49418d77f2b9ebce29b28))


### Bug Fixes

* **a11y:** resolve pre-existing axe violations on six swept routes ([#1152](https://github.com/tstapler/stapler-squad/issues/1152)) ([8356668](https://github.com/tstapler/stapler-squad/commit/8356668a329de9bf7c19b7ef7af330dad57ea06b))
* **backlog:** add periodic safety-net sweep for terminal-item worktree cleanup ([#1091](https://github.com/tstapler/stapler-squad/issues/1091)) ([4a25d71](https://github.com/tstapler/stapler-squad/commit/4a25d711b72625c009d6b84bd3ade33eff03541a))
* **backlog:** bound conflict-only retries and address [#1242](https://github.com/tstapler/stapler-squad/issues/1242) review findings ([#1270](https://github.com/tstapler/stapler-squad/issues/1270)) ([2c11c77](https://github.com/tstapler/stapler-squad/commit/2c11c774019606f97adb0039b197394230fd1145))
* **backlog:** keep plan_artifacts_path valid after triage worktree cleanup ([#1076](https://github.com/tstapler/stapler-squad/issues/1076)) ([7103ee1](https://github.com/tstapler/stapler-squad/commit/7103ee103cbfabf67bad6e997956a5a84b687d55))
* **backlog:** never persist a plan_artifacts_path that was never written, and detect one that went missing later ([#1072](https://github.com/tstapler/stapler-squad/issues/1072)) ([4dd89cd](https://github.com/tstapler/stapler-squad/commit/4dd89cd877120a252abbacd93fa65dd3303b28a6))
* **backlog:** preserve compose images and create items in the background ([#1083](https://github.com/tstapler/stapler-squad/issues/1083)) ([da9bddc](https://github.com/tstapler/stapler-squad/commit/da9bddc0e7dd4ab441d45bf8309bdab9a532df40))
* **backlog:** stop merge-conflict PRs parking behind the CI retry budget ([#1242](https://github.com/tstapler/stapler-squad/issues/1242)) ([1b2dbb5](https://github.com/tstapler/stapler-squad/commit/1b2dbb55f776918ea3494e4b9fb375420e9a6bb1))
* **backlog:** track verdict-steer delivery failures as a durable stuck reason ([#1081](https://github.com/tstapler/stapler-squad/issues/1081)) ([70a2920](https://github.com/tstapler/stapler-squad/commit/70a2920a3f3ae0d69f71f16ac34387084328415c))
* **cdp,web:** make Browser passthrough work on macOS and Linux ([#1192](https://github.com/tstapler/stapler-squad/issues/1192)) ([3a22cd2](https://github.com/tstapler/stapler-squad/commit/3a22cd27e0b9092d976d9540f4653b95c134fc88))
* **cdp:** dial page target for screencast and stream only after first frame ([#1191](https://github.com/tstapler/stapler-squad/issues/1191)) ([ea4ba73](https://github.com/tstapler/stapler-squad/commit/ea4ba7390c4f656f2663910d01c5caee7852226f))
* **ci:** pin web-lint/go-lint checkout to the PR head, not the stale merge ref ([#1146](https://github.com/tstapler/stapler-squad/issues/1146)) ([3521744](https://github.com/tstapler/stapler-squad/commit/352174457b87e90f97a9dfbe40c763b8c6637637))
* **ci:** shallow-fetch origin/main in proto-breaking job ([#1115](https://github.com/tstapler/stapler-squad/issues/1115)) ([476aa4a](https://github.com/tstapler/stapler-squad/commit/476aa4adb92169ad6a457e427a874dc38b01fbb7))
* **ci:** treat tests/e2e edits as relevant in build.yml detect-changes ([#1233](https://github.com/tstapler/stapler-squad/issues/1233)) ([68422f6](https://github.com/tstapler/stapler-squad/commit/68422f63b12a005dacf87f5fb83db62f7be818d6))
* don't strand pr_pending backlog items on transient GitHub rejections ([17eabe4](https://github.com/tstapler/stapler-squad/commit/17eabe4cc403bd83c71e3f393cf361037d106b04))
* **e2e:** balance shard splitting by test count, not file count ([#1196](https://github.com/tstapler/stapler-squad/issues/1196)) ([e23a61b](https://github.com/tstapler/stapler-squad/commit/e23a61b60952418944c99028378f3e8b073b5353))
* **files:** scope #file= hash to the focused pane's visible Files tab ([#1190](https://github.com/tstapler/stapler-squad/issues/1190)) ([cca120b](https://github.com/tstapler/stapler-squad/commit/cca120b7b7620c9c37afbf20d3823afda67f855d))
* **flags:** fsync config.json once per flag flip, read it once per list ([#1263](https://github.com/tstapler/stapler-squad/issues/1263)) ([c2150f9](https://github.com/tstapler/stapler-squad/commit/c2150f96f62a064ccac577091ad1d9b51d0068cf))
* **git/cli:** map git 2.56's gitfile-invalid error to ErrNotARepo ([#1236](https://github.com/tstapler/stapler-squad/issues/1236)) ([cf56011](https://github.com/tstapler/stapler-squad/commit/cf560118f6ed1c46c460f4f62e71e992bbe1da5e))
* **lint:** use safeexec.CommandContext in shared-node-modules ([#1108](https://github.com/tstapler/stapler-squad/issues/1108)) ([3ad9438](https://github.com/tstapler/stapler-squad/commit/3ad9438b6cd230e6f8ed49ca88a6dd6ab686db4d))
* **macos:** focus windows via Launch Services to stop TCC dialogs ([#1130](https://github.com/tstapler/stapler-squad/issues/1130)) ([6f0e8b5](https://github.com/tstapler/stapler-squad/commit/6f0e8b50c4df4cd292f1b68dc0ac4c7ac4bb44a8))
* **mcp:** replace findSessionTitleByUUID's full-table scan with an indexed lookup ([#1078](https://github.com/tstapler/stapler-squad/issues/1078)) ([d42f07f](https://github.com/tstapler/stapler-squad/commit/d42f07fe82d74b1d2f944a404b1855748bffd05d))
* **omnibar:** keep session row action buttons visible and enlarge their hit area ([e51e2d7](https://github.com/tstapler/stapler-squad/commit/e51e2d783661ed5078ccb61a1c3f58f68791bdf7))
* **prwatch:** back off failing worktree PR polls and scope InvalidateCache to its repo ([#1259](https://github.com/tstapler/stapler-squad/issues/1259)) ([8796a4d](https://github.com/tstapler/stapler-squad/commit/8796a4d7f5fada7c61a37ba664dc203f20e5dfd0))
* **prwatch:** treat an explicit github.com host as github.com ([#1246](https://github.com/tstapler/stapler-squad/issues/1246)) ([ebadeaa](https://github.com/tstapler/stapler-squad/commit/ebadeaa0bd021dad8da64c87f26c63bbfdeda558))
* **session:** close TOCTOU race in cross-session conversation-UUID adoption ([f4f2370](https://github.com/tstapler/stapler-squad/commit/f4f23702e3a19888fc509564e0f2d923358b08db))
* **session:** deliver the live initial prompt intact instead of cutting it at 4096 bytes ([#1173](https://github.com/tstapler/stapler-squad/issues/1173)) ([e888edc](https://github.com/tstapler/stapler-squad/commit/e888edc3b1e2321c20d7ccca33ba266e10605fbf))
* **session:** never delete a worktree on a failed restore or without force ([77258f4](https://github.com/tstapler/stapler-squad/commit/77258f47742c7c6b3018859ee3d0b6e4c209e5ce))
* **session:** reject actor sends once the actor is stopped ([#1171](https://github.com/tstapler/stapler-squad/issues/1171)) ([d5059a6](https://github.com/tstapler/stapler-squad/commit/d5059a6633b003b705095601e7e85c513564bdc2))
* **session:** route tymux-override sessions through tymux and unify backend wiring ([#1074](https://github.com/tstapler/stapler-squad/issues/1074)) ([6765838](https://github.com/tstapler/stapler-squad/commit/67658384f7cdd7329d7f4ffa7f632a7eedb90f0e))
* **shared-node-modules:** omit --cwd when target is webAppDir itself ([#1150](https://github.com/tstapler/stapler-squad/issues/1150)) ([bacad4d](https://github.com/tstapler/stapler-squad/commit/bacad4d88b7d7a0f73000e29f5ca1be1040e0770))
* **steer:** accept the turn-complete marker as a safe steer state ([#1247](https://github.com/tstapler/stapler-squad/issues/1247)) ([f719ce9](https://github.com/tstapler/stapler-squad/commit/f719ce93fe30e1339e7216d63d418bdecc88e0f1))
* stop recompiling GitHub URL regexes per call; add perf diagnostics export ([#1161](https://github.com/tstapler/stapler-squad/issues/1161)) ([5322952](https://github.com/tstapler/stapler-squad/commit/5322952f26cbabb2304693c1511c155d3f0595e5))
* **test:** stop leaked SessionDriver in destroyCreatedSession; fix summary-cache duplicate compute ([#1274](https://github.com/tstapler/stapler-squad/issues/1274)) ([4e3d94b](https://github.com/tstapler/stapler-squad/commit/4e3d94bf3777109c5959fb874162f8cd4ba58e55))
* **tmux:** classify program kind by typed Argv[0] basename, not rendered string ([#1169](https://github.com/tstapler/stapler-squad/issues/1169)) ([1fb5278](https://github.com/tstapler/stapler-squad/commit/1fb527825147e3e9193b402041e0c03f94f45df9))
* **tmux:** extract embedded tmux to a content-addressed path, never in place ([c63f116](https://github.com/tstapler/stapler-squad/commit/c63f11617e281df6f27d7943d4a40b4b1c3af34c))
* **tymux:** forward launch env, stop tests leaking sessions into the live tymuxd, test pin check ([#1167](https://github.com/tstapler/stapler-squad/issues/1167)) ([1595565](https://github.com/tstapler/stapler-squad/commit/1595565255f40071f0e5b3618065c7060c6c7757))
* **tymux:** honor caller ctx on input locks, report partial writes, never garble a split paste terminator ([#1267](https://github.com/tstapler/stapler-squad/issues/1267)) ([a2431a2](https://github.com/tstapler/stapler-squad/commit/a2431a256e9aeeae9cf0852a2b8a42f9ea3fd094))
* **tymux:** launch commands with arguments via /bin/sh -c (BUG-113) ([#1098](https://github.com/tstapler/stapler-squad/issues/1098)) ([db925cb](https://github.com/tstapler/stapler-squad/commit/db925cb6a2d21527b09747c5046d295a6512817a))
* **tymux:** render snapshots with full fidelity, and add xterm.js round-trip tests ([#1245](https://github.com/tstapler/stapler-squad/issues/1245)) ([5db6724](https://github.com/tstapler/stapler-squad/commit/5db672475a8f545d32eca2b1f1ba42b9d4b4835c))
* **tymux:** serialize input, close OSC 8, force pane TERM, gate tmux fallback ([#1251](https://github.com/tstapler/stapler-squad/issues/1251)) ([ef24b3a](https://github.com/tstapler/stapler-squad/commit/ef24b3a65529c656e124ad4891f4d90fe7e4408b))
* **tymux:** set TERM/COLORTERM on spawned panes so ANSI color renders ([e4018e8](https://github.com/tstapler/stapler-squad/commit/e4018e83488ef5b094169b87017f8c4f5a2a13d2))
* **unfinished:** watch pending linked-worktree admin dirs so a late gitdir write is not missed ([#1170](https://github.com/tstapler/stapler-squad/issues/1170)) ([3471e83](https://github.com/tstapler/stapler-squad/commit/3471e83a49e87cc4e1ba254ae3214f923bc4f82d))
* unset inherited npm_config_user_agent before bun install in shared-node-modules.sh ([#1105](https://github.com/tstapler/stapler-squad/issues/1105)) ([092c2a1](https://github.com/tstapler/stapler-squad/commit/092c2a14e79211073e1257dc466829d53569b74a))
* **vcs:** coalesce and cancel GetVCSStatus git work, add VCS metrics and spans ([#1264](https://github.com/tstapler/stapler-squad/issues/1264)) ([85404d5](https://github.com/tstapler/stapler-squad/commit/85404d55c73732dc46c83f2ec57861fc13d936e9))
* wake dispatcher race, answer-route validation and flake fixes (follow-up to [#1104](https://github.com/tstapler/stapler-squad/issues/1104)) ([#1114](https://github.com/tstapler/stapler-squad/issues/1114)) ([de3810e](https://github.com/tstapler/stapler-squad/commit/de3810e894e0b895f14e53cc6165db122a962f29))
* **web-app:** lazy-load @xterm/xterm on /test/terminal-stress to fix Bun chunk crash ([#1142](https://github.com/tstapler/stapler-squad/issues/1142)) ([0bb67a0](https://github.com/tstapler/stapler-squad/commit/0bb67a0b27791b6bfe1743157a2ee7d09ee202e1))
* **web-app:** lazy-load BacklogComposeWidget to drop react-markdown from Initial JS ([#1144](https://github.com/tstapler/stapler-squad/issues/1144)) ([19803da](https://github.com/tstapler/stapler-squad/commit/19803da19e879bf4c3793b31180412ba295ae5bc))
* **web-app:** make build-storybook work under the isolated Bun linker ([#1127](https://github.com/tstapler/stapler-squad/issues/1127)) ([7161f5d](https://github.com/tstapler/stapler-squad/commit/7161f5dc961990856b8bcaed84048661ca754f99))
* **web-app:** remove live-port literal from S4 spike scripts ([#1129](https://github.com/tstapler/stapler-squad/issues/1129)) ([a38f04b](https://github.com/tstapler/stapler-squad/commit/a38f04ba2eed1c30058fea6b8743710aa1be645c))
* **web-app:** run bun from web-app with --cwd so asdf resolves the pinned version ([1cbe0e0](https://github.com/tstapler/stapler-squad/commit/1cbe0e06ff3a4554a5495f9e25290725a7adc6a6))
* **web-app:** S3 gate's pointer-events-stuck finding is a test-harness false positive ([#1145](https://github.com/tstapler/stapler-squad/issues/1145)) ([48b01bf](https://github.com/tstapler/stapler-squad/commit/48b01bfd1d4960cae5b42102a564a7ad78aa76bc))
* **web-app:** stop sending mouse input to terminals that haven't enabled it ([#1113](https://github.com/tstapler/stapler-squad/issues/1113)) ([907ad1f](https://github.com/tstapler/stapler-squad/commit/907ad1f008c59c21e11310099abe2d14dee8379b))
* **web-app:** stub BacklogStreamProvider in feature-guard layout test ([#1239](https://github.com/tstapler/stapler-squad/issues/1239)) ([a085f86](https://github.com/tstapler/stapler-squad/commit/a085f86c0c0a4f5d26cea3b3a300b63f1afcae98))
* **web-app:** use keyframes() instead of invalid nested [@keyframes](https://github.com/keyframes) ([#1097](https://github.com/tstapler/stapler-squad/issues/1097)) ([a097988](https://github.com/tstapler/stapler-squad/commit/a097988cf9ba1b490cdd21bf5c5a5454a258bb57))
* **web:** clear ESLint warnings in files touched by the window overview ([d44e3a8](https://github.com/tstapler/stapler-squad/commit/d44e3a86cf4548718c1a786ef331093329d2ceb6))
* **web:** clear ESLint warnings in pane files touched by the mobile change ([04462e9](https://github.com/tstapler/stapler-squad/commit/04462e98666888bb5a33a60bf3d81c3b2e7034d1))
* **web:** gate mobile deck anchor on windowActive, not just pane visibility ([#1220](https://github.com/tstapler/stapler-squad/issues/1220)) ([fd6c139](https://github.com/tstapler/stapler-squad/commit/fd6c1397e725202ce727f4d75fc28566b8cf80fd))
* **web:** mark remaining picker buttons analytics-exempt ([7a4b271](https://github.com/tstapler/stapler-squad/commit/7a4b27170d0adc720b193efca8b673971c844d39))
* **web:** mark window UI buttons analytics-exempt per element ([9244832](https://github.com/tstapler/stapler-squad/commit/92448321592bc3a549a7e4dc6e3c0fe0d90da5ee))
* **web:** restore session list scroll position after mobile pane switch ([#1211](https://github.com/tstapler/stapler-squad/issues/1211)) ([c3294d9](https://github.com/tstapler/stapler-squad/commit/c3294d9dcfcc6623189c54daf363dd0e83fde7e8))
* **window:** open hover preview for mouse pointers only ([7708251](https://github.com/tstapler/stapler-squad/commit/77082515db2f3d70e158cd6d554626e45e0bcdda))
* **ws-unary:** release the per-socket slot on CANCEL/deadline and fall back to HTTP ([#1265](https://github.com/tstapler/stapler-squad/issues/1265)) ([bfae21e](https://github.com/tstapler/stapler-squad/commit/bfae21e79cc15589cfcd558252a336ba3a2ba26b))


### Performance Improvements

* **insights:** cache and coalesce GetInsightsSummary, cut aggregate 13x ([#1216](https://github.com/tstapler/stapler-squad/issues/1216)) ([144b9e7](https://github.com/tstapler/stapler-squad/commit/144b9e7c49c3b0aa3ca3670c2a7de1901d87287b))
* **logs:** pre-filter GetLogs lines on a header decode and parse only the page ([#1256](https://github.com/tstapler/stapler-squad/issues/1256)) ([a213962](https://github.com/tstapler/stapler-squad/commit/a213962a5c4f72c7683e4d378ee4a3ff6fb23ecb))
* **mux:** skip the ssq-mux socket scan when the socket directory is unchanged ([#1254](https://github.com/tstapler/stapler-squad/issues/1254)) ([470b3ff](https://github.com/tstapler/stapler-squad/commit/470b3ff4a6be7719925f4e5f60b4f9be1a682269))
* **prwatch:** rate-limit WorktreePRPoller scan-done polls to PollInterval per PR ([#1253](https://github.com/tstapler/stapler-squad/issues/1253)) ([ea17955](https://github.com/tstapler/stapler-squad/commit/ea17955ac15c872628e65c6c72e4414f44e91f50))
* **reads:** conditional GetFeatureFlags via app-level ETag ([#1257](https://github.com/tstapler/stapler-squad/issues/1257)) ([2c14d83](https://github.com/tstapler/stapler-squad/commit/2c14d83cd615b80ae521d06974fe58b50979e8bc))
* **session:** serve plain SELECTs from a query_only reader pool, keep one writer ([#1226](https://github.com/tstapler/stapler-squad/issues/1226)) ([babb17b](https://github.com/tstapler/stapler-squad/commit/babb17b4be17d1a1c897af061bed8677face29fa))
* **session:** skip HistoryLinker force rescan for writes to a claimed conversation file ([#1255](https://github.com/tstapler/stapler-squad/issues/1255)) ([6cee924](https://github.com/tstapler/stapler-squad/commit/6cee924373c65a99b7c8f333538a6c369ad9105e))
* **session:** stop no-op sessions writes queuing on the single writer connection ([#1266](https://github.com/tstapler/stapler-squad/issues/1266)) ([d5c1582](https://github.com/tstapler/stapler-squad/commit/d5c1582b1fac1c1bcecc29092c08d9aa6d810f2b))
* **unfinished:** scanner follow-ups from [#1106](https://github.com/tstapler/stapler-squad/issues/1106) (shallow pair, oracle, arena rebuild, ctx, splits) ([#1121](https://github.com/tstapler/stapler-squad/issues/1121)) ([c720d3c](https://github.com/tstapler/stapler-squad/commit/c720d3c1d2a26e80eba15efb80f16396f6c09195))
* **unfinished:** shared repo state, Myers diff counter and scan-skip for the scanner ([#1106](https://github.com/tstapler/stapler-squad/issues/1106)) ([5bbfdb9](https://github.com/tstapler/stapler-squad/commit/5bbfdb9738aa433819f39cae235a4674c2e993a8))
* **web-app:** dedupe duplicate reads on load ([#1214](https://github.com/tstapler/stapler-squad/issues/1214)) ([2a815d9](https://github.com/tstapler/stapler-squad/commit/2a815d950a341aec9ff870bf30f6d49dc7c8005d))
* **web-app:** frontend responsiveness — layout thrash, request fan-out, keep-alive windows, unary-over-WS ([#1203](https://github.com/tstapler/stapler-squad/issues/1203)) ([1936a1e](https://github.com/tstapler/stapler-squad/commit/1936a1e9b5f433f1e919105208ceacd8994b647d))
* **web:** fetch GetSessionDiff lazily, only when the diff or files tab is shown ([#1215](https://github.com/tstapler/stapler-squad/issues/1215)) ([9fc53ff](https://github.com/tstapler/stapler-squad/commit/9fc53ff2f973d99c556a5974b26230a9480ad549))
* **web:** flush client analytics every 20 s instead of every 2 s ([#1261](https://github.com/tstapler/stapler-squad/issues/1261)) ([a4f7653](https://github.com/tstapler/stapler-squad/commit/a4f765393e3dbfb35b2876a7565d0ec3d8000ad6))
* **web:** let polled reads join /api/batch/unary and expose batch counters ([#1262](https://github.com/tstapler/stapler-squad/issues/1262)) ([23ef646](https://github.com/tstapler/stapler-squad/commit/23ef6468be94070ab20d3879af9ec1eef955441d))
* **web:** replace transition: all with explicit property lists ([#1213](https://github.com/tstapler/stapler-squad/issues/1213)) ([febf307](https://github.com/tstapler/stapler-squad/commit/febf3072955e55de499518b4adbcd13322d270e1))
* **web:** stop redundant polling (guidance, approvals, live tail, review queue, toast audit) ([#1260](https://github.com/tstapler/stapler-squad/issues/1260)) ([73983e4](https://github.com/tstapler/stapler-squad/commit/73983e48cdc393b7e733594818c2ba62b33328ab))

## [2.7.1](https://github.com/tstapler/stapler-squad/compare/v2.7.0...v2.7.1) (2026-10-17)


### Bug Fixes

* **a11y:** retint cleanTheme accentBg/accentHover to current primary (WCAG 1.4.11) ([#1069](https://github.com/tstapler/stapler-squad/issues/1069)) ([cc55228](https://github.com/tstapler/stapler-squad/commit/cc55228c8856510975de6da8a14a2e291af8f350))
* **backlog:** enforce the rework cap in the shared spawn gate, not just per-caller ([1ef5464](https://github.com/tstapler/stapler-squad/commit/1ef54646380782b884ec9a202559b296573e5642))
* **backlog:** resolve stale autonomous_stuck rows once an item leaves in_progress/review ([dc9e42c](https://github.com/tstapler/stapler-squad/commit/dc9e42c67802f43f008b8040529b2f5b2c21fa8a))
* **backlog:** stop burning remediation budget on pointless retriage retries ([639cc62](https://github.com/tstapler/stapler-squad/commit/639cc62e1291ef0729b001188451264d6500fc1f))
* **skills:** stop worktree-disk-cleanup from deleting idle triage worktrees ([#1071](https://github.com/tstapler/stapler-squad/issues/1071)) ([10e515e](https://github.com/tstapler/stapler-squad/commit/10e515ee3b6259c906371f31f934d288a717fa2c))

## [2.7.0](https://github.com/tstapler/stapler-squad/compare/v2.6.0...v2.7.0) (2026-10-17)


### Features

* **autonomous:** inspect and nudge before restarting stale-work and dead-pane sessions ([#1053](https://github.com/tstapler/stapler-squad/issues/1053)) ([4ababa1](https://github.com/tstapler/stapler-squad/commit/4ababa1a1d806c6f70bf8fa765527aac661ba45d))
* **backlog:** Linear and JIRA issue integration ([#1065](https://github.com/tstapler/stapler-squad/issues/1065)) ([144e34c](https://github.com/tstapler/stapler-squad/commit/144e34c21963d3bbe448b8ccf64523d269ab5259))
* **backlog:** rerun failed CI jobs before spawning a fix session when failing tests are outside the PR diff ([#1056](https://github.com/tstapler/stapler-squad/issues/1056)) ([6f1a9b6](https://github.com/tstapler/stapler-squad/commit/6f1a9b60e897c6fff0df7e399196a2bdc8d5a1d3))
* **bundle:** exportable per-session diagnostic bundle with server-save and backlog hand-off ([#1064](https://github.com/tstapler/stapler-squad/issues/1064)) ([2c184d0](https://github.com/tstapler/stapler-squad/commit/2c184d01a258b19c7994f5dcb010d9a828cfbcf6))
* **mcp:** add get_backlog_stuck_report tool for stuck-item root-causing ([9962e0c](https://github.com/tstapler/stapler-squad/commit/9962e0cb2af102c78de3bcf93c3c55a1e58af8c4))
* **pricing:** price OpenAI and Haiku 5 models; split pricing into per-vendor providers ([3a26d3b](https://github.com/tstapler/stapler-squad/commit/3a26d3b14855cc85911a19ade29c7fad6ee86ebd))
* **session:** live-migrate sessions between tmux and tymux backends ([#1059](https://github.com/tstapler/stapler-squad/issues/1059)) ([51132ee](https://github.com/tstapler/stapler-squad/commit/51132ee23c11d507b8106828ff24adbe3a00d09e))


### Bug Fixes

* **backlog:** route compose widget through AI intent review ([#1055](https://github.com/tstapler/stapler-squad/issues/1055)) ([627b588](https://github.com/tstapler/stapler-squad/commit/627b58849c6e2d94383baa29aca712d316b06b94))
* **detection:** verify compacting regex against live capture, remove canary ([#1058](https://github.com/tstapler/stapler-squad/issues/1058)) ([1666210](https://github.com/tstapler/stapler-squad/commit/166621092158fd7712e93803ad27a757d7ab0810))
* **headless:** cap triage fan-out at 4 subagents, add a JSON self-check ([5112908](https://github.com/tstapler/stapler-squad/commit/5112908e5306ba86bb35180d7085d6fc834fc50a))
* **remote:** TestRemoteConnection always re-verifies host key via tmux.DialFresh ([#1057](https://github.com/tstapler/stapler-squad/issues/1057)) ([d4de496](https://github.com/tstapler/stapler-squad/commit/d4de496d3eafd5a6988cd77b74532178e8385aea))
* **session:** HistoryLinker no longer adopts another session's conversation ([#1063](https://github.com/tstapler/stapler-squad/issues/1063)) ([2e7e41a](https://github.com/tstapler/stapler-squad/commit/2e7e41a76349a93fcba13ae08ebfcea32ec35f86))
* **session:** tryExtractConversationUUID skips owned and predating conversations ([#1067](https://github.com/tstapler/stapler-squad/issues/1067)) ([8eeb915](https://github.com/tstapler/stapler-squad/commit/8eeb915e17fb796b9bb4900a1ea56eaa0ddc3933))
* **test:** drop pointless time.Sleep from deploy_id test ([#1066](https://github.com/tstapler/stapler-squad/issues/1066)) ([2435a93](https://github.com/tstapler/stapler-squad/commit/2435a93045550ba9880fdf0c068c7377a5a107cd))
* **test:** scale tmux subprocess budgets in orphan-kill tests to CI override ([#1061](https://github.com/tstapler/stapler-squad/issues/1061)) ([9ca8bee](https://github.com/tstapler/stapler-squad/commit/9ca8beeb4d0f00e2ce90d9f98aee8c3660dd9ecc))


### Performance Improvements

* **startup:** bind the local HTTP listener before remote-access setup ([c6dc0f3](https://github.com/tstapler/stapler-squad/commit/c6dc0f33eccfa45ef4b99141fd48db06095e03fb))

## [2.6.0](https://github.com/tstapler/stapler-squad/compare/v2.5.0...v2.6.0) (2026-10-16)


### Features

* also read user themes from shared ~/.stapler-squad/themes ([#1047](https://github.com/tstapler/stapler-squad/issues/1047)) ([5cd897e](https://github.com/tstapler/stapler-squad/commit/5cd897e48f0ff31d759c7b54b2f8ffa2dea1943c))
* **backlog:** background completion reviewer builds institutional memory ([#1052](https://github.com/tstapler/stapler-squad/issues/1052)) ([f08caa0](https://github.com/tstapler/stapler-squad/commit/f08caa0f04446681085920884df2fc1597a3a3bd))
* **backlog:** show blockers, remove/list dependency RPCs, MCP dependency/triage/transition tools ([#1030](https://github.com/tstapler/stapler-squad/issues/1030)) ([0a4c261](https://github.com/tstapler/stapler-squad/commit/0a4c26110f36413463930e82c4f58a0d844e16eb))
* **changelog:** built-in changelog page, build provenance, opt-in update check ([#1049](https://github.com/tstapler/stapler-squad/issues/1049)) ([69eb331](https://github.com/tstapler/stapler-squad/commit/69eb33124ccde926e72996795c77b79d24250674))
* **log:** ship browser warn/error to the server log; keep days of history ([#1048](https://github.com/tstapler/stapler-squad/issues/1048)) ([ea645de](https://github.com/tstapler/stapler-squad/commit/ea645de0cbb17c82aabbd1679846ab9fa1f57337))
* **scripts:** add backlog-stuck-report.py for stuck-item root-causing ([6dab4c7](https://github.com/tstapler/stapler-squad/commit/6dab4c721282d68872bcc0543c3f2ed5741d54a7))
* **webhooks:** add transactional management lifecycle and execution templates ([#1050](https://github.com/tstapler/stapler-squad/issues/1050)) ([5806e5b](https://github.com/tstapler/stapler-squad/commit/5806e5b257dfa2880903a9e2319e8277c8bc4d35))
* **web:** notification tray is the default; fix phone deck overlap; draggable bell ([#1031](https://github.com/tstapler/stapler-squad/issues/1031)) ([666a7a5](https://github.com/tstapler/stapler-squad/commit/666a7a54cb80bc4d0e57a789288cd5d2b55ba1a9))
* **website:** GitHub Pages landing site, curated help docs, demo-recording pipeline ([#1051](https://github.com/tstapler/stapler-squad/issues/1051)) ([e02bfdf](https://github.com/tstapler/stapler-squad/commit/e02bfdf5766901089260d6c9ea21b3949eae7261))


### Bug Fixes

* **git:** gogit hostFile.Name returns root-relative name so packs reopen ([#1032](https://github.com/tstapler/stapler-squad/issues/1032)) ([7c35927](https://github.com/tstapler/stapler-squad/commit/7c35927112bc53e9483c567b1e7d25b6b39cddf8))
* **terminal:** keep output filter panel above Copy all so its close button is clickable ([#1040](https://github.com/tstapler/stapler-squad/issues/1040)) ([ba52a5c](https://github.com/tstapler/stapler-squad/commit/ba52a5cebe841a72d4222bd5f748b5d26c7c8761))
* warn when theme cap truncates; tighten global dir test ([02cef8d](https://github.com/tstapler/stapler-squad/commit/02cef8d171a234f042fa44d48a841a7644195a14))


### Performance Improvements

* **analytics:** index (session_id, wall_time) so escape-event cap enforcement stops sorting 10k rows per flush ([#1037](https://github.com/tstapler/stapler-squad/issues/1037)) ([f9a16eb](https://github.com/tstapler/stapler-squad/commit/f9a16eb7d7a61bc3b75ef81374ac0498bf74e788))
* **git,unfinished:** cut commit-walk CPU; evict scanner caches on .git events ([#1028](https://github.com/tstapler/stapler-squad/issues/1028)) ([45884d3](https://github.com/tstapler/stapler-squad/commit/45884d389d549a054082bfd1867b2f2b0f7f9ebb))
* **gogitstore:** check the decoded-object cache before probing the loose-object path ([#1036](https://github.com/tstapler/stapler-squad/issues/1036)) ([901cb98](https://github.com/tstapler/stapler-squad/commit/901cb98ea5b1f046af6c0ac8e99c22a3d73dad89))
* **search:** load the persisted search index lazily instead of at startup ([#1035](https://github.com/tstapler/stapler-squad/issues/1035)) ([a01cdf8](https://github.com/tstapler/stapler-squad/commit/a01cdf8a55aadbc44493910c22441948300e669a))
* **unfinished:** cut per-entry allocations in the untracked-file walkers ([#1039](https://github.com/tstapler/stapler-squad/issues/1039)) ([196c7a8](https://github.com/tstapler/stapler-squad/commit/196c7a8b311a4bbf9b3c8278a9b9436d2c23a0cc))
* **unfinished:** filter and debounce .git fsnotify events ([#1041](https://github.com/tstapler/stapler-squad/issues/1041)) ([ab4c452](https://github.com/tstapler/stapler-squad/commit/ab4c4520f5a0907cc52035f82c22e9b56535be47))
* **unfinished:** stat tracked files relative to a directory fd in HasUncommitted ([#1038](https://github.com/tstapler/stapler-squad/issues/1038)) ([a71ae62](https://github.com/tstapler/stapler-squad/commit/a71ae621c343ad8c45e8447f9b780ebcc9ddc63b))

## [2.5.0](https://github.com/tstapler/stapler-squad/compare/v2.4.0...v2.5.0) (2026-10-14)


### Features

* **backlog:** expose work-session base_commit_sha on ItemSession, MCP and detail UI ([#1023](https://github.com/tstapler/stapler-squad/issues/1023)) ([6a5d50f](https://github.com/tstapler/stapler-squad/commit/6a5d50fa44565ef6a44c58daff4d36d893856e48))
* **session:** opt-in force_stop for sessions with unknown worktree dirty state ([#1025](https://github.com/tstapler/stapler-squad/issues/1025)) ([12e674a](https://github.com/tstapler/stapler-squad/commit/12e674a67286130227a1ec620da49247843a1772))


### Bug Fixes

* **capacity:** replace per-session token alert with a USD/hour spend-rate alert ([#1026](https://github.com/tstapler/stapler-squad/issues/1026)) ([a924b1f](https://github.com/tstapler/stapler-squad/commit/a924b1f2494c62635405183b93c315f773608149))
* **notifications:** retire stale stuck notifications and stop false multi-reason escalation ([#1029](https://github.com/tstapler/stapler-squad/issues/1029)) ([1281b13](https://github.com/tstapler/stapler-squad/commit/1281b13fefd53e4ef13bf4bcc38e97165dd3b5a7))

## [2.4.0](https://github.com/tstapler/stapler-squad/compare/v2.3.0...v2.4.0) (2026-10-13)


### Features

* **backlog:** PR badge in header, actions first, auto-expand Version Control ([#1011](https://github.com/tstapler/stapler-squad/issues/1011)) ([c37806e](https://github.com/tstapler/stapler-squad/commit/c37806e566d4b2a5f459e15454ec4e24fd51fe4b))
* **backlog:** suggest a known repo when creating a backlog item from the omnibar ([#1018](https://github.com/tstapler/stapler-squad/issues/1018)) ([433b309](https://github.com/tstapler/stapler-squad/commit/433b30954f76f8c2deaa90baacc6b0391ba0b392))
* **git:** capability preflight with own gitconfig resolver (Story 1.3.4) ([#1008](https://github.com/tstapler/stapler-squad/issues/1008)) ([2ff0393](https://github.com/tstapler/stapler-squad/commit/2ff0393a411f2c08d62edc7631aa62d45bdf031c))
* **git:** gogit backend serving ref reads in-process (Story 2.1.1) ([#1004](https://github.com/tstapler/stapler-squad/issues/1004)) ([d321b38](https://github.com/tstapler/stapler-squad/commit/d321b389898d6de68e0c81035502379a1cb071d9))
* **git:** Locate and production wiring of remote git through Backend (Story 1.1.5) ([#1003](https://github.com/tstapler/stapler-squad/issues/1003)) ([2a5da51](https://github.com/tstapler/stapler-squad/commit/2a5da51e493000337afa3cccacf2be83ff3acc1f))
* **git:** wire refs shadow mode into production router (Story 2.1.3) ([#1013](https://github.com/tstapler/stapler-squad/issues/1013)) ([0264041](https://github.com/tstapler/stapler-squad/commit/0264041185e66713e87100eb41bd4dbf49c08dde))
* **services:** diagnose autonomous stalls, record stop reasons, nudge idle sessions instead of respawning ([#1020](https://github.com/tstapler/stapler-squad/issues/1020)) ([a895185](https://github.com/tstapler/stapler-squad/commit/a895185caf20a019861293592955326af81179bc))
* **web:** dedicated compose widget for AI backlog items (draft preservation, attachments, background create) ([#1000](https://github.com/tstapler/stapler-squad/issues/1000)) ([4a85c12](https://github.com/tstapler/stapler-squad/commit/4a85c12c5982c9aab20e09e35f690330e9535b4d))
* **web:** leader-key command bar (which-key + fuzzy palette) ([#1012](https://github.com/tstapler/stapler-squad/issues/1012)) ([a1f2d44](https://github.com/tstapler/stapler-squad/commit/a1f2d44b910959b342c0a0410d2425a15a03ba24))
* **web:** remove the phone bell chip; Alerts is the standing entry to the tray ([#999](https://github.com/tstapler/stapler-squad/issues/999)) ([5689b77](https://github.com/tstapler/stapler-squad/commit/5689b771d1e99d71d1abe4d3d33d16d3525b3068))


### Bug Fixes

* **backlog:** don't flag pr_ready_unmerged while CI is running; surface PR-status lookup failures ([#1001](https://github.com/tstapler/stapler-squad/issues/1001)) ([38bf1dd](https://github.com/tstapler/stapler-squad/commit/38bf1dd69e79d3fbd6a954d8a5f6dd1355beaa40))
* **git:** apply RequiredGitEnv to cli git spawns; fix macOS pid guard and triage test ([#1005](https://github.com/tstapler/stapler-squad/issues/1005)) ([d458406](https://github.com/tstapler/stapler-squad/commit/d458406c81774d90ab57c7c804dc6ba0b0e8c63f))
* **git:** close review gaps in spawn counters, redaction and oracle ([#1002](https://github.com/tstapler/stapler-squad/issues/1002)) ([9cbfcd9](https://github.com/tstapler/stapler-squad/commit/9cbfcd91f8290e951eaaf92127bfe8c4a93a548a))
* **git:** match git's not-a-repository error for dangling worktree gitdir in gogit ([#1014](https://github.com/tstapler/stapler-squad/issues/1014)) ([2c8852a](https://github.com/tstapler/stapler-squad/commit/2c8852a11d2efa40b204dcdde505a3de729bcecd))
* **git:** not_implemented fallback reason and real system-gitconfig discovery ([#1006](https://github.com/tstapler/stapler-squad/issues/1006)) ([60de902](https://github.com/tstapler/stapler-squad/commit/60de9022675deee74a47666033843bf61033a4a7))
* **git:** serve symlinked git directories in the gogit backend ([#1016](https://github.com/tstapler/stapler-squad/issues/1016)) ([f9124d8](https://github.com/tstapler/stapler-squad/commit/f9124d8212d29e6efaa9c8e01a9a2425f836ffdd))
* **notifications:** stop calling a non-live stream 'offline' in the tray ([#995](https://github.com/tstapler/stapler-squad/issues/995)) ([a1a1add](https://github.com/tstapler/stapler-squad/commit/a1a1addf7c66abc143471096f9788223a2ee33f6))
* **server:** join every background goroutine wireDepsIntoServer starts on Shutdown ([#1017](https://github.com/tstapler/stapler-squad/issues/1017)) ([5fd2a25](https://github.com/tstapler/stapler-squad/commit/5fd2a25df2718b3241ba0bd66e3993e4bb8a3df7))
* **web:** anchor the phone toast deck to the terminal output, not the toolbar ([#996](https://github.com/tstapler/stapler-squad/issues/996)) ([3dd4343](https://github.com/tstapler/stapler-squad/commit/3dd43432c9f59f743b4c6f2db5653899ec6db022))
* **web:** keep the phone tray a bottom sheet when the keyboard opens; Alerts opens the tray ([#998](https://github.com/tstapler/stapler-squad/issues/998)) ([ce77640](https://github.com/tstapler/stapler-squad/commit/ce7764047a6496c1ff175ec52483b213136dd15c))
* **web:** Reply card refuses parallel questions and is not offline before first load ([#1019](https://github.com/tstapler/stapler-squad/issues/1019)) ([023a06b](https://github.com/tstapler/stapler-squad/commit/023a06b1db8e8f550db1d048539bf34c896d3803))

## [2.3.0](https://github.com/tstapler/stapler-squad/compare/v2.2.0...v2.3.0) (2026-10-11)


### Features

* **context-health:** ContextHealth signal + proto surface ([#983](https://github.com/tstapler/stapler-squad/issues/983)) ([79cd52c](https://github.com/tstapler/stapler-squad/commit/79cd52cd8391bc1aa2374e9079ab13d102b0c245))
* **git:** routed backend with fallback, remote routing and shadow mode (Story 1.1.3) ([#986](https://github.com/tstapler/stapler-squad/issues/986)) ([164ae8d](https://github.com/tstapler/stapler-squad/commit/164ae8d8165c0511f826cfa383bfd04bec37abeb))
* **git:** spawn counters by operation/reason and oracle harness (Epic 1.3) ([#993](https://github.com/tstapler/stapler-squad/issues/993)) ([3b20f9c](https://github.com/tstapler/stapler-squad/commit/3b20f9c29e80231cb05d56eb439a6d1bbbd643c0))
* **lint:** noarchivedrevival analyzer for automated session revival sites ([#975](https://github.com/tstapler/stapler-squad/issues/975)) ([975ac50](https://github.com/tstapler/stapler-squad/commit/975ac50ba43fd725a161f6c366c894f35a964bc2))
* **lint:** norawgitcli analyzer forbidding raw git CLI call sites ([#992](https://github.com/tstapler/stapler-squad/issues/992)) ([d8c6b3d](https://github.com/tstapler/stapler-squad/commit/d8c6b3d11da58716ccfd54f8a218a04a5b3b146a))
* **notifications:** delivery gate, notification tray and read-only hidden-session view ([#974](https://github.com/tstapler/stapler-squad/issues/974)) ([a9b19d8](https://github.com/tstapler/stapler-squad/commit/a9b19d863a44a42f6966b3e1616693d210ac7ef2))
* **notifications:** enable the delivery gate by default and remove legacy hidden checks ([#987](https://github.com/tstapler/stapler-squad/issues/987)) ([0b3ad53](https://github.com/tstapler/stapler-squad/commit/0b3ad53879b82891071cd5a83373c54d4415df17))


### Bug Fixes

* **auth:** permit HMAC generic webhook delivery ([#978](https://github.com/tstapler/stapler-squad/issues/978)) ([9d2154d](https://github.com/tstapler/stapler-squad/commit/9d2154d77f1db1c1562abcc401be43f790236177))
* **backlog-ui:** repo-qualify the external issue badge ([#979](https://github.com/tstapler/stapler-squad/issues/979)) ([447d146](https://github.com/tstapler/stapler-squad/commit/447d14624aab380c59952eb09862d72b843a4ec7))
* **backlog:** backfill ExternalID/ExternalURL on legacy imported items ([#980](https://github.com/tstapler/stapler-squad/issues/980)) ([1e9f235](https://github.com/tstapler/stapler-squad/commit/1e9f235e1bd42ff121df7482b993c5b750d1a258))
* **backlog:** preserve PR body newlines; footer names the creating instance and item ([#981](https://github.com/tstapler/stapler-squad/issues/981)) ([51385b0](https://github.com/tstapler/stapler-squad/commit/51385b078a4827082a6d38846a3a83e7b5f891fe))
* **session:** close diagnose-session tmux leak and surface its outcome ([b8da2fd](https://github.com/tstapler/stapler-squad/commit/b8da2fddc789490cd5ec0d1bc36d051f4718d28c))
* **session:** don't revive a Stopped one-shot session with a live tmux pane ([6a0423e](https://github.com/tstapler/stapler-squad/commit/6a0423e03eb31d9d67bdfdfa42ca5ef0264ad5fe))
* **session:** fail closed when pause/stop cannot determine worktree dirty state ([#985](https://github.com/tstapler/stapler-squad/issues/985)) ([474b089](https://github.com/tstapler/stapler-squad/commit/474b089b1328034def9ff1e0346fe5d65fe00c74))
* **test:** exclude .claude/worktrees from the delivery-gate ID-form scan ([f580dc9](https://github.com/tstapler/stapler-squad/commit/f580dc90b4b5000fbe1ff3ed0a5ad7f9d37ec4e4))
* **test:** kill the real tmux server a SessionService test spawns on Shutdown ([a12daab](https://github.com/tstapler/stapler-squad/commit/a12daab560f35da35702748f3222d12c52afeba9))
* **test:** make server/session/github test binaries hermetic (no real network, keychain or claude credentials) ([#989](https://github.com/tstapler/stapler-squad/issues/989)) ([bb249ed](https://github.com/tstapler/stapler-squad/commit/bb249ed5f7ab0536dc38733d939d7f5a4570ddea))
* **test:** root-cause the server/services flaky test family (BUG-089 et al.) ([#984](https://github.com/tstapler/stapler-squad/issues/984)) ([0a2b96f](https://github.com/tstapler/stapler-squad/commit/0a2b96f5349785fa10a5adb7ddd8822ab25e31f7))
* **web:** meet WCAG AA for toast deck and tray over the terminal (MC-1) ([#990](https://github.com/tstapler/stapler-squad/issues/990)) ([09ea728](https://github.com/tstapler/stapler-squad/commit/09ea728f66cc5527bef248554db4280f40193485))

## [2.2.0](https://github.com/tstapler/stapler-squad/compare/v2.1.1...v2.2.0) (2026-10-10)


### Features

* **git:** Backend interface, RepoLocation and CLI implementation ([#966](https://github.com/tstapler/stapler-squad/issues/966)) ([668c84e](https://github.com/tstapler/stapler-squad/commit/668c84e2645b187af11e01b86962da3df4e1013f))
* **git:** cohort types and config parsing for the git backend seam ([#964](https://github.com/tstapler/stapler-squad/issues/964)) ([a91e7e4](https://github.com/tstapler/stapler-squad/commit/a91e7e46a0d533d0918996772eb80dfa34c50c74))
* load user themes from ~/.stapler-squad/themes at runtime ([#967](https://github.com/tstapler/stapler-squad/issues/967)) ([7ae7544](https://github.com/tstapler/stapler-squad/commit/7ae7544eb22b6f5d1a42ffa4c6d036ef4975c27b))
* **triage:** persist error_detail for unclassified headless failures and escalate batch parking ([#960](https://github.com/tstapler/stapler-squad/issues/960)) ([4c64e92](https://github.com/tstapler/stapler-squad/commit/4c64e929aa529c6bc9676cb61a8c033143fb5a5f))


### Bug Fixes

* **backlog:** auto-complete merged PRs whose branch evidence was stamped wrong or never recorded ([#970](https://github.com/tstapler/stapler-squad/issues/970)) ([e96a1eb](https://github.com/tstapler/stapler-squad/commit/e96a1ebafb9acbe9c5d50cc2bb29e5906c54608b))
* **backlog:** survive deleted work-session rows in PR-merge branch verification ([4fa8c5b](https://github.com/tstapler/stapler-squad/commit/4fa8c5b8b0556b143a5cf2f311bd255a71204739))
* **git:** allow-list ref names, commit-only peels, scp scrub, faster real-git tests ([#968](https://github.com/tstapler/stapler-squad/issues/968)) ([2eeace1](https://github.com/tstapler/stapler-squad/commit/2eeace1ff19a16c5961c381b5a66186e76aa02c9))
* **git:** resolve review follow-ups and failures from [#962](https://github.com/tstapler/stapler-squad/issues/962) ([#963](https://github.com/tstapler/stapler-squad/issues/963)) ([558c462](https://github.com/tstapler/stapler-squad/commit/558c46226166606d7494e78e67838e2c307f9788))
* **unfinished:** wait for scanner maintenance goroutine before test TempDir cleanup ([#965](https://github.com/tstapler/stapler-squad/issues/965)) ([c9f6679](https://github.com/tstapler/stapler-squad/commit/c9f6679c0909a14dcd8fdb422cb115bbd291ede8))

## [2.1.1](https://github.com/tstapler/stapler-squad/compare/v2.1.0...v2.1.1) (2026-10-09)


### Bug Fixes

* **e2e:** stop vcs-widget and backlog-stuck-items failing on main; wrap long PR repo text ([#958](https://github.com/tstapler/stapler-squad/issues/958)) ([7f9b82a](https://github.com/tstapler/stapler-squad/commit/7f9b82a768fe7725020fe3ba8040fbbd711dde1e))
* **nudge:** post-merge review follow-ups for tabbed Up Next ([#954](https://github.com/tstapler/stapler-squad/issues/954)) ([09c64a7](https://github.com/tstapler/stapler-squad/commit/09c64a79749e2ba9a31615e3706ae3b5f9b0ebe1))
* **security:** Host guard on every :8543 route + opt-in require_local_auth ([#957](https://github.com/tstapler/stapler-squad/issues/957)) ([a04ea9f](https://github.com/tstapler/stapler-squad/commit/a04ea9f7aedda6f3a64295e34884bac79f466956))


### Performance Improvements

* **test:** cut session package wall time ~2.5-3x by removing test-infra serialization ([#955](https://github.com/tstapler/stapler-squad/issues/955)) ([08dcd83](https://github.com/tstapler/stapler-squad/commit/08dcd83aa8b8b4f48a9a69282ac0fca33acf440d))
* **test:** strip the handshake binary and share one storage across the duplicate matrix ([#952](https://github.com/tstapler/stapler-squad/issues/952)) ([41ec4db](https://github.com/tstapler/stapler-squad/commit/41ec4db4db073bd25b1880f7af99e49c281b8e99))

## [2.1.0](https://github.com/tstapler/stapler-squad/compare/v2.0.0...v2.1.0) (2026-10-08)


### Features

* **cost:** pin cheaper models and effort for background LLM work ([#950](https://github.com/tstapler/stapler-squad/issues/950)) ([fdd1d8d](https://github.com/tstapler/stapler-squad/commit/fdd1d8dde6d6fe45479243bded6df1a432c39cd6))
* **settings:** expose autonomous max turns in global defaults ([#949](https://github.com/tstapler/stapler-squad/issues/949)) ([20955ea](https://github.com/tstapler/stapler-squad/commit/20955ea6580b07444a0faec2bd4cb1d72ab7c4d1))
* **unfinished:** tabbed Up Next with PR session linking and ask-to-fix ([#947](https://github.com/tstapler/stapler-squad/issues/947)) ([ed4cf10](https://github.com/tstapler/stapler-squad/commit/ed4cf100682eb44d55af1e415d379c0dc9ae17c7))


### Bug Fixes

* **mcp:** stop idle review polling after request_review ([#948](https://github.com/tstapler/stapler-squad/issues/948)) ([0138562](https://github.com/tstapler/stapler-squad/commit/01385626926d6fdb19e23416eea1b2a78f07c6f8))
* **server:** bridge WatchWorkflows and WatchUserPRs over WebSocket ([#945](https://github.com/tstapler/stapler-squad/issues/945)) ([264e989](https://github.com/tstapler/stapler-squad/commit/264e9892e2d746e66bfce14ddf9899fac6e5e33e))
* **terminal:** repaint all webgl panes on atlas clear and cap live WebGL contexts ([#944](https://github.com/tstapler/stapler-squad/issues/944)) ([81a91a3](https://github.com/tstapler/stapler-squad/commit/81a91a3ed5669f0b9eb1cd259a13755cf5af0114))
* **web:** raise the Omnibar "Create directory?" dialog above the Omnibar overlay ([af41ed5](https://github.com/tstapler/stapler-squad/commit/af41ed5ae67051b6ed4d512e8a6279864e77ca33))


### Performance Improvements

* **test:** seed NewTestEntRepository from a migrated template database ([#943](https://github.com/tstapler/stapler-squad/issues/943)) ([d059393](https://github.com/tstapler/stapler-squad/commit/d0593932c8c4926e8ced78405e351d14982d97da))

## [2.0.0](https://github.com/tstapler/stapler-squad/compare/v1.55.0...v2.0.0) (2026-10-07)


### ⚠ BREAKING CHANGES

* **git:** native_git_worktree/native_git_merge feature flags no longer exist; any live session/worktree override forcing the legacy path is now a no-op.

### Features

* add multi-window support (tmux-style, tab strip + Alt+W leader key) ([#866](https://github.com/tstapler/stapler-squad/issues/866)) ([878fc51](https://github.com/tstapler/stapler-squad/commit/878fc511c2c563fd1614bdc2afc753aefeed336e))
* **agy:** export AutoAllow rules to Antigravity permissions.allow and capture request source ([#876](https://github.com/tstapler/stapler-squad/issues/876)) ([6cac4d6](https://github.com/tstapler/stapler-squad/commit/6cac4d6e27a73178cf7a8fa697a0bdf0b50f8cd2))
* **backlog:** add Diagnose & Nudge action for stuck backlog items ([#880](https://github.com/tstapler/stapler-squad/issues/880)) ([186699a](https://github.com/tstapler/stapler-squad/commit/186699a0a598103eb637394b833a893ba1de345b))
* **backlog:** allow report_duplicate at any non-terminal stage and link role ([#913](https://github.com/tstapler/stapler-squad/issues/913)) ([bb7532b](https://github.com/tstapler/stapler-squad/commit/bb7532ba060e4cffe4b052f9c1356ada28a7b652))
* **backlog:** cross-host claim/dedup for backlog items, GitHub issues and PRs ([#893](https://github.com/tstapler/stapler-squad/issues/893)) ([f56abbf](https://github.com/tstapler/stapler-squad/commit/f56abbfaf1969d1d7ec58b677615956ec76bfa20))
* **backlog:** detect repeated no-op dispatch loops and surface pending duplicate claims ([#896](https://github.com/tstapler/stapler-squad/issues/896)) ([44bcdf7](https://github.com/tstapler/stapler-squad/commit/44bcdf726f2f0639ca3a37d09e1504e9864cbd4b))
* **backlog:** list attached images as file paths in agent prompts ([#839](https://github.com/tstapler/stapler-squad/issues/839)) ([b84660c](https://github.com/tstapler/stapler-squad/commit/b84660c940f4a4b9b021e415b4e6cf87390e0e48))
* **git:** remove native_git_worktree/native_git_merge feature flags ([#849](https://github.com/tstapler/stapler-squad/issues/849)) ([65edb5c](https://github.com/tstapler/stapler-squad/commit/65edb5c73f7e4e60f265fb6bb7db8dbf1e132d20))
* **headless:** cost-aware ceiling for headless triage calls ([#918](https://github.com/tstapler/stapler-squad/issues/918)) ([8457cac](https://github.com/tstapler/stapler-squad/commit/8457cacb55cbcf5cc79e631dfc3f6b9fc92f77fe))
* **hooks:** establish instance-scoped hook protocol ([eccb03e](https://github.com/tstapler/stapler-squad/commit/eccb03ed2d4c908746bd92e508cfecda559e1e7f))
* **insights:** persist context-window history and /compact telemetry ([#920](https://github.com/tstapler/stapler-squad/issues/920)) ([ec89a79](https://github.com/tstapler/stapler-squad/commit/ec89a7986ab8f388f6173fe634d8b350b5a9575a))
* **insights:** surface cache ROI as a first-class finding ([#890](https://github.com/tstapler/stapler-squad/issues/890)) ([f790e7d](https://github.com/tstapler/stapler-squad/commit/f790e7d26c874675dc20d250948975c209cf25fe))
* **insights:** token breakdown bar, tag search/filter, role badge from summary, waste score tooltip ([#836](https://github.com/tstapler/stapler-squad/issues/836)) ([844457e](https://github.com/tstapler/stapler-squad/commit/844457e9aa38c2721e514349c5ff3a1aa88edb26))
* **llm:** unified LLM backend selector for headless features ([#935](https://github.com/tstapler/stapler-squad/issues/935)) ([db3723c](https://github.com/tstapler/stapler-squad/commit/db3723c14dc80c3c86fe86c6b9f723a2f5c37ba3))
* **mcp:** accept backlog:&lt;uuid&gt; as report_duplicate duplicate_ref ([#924](https://github.com/tstapler/stapler-squad/issues/924)) ([cb2b309](https://github.com/tstapler/stapler-squad/commit/cb2b30919a4f3e8cda3429f45d90d374a4484ab4))
* **omnibar:** add visual affordances for backlog AI intake ([#900](https://github.com/tstapler/stapler-squad/issues/900)) ([3c9d6a8](https://github.com/tstapler/stapler-squad/commit/3c9d6a8edc79c3c469c82fdb12a0462d62308999))
* **programs:** probe program binaries and discover CLI flags via --help ([#831](https://github.com/tstapler/stapler-squad/issues/831)) ([bb88ad8](https://github.com/tstapler/stapler-squad/commit/bb88ad8436c64d6777ebd8710f4bbeb5fa51cd53))
* **rules:** export approval rules to Antigravity's permissions.allow ([#905](https://github.com/tstapler/stapler-squad/issues/905)) ([401d340](https://github.com/tstapler/stapler-squad/commit/401d3409313f985ea62b4a261b1647210aaf006e))
* **session:** add multi-program history adapters and stale resume auto-recovery ([#915](https://github.com/tstapler/stapler-squad/issues/915)) ([60a535e](https://github.com/tstapler/stapler-squad/commit/60a535e4cf8f0b6573ade41e2c78162eb092bd3f))
* **session:** auto-respawn crashed panes outside the startup grace window ([5f9b634](https://github.com/tstapler/stapler-squad/commit/5f9b634627a59d32cc1573912233af77102c5a23))
* **session:** pin sessions to a dedicated Pinned section ([#903](https://github.com/tstapler/stapler-squad/issues/903)) ([3e01636](https://github.com/tstapler/stapler-squad/commit/3e016362ceea106b71edc42666faa7e68fc399a4))
* **session:** show Claude conversation ID, prune stale backlog slash commands ([#840](https://github.com/tstapler/stapler-squad/issues/840)) ([84436a8](https://github.com/tstapler/stapler-squad/commit/84436a8634c6efec19d297ad1a1ad6e94ba3ef4a))
* **sessions:** redesign session list/card density and truncation ([#872](https://github.com/tstapler/stapler-squad/issues/872)) ([9140689](https://github.com/tstapler/stapler-squad/commit/91406891aaf66b1b9596b9fcc0a248c3d53489ef))
* **session:** worktree consistency reconciliation sweep ([#867](https://github.com/tstapler/stapler-squad/issues/867)) ([01cb651](https://github.com/tstapler/stapler-squad/commit/01cb6515e7f3121d65b6e2fd3aa4285fa393e34e))
* **streamhub:** runtime-controllable capture tap for terminal drop diagnosis ([#895](https://github.com/tstapler/stapler-squad/issues/895)) ([018b7e2](https://github.com/tstapler/stapler-squad/commit/018b7e254e4c6b045338af19d5270ace69882e0b))
* **tagging:** batched classify-once session tagger, classifier settings UI, agy prompt detection ([#825](https://github.com/tstapler/stapler-squad/issues/825)) ([cdfd4e5](https://github.com/tstapler/stapler-squad/commit/cdfd4e5cf293e5e0c2048d6f945e7153f821842d))
* **terminal:** pool xterm.js instances across session switches (Story 3) ([#850](https://github.com/tstapler/stapler-squad/issues/850)) ([b81ee24](https://github.com/tstapler/stapler-squad/commit/b81ee24824ea200985e1e7687d956e14e0484ce5))
* **tmux:** STAPLER_SQUAD_TMUX_SOCKET isolates a manual instance from the live tmux server ([#932](https://github.com/tstapler/stapler-squad/issues/932)) ([ef61208](https://github.com/tstapler/stapler-squad/commit/ef61208963953d40f00d73359789cbe632da4c2d))
* **triage:** skip redundant automatic triage, cap concurrency, pin cheaper default model ([#926](https://github.com/tstapler/stapler-squad/issues/926)) ([d04889c](https://github.com/tstapler/stapler-squad/commit/d04889c1bdb2df90120786d3ab20223e5084cf28))
* **watch-streams:** add keepalive+seq gap-recovery and unify client reconnect logic ([1c1ef11](https://github.com/tstapler/stapler-squad/commit/1c1ef114cd30ca5825bfd238262d6272169d0e3a))
* **web-app:** add backlog-origin badge to session list and detail views ([#858](https://github.com/tstapler/stapler-squad/issues/858)) ([c444e1c](https://github.com/tstapler/stapler-squad/commit/c444e1cefc510556fba359c5c8b459302b368d8e))
* **web-app:** audit page UX, component library stories, RepoPathInput consistency ([#908](https://github.com/tstapler/stapler-squad/issues/908)) ([48f3d13](https://github.com/tstapler/stapler-squad/commit/48f3d13945ab609130b88cb08e79b7dc6ec702ff))
* **web-app:** mobile touch scrolling in both directions and reliable redraw after keyboard open ([#912](https://github.com/tstapler/stapler-squad/issues/912)) ([421cf88](https://github.com/tstapler/stapler-squad/commit/421cf881f82a2a6aa2d76b6691f66df5cdd42448))
* **web:** session overflow menu — viewport fit, accordion sections, click tracking ([#835](https://github.com/tstapler/stapler-squad/issues/835)) ([f79cd39](https://github.com/tstapler/stapler-squad/commit/f79cd392ef1b3d2e9c8f25265d33edebf8503425))
* **workflows:** let workflow-fired sessions name themselves from PR context ([1b13d0f](https://github.com/tstapler/stapler-squad/commit/1b13d0f04dc3547916674e1de6b96b0405a5cfdf))


### Bug Fixes

* **agy:** stop rule export from widening Antigravity permissions ([#916](https://github.com/tstapler/stapler-squad/issues/916)) ([6e19e8e](https://github.com/tstapler/stapler-squad/commit/6e19e8e510f8c6bfdce14723b3cadddd46eca39f))
* **backlog-stuck:** fix WCAG contrast and keyboard focus-loss in StuckItemDetail ([#914](https://github.com/tstapler/stapler-squad/issues/914)) ([40cc5ae](https://github.com/tstapler/stapler-squad/commit/40cc5aea00c6a2f6e10e37df9084c2fc54c69cae))
* **backlog:** cap concurrent live work sessions, guard worktree deletion ([#841](https://github.com/tstapler/stapler-squad/issues/841)) ([69f7c33](https://github.com/tstapler/stapler-squad/commit/69f7c332a50b2c368387b3776f29d059a9261265))
* **backlog:** fix stuck diagnose/nudge dispatch and surface its session log ([67fb03d](https://github.com/tstapler/stapler-squad/commit/67fb03d4cdd79096adbd018e195a966714f21194))
* **backlog:** lower default rework/turn caps and bound cold-retry respawns ([#928](https://github.com/tstapler/stapler-squad/issues/928)) ([5b3ae53](https://github.com/tstapler/stapler-squad/commit/5b3ae539c5b4965e335ef8e2ab3c4d727849b1b9))
* **backlog:** one in-flight review spawn per item ([#933](https://github.com/tstapler/stapler-squad/issues/933)) ([f16251e](https://github.com/tstapler/stapler-squad/commit/f16251e7f9431bebec10bbd32f9de5a505c4f7ba))
* **backlog:** steer work session with review verdict instead of wake-up polling ([#929](https://github.com/tstapler/stapler-squad/issues/929)) ([3a00521](https://github.com/tstapler/stapler-squad/commit/3a00521bf21be64d600b898d34d6fe409bb052ee))
* **backlog:** stop stale user-scope /backlog commands shadowing per-item ones ([#911](https://github.com/tstapler/stapler-squad/issues/911)) ([4fcda79](https://github.com/tstapler/stapler-squad/commit/4fcda79e8921b0a1d1a54a8d674b93414ca730ef))
* **backlog:** unstick stale review gate and stop lock-file leak ([#925](https://github.com/tstapler/stapler-squad/issues/925)) ([becc131](https://github.com/tstapler/stapler-squad/commit/becc1313817b54a19319cd1285bac2dd8c33f788))
* cap idle-wait-loop cost pattern from [#882](https://github.com/tstapler/stapler-squad/issues/882) ([#885](https://github.com/tstapler/stapler-squad/issues/885)) ([59bbcf3](https://github.com/tstapler/stapler-squad/commit/59bbcf33fd2991e70f202c18a4f91ba01f472fea))
* **capacity:** cap idle-wait loops and price cache reads in cost budgets ([#917](https://github.com/tstapler/stapler-squad/issues/917)) ([06f88fe](https://github.com/tstapler/stapler-squad/commit/06f88febb78f3b02e053e4843243b31fba1cd33e))
* **diagnose:** close Diagnose & Nudge safety gaps left over from [#880](https://github.com/tstapler/stapler-squad/issues/880) ([#894](https://github.com/tstapler/stapler-squad/issues/894)) ([b1df034](https://github.com/tstapler/stapler-squad/commit/b1df034f24a3c9dec512c1d279bb0406a36bd9a2))
* **errors:** normalize error fingerprints, prune stale ErrorEvent rows ([520009a](https://github.com/tstapler/stapler-squad/commit/520009a01971b1f9a90eda8b604993e19e83f48c))
* **github:** remove newGHGraphQLRequest, orphaned by GHE-host threading ([#865](https://github.com/tstapler/stapler-squad/issues/865)) ([de6d227](https://github.com/tstapler/stapler-squad/commit/de6d2271c48154be2937bf93a080510e6e8de2bc))
* **github:** resolve GHE repos' GraphQL PR info against their own host ([31e56e1](https://github.com/tstapler/stapler-squad/commit/31e56e1217a0b67ab6cafb2b60297a95a7f2d5df))
* **headless:** stop triage sessions from re-checking subagents one at a time ([#883](https://github.com/tstapler/stapler-squad/issues/883)) ([411812f](https://github.com/tstapler/stapler-squad/commit/411812f96dffe9d2ea11ae6a6c168743175fe16f))
* **hooks:** honor shared_rules.yaml in resident classifier; pluggable hook transport ([#906](https://github.com/tstapler/stapler-squad/issues/906)) ([7c640eb](https://github.com/tstapler/stapler-squad/commit/7c640eba4229d837aa45b85bd62c678d179d936a))
* **hooks:** install ssq-notify alongside ssq-hook-handler ([#881](https://github.com/tstapler/stapler-squad/issues/881)) ([c691fbf](https://github.com/tstapler/stapler-squad/commit/c691fbf000fe1b285ccf67fc7ff895d0bc5db1a7))
* **insights:** attribute cost to sessions/backlog items instead of 'unattributed' ([#846](https://github.com/tstapler/stapler-squad/issues/846)) ([ca02f01](https://github.com/tstapler/stapler-squad/commit/ca02f012118d6d8b4cbfe20970ea4668db0f1ff1))
* **insights:** scroll, title size, and per-category cost in session detail ([#869](https://github.com/tstapler/stapler-squad/issues/869)) ([4f62faa](https://github.com/tstapler/stapler-squad/commit/4f62faad570c3bcc83c5135dd0d4572aadd954d0))
* **jules:** resolve owner/repo from GitHub URLs in test-connection ([#834](https://github.com/tstapler/stapler-squad/issues/834)) ([dc1efe7](https://github.com/tstapler/stapler-squad/commit/dc1efe7e08a698e2380cf4d4740103947fd4ab0e))
* **logging:** bound service.log and debug-snapshot growth continuously ([a1d3781](https://github.com/tstapler/stapler-squad/commit/a1d3781fec7f1b4044834d4b54567682caa78d0e))
* **log:** thread ctx through to logger so trace correlation actually fires ([85a8e7a](https://github.com/tstapler/stapler-squad/commit/85a8e7a207306fd8ce04311fc050941a4532c18b))
* **mcp:** accept any registered program in create_session/create_session_for_pr ([#886](https://github.com/tstapler/stapler-squad/issues/886)) ([1dced16](https://github.com/tstapler/stapler-squad/commit/1dced16a99e7a51691d4042055e623f2145b09bb))
* **mcp:** fall back to live pane capture when scrollback is empty ([#897](https://github.com/tstapler/stapler-squad/issues/897)) ([d07e68f](https://github.com/tstapler/stapler-squad/commit/d07e68fda0e45b4e4cca4a99ac2c4da4df39ccd7))
* **mcp:** give each proxy handshake step its own timeout ([#874](https://github.com/tstapler/stapler-squad/issues/874)) ([278faab](https://github.com/tstapler/stapler-squad/commit/278faab33571110d7e262f83cd0b6c2b5c9ae997))
* **mcp:** report_duplicate ignores open links whose session is dead ([#938](https://github.com/tstapler/stapler-squad/issues/938)) ([89c0c18](https://github.com/tstapler/stapler-squad/commit/89c0c180415ad10b8670ce500da616b693b9fae6))
* **mcp:** route steer_session/write_to_session/run_command through two-write submit ([#832](https://github.com/tstapler/stapler-squad/issues/832)) ([e2085de](https://github.com/tstapler/stapler-squad/commit/e2085dec46dbe1637df41f37050a4ea8392b681e))
* **push:** gate Session Completed push on an actual status transition ([#864](https://github.com/tstapler/stapler-squad/issues/864)) ([d921cbb](https://github.com/tstapler/stapler-squad/commit/d921cbb5eb4fd6402dbb516329ea704f6405913e))
* **remote:** isolate SSH client pool across concurrent RemoteService test instances ([#856](https://github.com/tstapler/stapler-squad/issues/856)) ([8e8afb2](https://github.com/tstapler/stapler-squad/commit/8e8afb2760d07a10fab6a5b3034816d1d30657e0))
* **scanner:** map Get/SetCaptureTap RPCs so make ready passes ([#923](https://github.com/tstapler/stapler-squad/issues/923)) ([49464a5](https://github.com/tstapler/stapler-squad/commit/49464a5c7fd86bbafb30b4c89c89165aa490116c))
* **scroll:** allowlist idle-equivalent statuses and require active controller in AppScrollGate ([#843](https://github.com/tstapler/stapler-squad/issues/843)) ([59e5ef3](https://github.com/tstapler/stapler-squad/commit/59e5ef38a416885a413c52a4c83e09fb7a377d2c))
* **session,tmux:** remove stray conflict marker; fix test/prod type drift ([#855](https://github.com/tstapler/stapler-squad/issues/855)) ([6feca0e](https://github.com/tstapler/stapler-squad/commit/6feca0e78c52c0bd9003e63ea1a470213d10587b))
* **session:** also override claude's settings.json env via --settings ([5da2af7](https://github.com/tstapler/stapler-squad/commit/5da2af7bf280ad7ec076e6affe6dcd277558632f))
* **session:** close worktree-envvars-hijack silent-fallback/cross-session isolation vector ([#887](https://github.com/tstapler/stapler-squad/issues/887)) ([a6d5dbf](https://github.com/tstapler/stapler-squad/commit/a6d5dbfc1d0b0d4d43b9acad0c8610c730ab860b))
* **session:** create sibling cwd on disk in worktree-guard liveness test ([2abdc99](https://github.com/tstapler/stapler-squad/commit/2abdc99559c51fc6cb2f57d41882b0abb1418e29))
* **session:** eliminate Instance.Status data race in hibernate/resume ([#845](https://github.com/tstapler/stapler-squad/issues/845)) ([0b664a9](https://github.com/tstapler/stapler-squad/commit/0b664a9e08c9b244fc971105c96f4970bd0201bc))
* **session:** event-driven cleanup for archived/hidden session notifications ([#854](https://github.com/tstapler/stapler-squad/issues/854)) ([c4a2737](https://github.com/tstapler/stapler-squad/commit/c4a2737e5cc5914ad83c49f07fc7a57054c4263a))
* **session:** join ClaudeController/PTYConsumer goroutines on Stop() ([#859](https://github.com/tstapler/stapler-squad/issues/859)) ([946553b](https://github.com/tstapler/stapler-squad/commit/946553b99e718eea7ed1ba323a3cf3c77d0ac62f))
* **session:** persist InitialPromptSentAt so a restart doesn't re-type it ([64430e1](https://github.com/tstapler/stapler-squad/commit/64430e1d282791cb1100bc14f766da5fa998b174))
* **session:** re-resolve MCP server URL provider on every claude relaunch ([#863](https://github.com/tstapler/stapler-squad/issues/863)) ([dd1848f](https://github.com/tstapler/stapler-squad/commit/dd1848f9b216ede3d0eebcace0fdb7475908c53e))
* **session:** resolve new_worktree base branch from origin, wire scrollback capture ([#833](https://github.com/tstapler/stapler-squad/issues/833)) ([1cc66c5](https://github.com/tstapler/stapler-squad/commit/1cc66c53d4c72d6195b1a515416f8096a34a0801))
* **session:** resolve symlinks before comparing worktree-guard paths ([deaf140](https://github.com/tstapler/stapler-squad/commit/deaf1405fb7777bb37e35fd96c348f04b07f39fc))
* **session:** verify tmux pane ownership before reattach/kill ([#927](https://github.com/tstapler/stapler-squad/issues/927)) ([c7d1ce8](https://github.com/tstapler/stapler-squad/commit/c7d1ce8b7928e17830365d726e2f631e72e20091))
* **shutdown:** raise warren ShutdownTimeout above Server.Shutdown's own worst case ([de7da19](https://github.com/tstapler/stapler-squad/commit/de7da19252843096e4dc662efb94c7179258ec20))
* skip startup control-mode kill and cdp-bins reconcile for isolated instances (BUG-116) ([#902](https://github.com/tstapler/stapler-squad/issues/902)) ([6b8e6d4](https://github.com/tstapler/stapler-squad/commit/6b8e6d42a2efedad71bad3a2d9840ee20e994628))
* **terminal:** capture doneCh/stdout at control-mode spawn time, not inside the reader goroutine ([#847](https://github.com/tstapler/stapler-squad/issues/847)) ([eaae1d9](https://github.com/tstapler/stapler-squad/commit/eaae1d9f844d577e30ff6759d207801dd693aa10))
* **terminal:** consolidate resize settling and control-mode subscriber lifecycle (BUG-101) ([#848](https://github.com/tstapler/stapler-squad/issues/848)) ([6b53ce2](https://github.com/tstapler/stapler-squad/commit/6b53ce216aa6801959b24830f9734d2a609c948b))
* **terminal:** RedrawThrottler must not coalesce different-region redraws ([#844](https://github.com/tstapler/stapler-squad/issues/844)) ([e713216](https://github.com/tstapler/stapler-squad/commit/e713216dd2c8ea0e05d836d6b0460f9207fe3c75))
* **terminal:** remove duplicate visualViewport resize listener ([#868](https://github.com/tstapler/stapler-squad/issues/868)) ([a8b32a5](https://github.com/tstapler/stapler-squad/commit/a8b32a5562872c010c9e74225939c275315b7595))
* **terminal:** repaint and clear glyph atlas when tab becomes visible ([#937](https://github.com/tstapler/stapler-squad/issues/937)) ([87b7a4c](https://github.com/tstapler/stapler-squad/commit/87b7a4cebd6418ba90299b7cefe9910345146c6b))
* **terminal:** retry fit-on-show until the pane anchor has real layout ([8225567](https://github.com/tstapler/stapler-squad/commit/8225567c064377fd9f80e3b5a32a3da1d5ce1285))
* **test:** root-cause three deferred flakes in adaptive poller, mux, tmux ([#871](https://github.com/tstapler/stapler-squad/issues/871)) ([0357471](https://github.com/tstapler/stapler-squad/commit/03574716b682d612eeb269b2bf65f0f1120cc033))
* **tmux:** add periodic sweeper for leaked control-mode clients (BUG-042 recurrence) ([e4945aa](https://github.com/tstapler/stapler-squad/commit/e4945aa21ae69e9313833b378820ae11f20075be))
* **tmux:** prime pane PID and bound orphan-death wait before RestoreWithWorkDir relaunch ([#830](https://github.com/tstapler/stapler-squad/issues/830)) ([5c8da1f](https://github.com/tstapler/stapler-squad/commit/5c8da1f609d5e2a6908d3191606f513d09a4b973))
* **tmux:** repair broken build in control_mode_test.go ([3d7fc12](https://github.com/tstapler/stapler-squad/commit/3d7fc1220885c15c6a6e04b67317d4213c5eac75))
* **web-app:** collapse session row actions to a second row when narrow ([#891](https://github.com/tstapler/stapler-squad/issues/891)) ([bb02606](https://github.com/tstapler/stapler-squad/commit/bb0260629da51395d69fb894ea92fc2efe182ef4))
* **web-app:** fix checkbox hit target and chip/action density in session list ([#875](https://github.com/tstapler/stapler-squad/issues/875)) ([f56f6f9](https://github.com/tstapler/stapler-squad/commit/f56f6f9c9c09dee57d3b2c6fa4c2c01fe630f026))
* **workflows:** unique session titles for same-minute run_workflow calls ([#921](https://github.com/tstapler/stapler-squad/issues/921)) ([aaeeca6](https://github.com/tstapler/stapler-squad/commit/aaeeca68d5590e267306dd7c092adbec91faf7b3))


### Performance Improvements

* **hooks:** batch WAL analytics writes ([9c9c6cb](https://github.com/tstapler/stapler-squad/commit/9c9c6cb62aa9aa1829c052c01e094a10aca9bc31))
* **hooks:** route classification through resident instance ([8231ddf](https://github.com/tstapler/stapler-squad/commit/8231ddfbffce315a6a3fe31f537907a0c2841c2a))

## [1.55.0](https://github.com/tstapler/stapler-squad/compare/v1.54.0...v1.55.0) (2026-09-20)


### Features

* **agy:** full Antigravity CLI (agy) & Gemini rule-enforcement hook support ([#818](https://github.com/tstapler/stapler-squad/issues/818)) ([8e5bfdb](https://github.com/tstapler/stapler-squad/commit/8e5bfdb5668bfbd75cc75a5738df7f57c0b40b5b))
* **config:** custom program management in UI and backend ([#821](https://github.com/tstapler/stapler-squad/issues/821)) ([c461dbc](https://github.com/tstapler/stapler-squad/commit/c461dbcb83efd59a7932c098721d78819cb25933))
* **hostname-detect:** periodic + network-change LAN hostname re-detection ([#823](https://github.com/tstapler/stapler-squad/issues/823)) ([57e85c6](https://github.com/tstapler/stapler-squad/commit/57e85c6357f5e6c122e1dc37475ef7cc862bf478))


### Bug Fixes

* **auth:** stop SessionManager's cleanup goroutine on Close() ([57e85c6](https://github.com/tstapler/stapler-squad/commit/57e85c6357f5e6c122e1dc37475ef7cc862bf478))
* **log:** eliminate ssqlog.ErrorLog capture race in backlog_triage_harness_test.go ([#822](https://github.com/tstapler/stapler-squad/issues/822)) ([3796b08](https://github.com/tstapler/stapler-squad/commit/3796b08d7ae145a5329964c3198c7376b96c0385))

## [1.54.0](https://github.com/tstapler/stapler-squad/compare/v1.53.1...v1.54.0) (2026-09-17)


### Features

* **backlog:** add opt-in auto-approve-plan automation setting ([#773](https://github.com/tstapler/stapler-squad/issues/773)) ([82ced95](https://github.com/tstapler/stapler-squad/commit/82ced959ca89d6e47ccfff20b400fb7296d53e7a))
* **backlog:** add resume_work MCP tool for ready-&gt;in_progress recovery ([#788](https://github.com/tstapler/stapler-squad/issues/788)) ([ae312dc](https://github.com/tstapler/stapler-squad/commit/ae312dcd86d43b6e60b39b782f28f8f242866667))
* **backlog:** archive superseded rework-round sessions ([#808](https://github.com/tstapler/stapler-squad/issues/808)) ([7cb2c74](https://github.com/tstapler/stapler-squad/commit/7cb2c74f4e88069ba3adb102807554e3c729e5f8))
* **backlog:** automation-profile chips + fix workflow history blanking ([#770](https://github.com/tstapler/stapler-squad/issues/770)) ([0ebdf59](https://github.com/tstapler/stapler-squad/commit/0ebdf598e3e467924f132309b1eb99bb1addd92c))
* **backlog:** custom workflow stages gate-dispatch wiring, settings UI, and item-detail checklist ([#789](https://github.com/tstapler/stapler-squad/issues/789)) ([a30531c](https://github.com/tstapler/stapler-squad/commit/a30531cb2f7d69431c11bdb6a6a04c35884a343d))
* **backlog:** gate request_review on AC completeness, sync cleanup on every terminal transition ([#800](https://github.com/tstapler/stapler-squad/issues/800)) ([fdd15ac](https://github.com/tstapler/stapler-squad/commit/fdd15acf1ac43cacf11d0b1829e1354c42659267))
* **backlog:** liveness-definition editing UI in stage settings ([#794](https://github.com/tstapler/stapler-squad/issues/794)) ([474eba1](https://github.com/tstapler/stapler-squad/commit/474eba13273f8f93c78af5e4f4ef92cb3bf8deab))
* **backlog:** LLM-parsed omnibar backlog intake with review step ([#785](https://github.com/tstapler/stapler-squad/issues/785)) ([9a5f195](https://github.com/tstapler/stapler-squad/commit/9a5f1955679a3022f29f20efc4aa329512c78766))
* **backlog:** send backlog items back for re-planning with feedback ([#815](https://github.com/tstapler/stapler-squad/issues/815)) ([32d60de](https://github.com/tstapler/stapler-squad/commit/32d60de74cf6066e8890c9f83f1ace6ebe746428))
* **config:** make AutonomousDriver turn cap configurable ([#790](https://github.com/tstapler/stapler-squad/issues/790)) ([25a55fb](https://github.com/tstapler/stapler-squad/commit/25a55fb7f9501448863a6d502c72e44e68504ab4))
* **deploy:** post a Grafana annotation on successful (re)deploy ([461c77d](https://github.com/tstapler/stapler-squad/commit/461c77daede6c31c0db254c2c887ad5acd0c0420))
* **github:** rate-limit-aware, cache-efficient GitHub call path ([#766](https://github.com/tstapler/stapler-squad/issues/766)) ([b38c9ca](https://github.com/tstapler/stapler-squad/commit/b38c9ca46702a222c5230b5315409bb0d7f91e89))
* **headless:** replace flat call timeout with real progress detection ([#761](https://github.com/tstapler/stapler-squad/issues/761)) ([34717d3](https://github.com/tstapler/stapler-squad/commit/34717d32701d1b3d33ceccb38ebcb2f94458cb2b))
* **insights:** show session info on findings and add dismiss action ([#798](https://github.com/tstapler/stapler-squad/issues/798)) ([565aed9](https://github.com/tstapler/stapler-squad/commit/565aed93c67fe863ac80d12cd8ee1f284d6367e6))
* **notifications:** redesign push gate on urgent/important axes, add urgency decay ([#792](https://github.com/tstapler/stapler-squad/issues/792)) ([b74780d](https://github.com/tstapler/stapler-squad/commit/b74780da6f08d089e26ff46e06555c78c0c7e920))
* **observability:** Grafana dashboards for OTel/pprof, harden install-service bootstrap ([6e8cd39](https://github.com/tstapler/stapler-squad/commit/6e8cd397c5040a056b7a16ac917f33478b88f02f))
* **scroll:** forward client scroll-up to Claude's alt-screen PageUp ([#817](https://github.com/tstapler/stapler-squad/issues/817)) ([10d8369](https://github.com/tstapler/stapler-squad/commit/10d83691125aa952f55e2a23020b68d283a5e0c1))
* **session:** add backend×operation latency metrics and traces (BUG-108) ([8856bd8](https://github.com/tstapler/stapler-squad/commit/8856bd8dec92f5655f9108e59fee9ef75e1aac23))
* **session:** auto-accept Claude Code trust dialog for automation sessions ([27885be](https://github.com/tstapler/stapler-squad/commit/27885be98714865143dece623a6c8db3419b06d9))
* **session:** automatic session tagging via rule engine + LLM fallback ([#813](https://github.com/tstapler/stapler-squad/issues/813)) ([a0b6e9e](https://github.com/tstapler/stapler-squad/commit/a0b6e9efde910aaec51abe93654e4d59ffff8155))
* **session:** durable structured Q&A / guidance-request mechanism ([#809](https://github.com/tstapler/stapler-squad/issues/809)) ([19d61b8](https://github.com/tstapler/stapler-squad/commit/19d61b8ab5aa27cf9cb2208496767a13a1ceffbb))
* **skills:** add worktree-disk-cleanup skill ([3294765](https://github.com/tstapler/stapler-squad/commit/3294765cdb896634139ad78058e301a161372b2e))
* **workflows:** add WatchWorkflows streaming RPC for live frontend updates ([#781](https://github.com/tstapler/stapler-squad/issues/781)) ([ef41479](https://github.com/tstapler/stapler-squad/commit/ef41479d7d6e4d5b1da2b39b1c87035e36cbbdb7))


### Bug Fixes

* **approval:** log the full command/path for auto-decided approvals, not just tool name ([20fb165](https://github.com/tstapler/stapler-squad/commit/20fb1654a8fb4046c12cfc01d100112ef150628c))
* **approval:** normalize pi's tool vocabulary so classifier rules match ([3b390d5](https://github.com/tstapler/stapler-squad/commit/3b390d5bb7d4944a24e756092728b48e8c9f1d76))
* **autonomous:** close stale ItemSession before work-role respawn ([#764](https://github.com/tstapler/stapler-squad/issues/764)) ([18df135](https://github.com/tstapler/stapler-squad/commit/18df1352f2be0d8e23e014510b00ed8524b9b29e))
* **backlog:** classify triage parse failures so the UI can surface them ([266bca9](https://github.com/tstapler/stapler-squad/commit/266bca969f186e8609c0f5ef0e073f019c388c13))
* **backlog:** dedup reconcileUnprocessedReviewVerdicts' no-verdict detection log against the bouncing gate ([#772](https://github.com/tstapler/stapler-squad/issues/772)) ([7fc6581](https://github.com/tstapler/stapler-squad/commit/7fc658168987731b23815ae455140e2667dcccc0))
* **backlog:** grant one escalated retry before parking on repeated identical failures ([#767](https://github.com/tstapler/stapler-squad/issues/767)) ([d6115ef](https://github.com/tstapler/stapler-squad/commit/d6115efb3239ce84b0042168af82b8e91c249b13))
* **backlog:** migrate stopLiveWorkAndReviewSessions logging to structured API ([e5c79b3](https://github.com/tstapler/stapler-squad/commit/e5c79b39e19f078ffff24f673bfb52fea4307fcc))
* **backlog:** populate plan-gating fields in ListBacklogItems summary DTO ([#774](https://github.com/tstapler/stapler-squad/issues/774)) ([047574d](https://github.com/tstapler/stapler-squad/commit/047574db174e251d44743968932379127b8c3f26))
* **backlog:** share one StuckReason priority order between item detail and board ([#769](https://github.com/tstapler/stapler-squad/issues/769)) ([ade8434](https://github.com/tstapler/stapler-squad/commit/ade84349f2eefb09a8f46a81be0a59d22532994f))
* **backlog:** stop a stale live-store snapshot from silently clobbering an item's category on save ([#771](https://github.com/tstapler/stapler-squad/issues/771)) ([68e047c](https://github.com/tstapler/stapler-squad/commit/68e047ccda76770b2717b69cb08e23a137573bfc))
* **ci:** raise jscpd duplication ratchet to unblock main after [#785](https://github.com/tstapler/stapler-squad/issues/785) ([#787](https://github.com/tstapler/stapler-squad/issues/787)) ([e56f2d9](https://github.com/tstapler/stapler-squad/commit/e56f2d97049b3a8ef380b307b82fe529293d5479))
* **ci:** resolve main's red Go lint + Jest failures ([#786](https://github.com/tstapler/stapler-squad/issues/786)) ([6f724a2](https://github.com/tstapler/stapler-squad/commit/6f724a26026682289be326f4c07e9c72642c9ad3))
* clear pre-existing lint-custom findings and scanner registry gaps ([#783](https://github.com/tstapler/stapler-squad/issues/783)) ([a09d630](https://github.com/tstapler/stapler-squad/commit/a09d63090a43ffcd2ecbb6f84fabaf0fac04692d))
* **detection:** sum shells+monitors in the comma-joined turn-completion form ([#759](https://github.com/tstapler/stapler-squad/issues/759)) ([0452a8f](https://github.com/tstapler/stapler-squad/commit/0452a8fc27e1eb22a38ace31f4e43a24fd41671a))
* **FileTree:** give react-arborist rows a real roving tabindex, keep Tab in native tab order ([#778](https://github.com/tstapler/stapler-squad/issues/778)) ([e5ea4d2](https://github.com/tstapler/stapler-squad/commit/e5ea4d2553b12a011092c9a4108a60a24e33d1b9))
* **github:** make PR chip, GitHub API client, and repo/issue picker GHE-aware ([d1db7b5](https://github.com/tstapler/stapler-squad/commit/d1db7b5cb6ba80712045d8c93e5836f4f6161a88))
* **headless:** bound capability self-check failure caching ([#765](https://github.com/tstapler/stapler-squad/issues/765)) ([5c1b20f](https://github.com/tstapler/stapler-squad/commit/5c1b20f692b59d94ab61e6bad2a65e01d9f8f3e8))
* **makefile:** exclude .claude/worktrees/ from lint-shell's script scan ([04b5fe8](https://github.com/tstapler/stapler-squad/commit/04b5fe8e135f705857698f05b9768f5d7506dec8))
* **notifications:** fall back to durable storage on poller-miss session lookup ([b350762](https://github.com/tstapler/stapler-squad/commit/b3507627120d53ffcb5fd417966ea57551dbe396))
* **notifications:** fork-pressure hysteresis + system status banner ([#795](https://github.com/tstapler/stapler-squad/issues/795)) ([0ce32e5](https://github.com/tstapler/stapler-squad/commit/0ce32e5310486e127c319812352d5b2e99485842))
* **notifications:** match live sessions by title, not just stable id ([4fa648c](https://github.com/tstapler/stapler-squad/commit/4fa648c69ae04ecfb80bd35cfe86068a93956ca4))
* **omnibar,notifications:** Enter defaults to top match, fix View Session race ([de0f975](https://github.com/tstapler/stapler-squad/commit/de0f9750f2995e673644d109810df2a83bff00ca))
* **omnibar:** surface run-workflow failures via toast instead of console-only ([#782](https://github.com/tstapler/stapler-squad/issues/782)) ([6ca06e4](https://github.com/tstapler/stapler-squad/commit/6ca06e42a5ee7a8cab91282bd914e441c78f1340))
* **scanner:** map unmapped RPC methods in methodToID ([#812](https://github.com/tstapler/stapler-squad/issues/812)) ([4b212bc](https://github.com/tstapler/stapler-squad/commit/4b212bcac5187f05cdf46f77b7876f82d2d4f627))
* **session:** confirm prior process is dead before RestoreWithWorkDir relaunches (BUG matching [#791](https://github.com/tstapler/stapler-squad/issues/791)) ([#799](https://github.com/tstapler/stapler-squad/issues/799)) ([c747f18](https://github.com/tstapler/stapler-squad/commit/c747f18ea709c763d1bc51f4f77db36d2a6aa2cd))
* **session:** consolidate driver content-submission to fix unsubmitted review prompts ([b7f47e6](https://github.com/tstapler/stapler-squad/commit/b7f47e6ffad71d6c906f91f9ea08f8278d4b8e12))
* **session:** consolidate liveness-check bug class + worktree-deletion safety guards ([#804](https://github.com/tstapler/stapler-squad/issues/804)) ([da956b4](https://github.com/tstapler/stapler-squad/commit/da956b47798d65b682c0e8dfc2235eaa5061ddec))
* **session:** correlate worktree sessions in unfinished-work and token indexes ([#806](https://github.com/tstapler/stapler-squad/issues/806)) ([0d25041](https://github.com/tstapler/stapler-squad/commit/0d250416ab50e7118f29ed3f5ec60ae894b88684))
* **session:** fork-pressure hysteresis + persistent status banner ([#802](https://github.com/tstapler/stapler-squad/issues/802)) ([6f59a75](https://github.com/tstapler/stapler-squad/commit/6f59a75a4b3d11aff31ab32d07a5dc04d10125c5))
* **session:** migrate frontend/MCP consumers off ambiguous path fields ([#814](https://github.com/tstapler/stapler-squad/issues/814)) ([e5c0229](https://github.com/tstapler/stapler-squad/commit/e5c02299de52aadfe9525748b3410300e20193de))
* **session:** never auto-restore, revive or retry an archived session ([#810](https://github.com/tstapler/stapler-squad/issues/810)) ([c2a30a8](https://github.com/tstapler/stapler-squad/commit/c2a30a8b9f170687c788d183339c2b89543705fc))
* **session:** require IsAlive() alongside HasSession() before reusing tmux session ([#797](https://github.com/tstapler/stapler-squad/issues/797)) ([533118e](https://github.com/tstapler/stapler-squad/commit/533118e71d49ba5637ce96b4f484c10ba2773786))
* **session:** require tmux liveness, not just a pointer, before reusing a session ([#791](https://github.com/tstapler/stapler-squad/issues/791)) ([08c134f](https://github.com/tstapler/stapler-squad/commit/08c134f5bbdbde01530382ddb3e3feb7f60ce1b8))
* **sessions:** stop flagging isolated worktree sessions as workspace peers ([#801](https://github.com/tstapler/stapler-squad/issues/801)) ([fbdf805](https://github.com/tstapler/stapler-squad/commit/fbdf80522aa1f6f99dd7923ca84978cce5fe1db9))
* **session:** stop initTmuxSession's log claiming every session is tmux (BUG-109) ([dd291c6](https://github.com/tstapler/stapler-squad/commit/dd291c6de2dccc8a714a80a4857c30ba7d5a623d))
* **session:** stop resending the initial prompt on a slow-but-successful send ([0b2827f](https://github.com/tstapler/stapler-squad/commit/0b2827ffef1b42a72e4bc67e6b69ce01cdbb137e))
* stop tracking accidentally committed tools/scanner/frontend/node_modules ([#784](https://github.com/tstapler/stapler-squad/issues/784)) ([e2b98aa](https://github.com/tstapler/stapler-squad/commit/e2b98aa2e3c3395c1543e4bd381dc39c13cbfb12))
* **test:** consolidate ambient STAPLER_SQUAD_* env isolation to config, session ([6cbba68](https://github.com/tstapler/stapler-squad/commit/6cbba68fe80d00d267f6314d91cb8bfce921dffb))
* **test:** isolate server/services tests from ambient STAPLER_SQUAD_* env vars ([0ca05b6](https://github.com/tstapler/stapler-squad/commit/0ca05b6b61af55c3aebe277b0370457ad1e0b33a))
* **test:** replace wall-clock wait in TriggerTriage shutdown test with a channel signal ([774d9df](https://github.com/tstapler/stapler-squad/commit/774d9df4cd80ad1b2291bffd70354ebaaad31803))
* **tests:** stop integration test tmux sockets from leaking across restarts ([a6bd813](https://github.com/tstapler/stapler-squad/commit/a6bd813ccf7c11dda7f63f9c9f2f1d1942f1936a))
* **tests:** strengthen useFocusTrap preventDefault assertion, dedupe bug docs ([#760](https://github.com/tstapler/stapler-squad/issues/760)) ([9738fcd](https://github.com/tstapler/stapler-squad/commit/9738fcd02b4facb975cefa6bdee63325776b9925))
* **testutil:** reap orphaned test tmux servers by generic prefix + process scan ([0cb0f33](https://github.com/tstapler/stapler-squad/commit/0cb0f3315ca8edbce2c3cd0d84ee0b3744f3af22))
* **tmux:** sanitize non-ASCII characters in session names ([8d658b8](https://github.com/tstapler/stapler-squad/commit/8d658b808ea7dee491bb54ec5454c157196e9a76))
* **tmux:** stop preconfigureServerBeforeSession masking real retry failures ([#796](https://github.com/tstapler/stapler-squad/issues/796)) ([6692f5a](https://github.com/tstapler/stapler-squad/commit/6692f5abb42753f4cd07f97122169f30489ef2a4))
* **tymux:** derive per-instance TYMUXD_SOCKET_PATH to stop concurrent instances colliding ([ccff554](https://github.com/tstapler/stapler-squad/commit/ccff554d9d3c09b635817ba433a62c165507256d))
* **tymux:** pin install-service to embedded tymuxd, bump to v1.1.0 ([ad889ff](https://github.com/tstapler/stapler-squad/commit/ad889fff6337709a37a64b285190eb9525c60174))
* **tymux:** stuck-daemon eviction (BUG-110), fix real-binary integration tests (BUG-111) ([ebea267](https://github.com/tstapler/stapler-squad/commit/ebea2678ce6c3f399dbcb6f9fbf3f660b5b3dcb0))
* **web-app:** group worktree paths under their repo root in RepoPathInput ([#780](https://github.com/tstapler/stapler-squad/issues/780)) ([7f7ea76](https://github.com/tstapler/stapler-squad/commit/7f7ea766091fcda7420ba1e620077fbc638fa155))
* **web-app:** make SystemBanner dismissible, collapsible, and pageable ([b3e6b42](https://github.com/tstapler/stapler-squad/commit/b3e6b4233b02409b66b196bc78906e5ef4932050))
* **web-app:** show copy/open menu for terminal links on touch devices ([72f7919](https://github.com/tstapler/stapler-squad/commit/72f7919cd01365a6e5e0a6086333ec946fe51742))
* **web-app:** use solid accentText for omnibar workflow slug color ([#807](https://github.com/tstapler/stapler-squad/issues/807)) ([7a941b9](https://github.com/tstapler/stapler-squad/commit/7a941b9b30c44b2dc861f13bf13dee326b732415))


### Performance Improvements

* cut subprocess fork-lock contention from dead-pane retries and per-worktree remote lookups ([#762](https://github.com/tstapler/stapler-squad/issues/762)) ([087d798](https://github.com/tstapler/stapler-squad/commit/087d79887a848b72668cf4f8ce1e9c1a4eed966f))
* **git:** cache HEAD tree hash walk across dirty/staged-changes checks ([4cd1d38](https://github.com/tstapler/stapler-squad/commit/4cd1d384a9ea1bcebb933fd9191ed8e9aa6b8c92))
* **git:** replace per-node IsAncestor walk with single reachable-set pass ([4d8db7d](https://github.com/tstapler/stapler-squad/commit/4d8db7d963b687baf40cac4d44948de88ec0026a))
* **session:** avoid needless exclusive locking in StopController/SetHistoryInfo, fix HistoryFilePath race ([03fc81f](https://github.com/tstapler/stapler-squad/commit/03fc81f2103db8348dc1af08bf25ef09eaf3b4ca))
* **unfinished:** dedupe & fix caching gaps in unfinished-work detection; wire up watch dirs ([#768](https://github.com/tstapler/stapler-squad/issues/768)) ([08fc05b](https://github.com/tstapler/stapler-squad/commit/08fc05b7f78e76ccdc9ce042254df635cbd83567))
* **web-app:** smooth touch drag-select and stop keyboard popping mid-selection ([6bf5dc5](https://github.com/tstapler/stapler-squad/commit/6bf5dc55e7b2efb7ea345ce6455cda2b6bd76ac8))

## [1.53.1](https://github.com/tstapler/stapler-squad/compare/v1.53.0...v1.53.1) (2026-09-09)


### Bug Fixes

* **web-app:** show startup state instead of Disconnected on new sessions ([#756](https://github.com/tstapler/stapler-squad/issues/756)) ([a6ad5d5](https://github.com/tstapler/stapler-squad/commit/a6ad5d52c50dae7ec9e637767a0d306328749538))

## [1.53.0](https://github.com/tstapler/stapler-squad/compare/v1.52.0...v1.53.0) (2026-09-09)


### Features

* **git:** custom go-git worktree lifecycle and three-way merge ([#730](https://github.com/tstapler/stapler-squad/issues/730)) ([0084660](https://github.com/tstapler/stapler-squad/commit/0084660dad9f122c62b8c47ce500388967d35b10))
* **notification-revamp:** backend correctness fixes, rule-reconciliation, and IA reboot ([#738](https://github.com/tstapler/stapler-squad/issues/738)) ([a19bc76](https://github.com/tstapler/stapler-squad/commit/a19bc769b8071fbff81edd6b3d4fd970b49820ed))


### Bug Fixes

* **backlog:** populate worktree data on WatchBacklogItems snapshot/live events ([#733](https://github.com/tstapler/stapler-squad/issues/733)) ([4686d06](https://github.com/tstapler/stapler-squad/commit/4686d063e023ab56fb6fb792700d2ae70b1013a0))
* **ci:** install buf in ux-analysis workflow, unblocking the E2E rebuild step ([#732](https://github.com/tstapler/stapler-squad/issues/732)) ([6c06ebb](https://github.com/tstapler/stapler-squad/commit/6c06ebb29ff54b4f07cd5679eefd17711748f007))
* **git:** native merge dirty-worktree check false-positives on unrelated changes ([#742](https://github.com/tstapler/stapler-squad/issues/742)) ([2588b93](https://github.com/tstapler/stapler-squad/commit/2588b932866e3de63f706850b570dc5331174be8))
* **remote:** isolate SSHClientPool per RemoteService in test mode ([#734](https://github.com/tstapler/stapler-squad/issues/734)) ([193325b](https://github.com/tstapler/stapler-squad/commit/193325bba8c0516b790b2549f6a4a881fdc4e4bd))
* **security:** resolve gosec G204 subprocess-taint findings (13 sites) ([#744](https://github.com/tstapler/stapler-squad/issues/744)) ([cc31acf](https://github.com/tstapler/stapler-squad/commit/cc31acf8c5e57befb91892c800d0d46c6dbe3279))
* **server:** report the port owner when remote-access bind fails with EADDRINUSE ([9c51fc1](https://github.com/tstapler/stapler-squad/commit/9c51fc1b8944b39c0d9e4bcb2bbf43b4e3adb5af))
* **session:** control-mode input ack fallback + session package split analysis ([#737](https://github.com/tstapler/stapler-squad/issues/737)) ([44b0822](https://github.com/tstapler/stapler-squad/commit/44b082222cbd8fa83f5ca30df481636f35b1ea6a))
* **session:** don't revive a Stopped session whose pane process is dead ([#729](https://github.com/tstapler/stapler-squad/issues/729)) ([cc3719b](https://github.com/tstapler/stapler-squad/commit/cc3719b354ffa04ae06f286db07fa5480b97cfb0))
* **session:** recover PermanentlyFailed/Failed sessions with live tmux at boot ([74f2c3a](https://github.com/tstapler/stapler-squad/commit/74f2c3a4b45913ee6b933c0d6e8b82270e19b170))
* **session:** remove status_remap migration, stops corrupting persisted status on restart ([#727](https://github.com/tstapler/stapler-squad/issues/727)) ([341f858](https://github.com/tstapler/stapler-squad/commit/341f8585fa5fe027d32e7f3401f39a2ac92dda10))
* **session:** tmux control-mode input silently dropped + version-mismatch surfacing ([#735](https://github.com/tstapler/stapler-squad/issues/735)) ([1f37495](https://github.com/tstapler/stapler-squad/commit/1f37495f026a879e15abcb59f635840d284d0347))
* **terminal:** coalesce oscillating resize votes into one settled resize ([#728](https://github.com/tstapler/stapler-squad/issues/728)) ([b5dba38](https://github.com/tstapler/stapler-squad/commit/b5dba385e693ff14cade9534b8b1823d69ee92cc))
* **terminal:** generalize resize bounce detection, stop control-mode broadcast from blocking the tmux read loop ([#731](https://github.com/tstapler/stapler-squad/issues/731)) ([b3bec98](https://github.com/tstapler/stapler-squad/commit/b3bec98994b91c079503300db5e0ab2ba8aff488))
* **tmux:** bound SetWindowSize's control-mode attempt to the shared resync budget ([#725](https://github.com/tstapler/stapler-squad/issues/725)) ([41658c3](https://github.com/tstapler/stapler-squad/commit/41658c3700ad90b3f74b1a1e9e29ef8e8fee0dec))
* **tymux:** make the real browser terminal work, not just RPC-level I/O ([#741](https://github.com/tstapler/stapler-squad/issues/741)) ([017ea9f](https://github.com/tstapler/stapler-squad/commit/017ea9f0162a573a6937ad855c60768c1a845f39))
* **tymux:** make the tymux backend actually usable — PTY reader, liveness checks, retry recovery ([#739](https://github.com/tstapler/stapler-squad/issues/739)) ([fa5d4f7](https://github.com/tstapler/stapler-squad/commit/fa5d4f79e40249fd4aaa80ac2b2dc57b52ff04a7))

## [1.52.0](https://github.com/tstapler/stapler-squad/compare/v1.51.0...v1.52.0) (2026-09-07)


### Features

* **backlog:** custom workflow stages, liveness engine, gate evaluation (Milestone 2) ([#700](https://github.com/tstapler/stapler-squad/issues/700)) ([8496f85](https://github.com/tstapler/stapler-squad/commit/8496f85733645e7f7bdace119d45b40f0b9b38de))
* **insights:** per-tool cost attribution, findings panel, session detail route ([#703](https://github.com/tstapler/stapler-squad/issues/703)) ([54d2a6b](https://github.com/tstapler/stapler-squad/commit/54d2a6b857ae3624daf18754a783adfa4a15ab8d))
* **jules:** integrate Google Jules as a dispatch-and-poll session backend ([#674](https://github.com/tstapler/stapler-squad/issues/674)) ([3d085b3](https://github.com/tstapler/stapler-squad/commit/3d085b364340128c0e95a8e589d7f612d1192a82))
* **lifecycle:** session/lifecycle shared package + tymux/tmux migrations ([#720](https://github.com/tstapler/stapler-squad/issues/720)) ([75c64bb](https://github.com/tstapler/stapler-squad/commit/75c64bb2d226e5c3f705636c10a6d0a26f3a8e42))
* **pi-support:** first-class support for the pi coding-agent CLI ([#685](https://github.com/tstapler/stapler-squad/issues/685)) ([487884b](https://github.com/tstapler/stapler-squad/commit/487884bd285ec6476f64c872b4cc7a3283b6bbd2))
* **rollout:** drive stream-hub/tymux defaults from feature flags, not env vars ([d0ab13c](https://github.com/tstapler/stapler-squad/commit/d0ab13c309ddabba9b9f655db3dbe8f26ddee42e))
* **settings:** add Tymux Backend Rollout panel for BackendTymux canary testing ([#699](https://github.com/tstapler/stapler-squad/issues/699)) ([f421e9c](https://github.com/tstapler/stapler-squad/commit/f421e9c00ba0b8b8e95374838fa8d94ffe4690b3))
* **telemetry:** add connection-concurrency metrics for HTTP/1.1 6-connection cap ([#714](https://github.com/tstapler/stapler-squad/issues/714)) ([ff1c57e](https://github.com/tstapler/stapler-squad/commit/ff1c57e643f52335acf9666a8387a1b7aafaa77a))
* **telemetry:** relay browser OpenTelemetry spans through the Go server ([addbd78](https://github.com/tstapler/stapler-squad/commit/addbd782a7d100c4a5971f065a35d9066e40f617))


### Bug Fixes

* **ci:** pin gotestsum version, remove stale registry-validation.yml reference ([#706](https://github.com/tstapler/stapler-squad/issues/706)) ([61acc80](https://github.com/tstapler/stapler-squad/commit/61acc806992ee607efd3ae6fe988487c665a14ae))
* **lint:** suppress 7 pre-existing entfullscan findings with reasons ([#719](https://github.com/tstapler/stapler-squad/issues/719)) ([dc4652a](https://github.com/tstapler/stapler-squad/commit/dc4652ae46e1affa9b2c9bfc958aca976a62e590))
* **log:** mirror workspace-mode/preferred-workspace log-dir priority into log.GetConfigDir ([#694](https://github.com/tstapler/stapler-squad/issues/694)) ([611a02b](https://github.com/tstapler/stapler-squad/commit/611a02bec4556fbd4bf25e5a683d9a9aa79ca088))
* **pi-support:** stderr/rendering fixes, launchCommandBuilder OCP refactor, sshremote flake fix ([#689](https://github.com/tstapler/stapler-squad/issues/689)) ([a440ebc](https://github.com/tstapler/stapler-squad/commit/a440ebce06889eee93a1662ba91b74f3ec6313b9))
* **security:** resolve gosec G104 unhandled-error findings (167 sites) ([#691](https://github.com/tstapler/stapler-squad/issues/691)) ([efd8878](https://github.com/tstapler/stapler-squad/commit/efd88785ac480bf504a619ede5ce886c3931daad))
* **session:** bootstrap new-project worktrees via SessionTypeNewProject, not NewWorktree ([a1ce693](https://github.com/tstapler/stapler-squad/commit/a1ce6930191386a0a823b046e42cb2518bc5e086))
* **session:** check err before changed in PR-discovery pollers ([#692](https://github.com/tstapler/stapler-squad/issues/692)) ([3512669](https://github.com/tstapler/stapler-squad/commit/35126693ff9a07cd8719366218d8c98e5b1cfad0))
* **session:** close remaining Instance field data races (backlog 10fc3913) ([#718](https://github.com/tstapler/stapler-squad/issues/718)) ([d0eb76f](https://github.com/tstapler/stapler-squad/commit/d0eb76fbb9cee7677534ba164da8764f57f15b18))
* **session:** self-heal Instance.Started() in streamViaHub when tmux is alive ([#693](https://github.com/tstapler/stapler-squad/issues/693)) ([032edd0](https://github.com/tstapler/stapler-squad/commit/032edd0e8c751f2319a375048cebf441fcab7d1d))
* **session:** stop endless retry on missing worktree, fix session Logs tab ([#688](https://github.com/tstapler/stapler-squad/issues/688)) ([292b086](https://github.com/tstapler/stapler-squad/commit/292b086e2c728a4ee4b5a86d716f1f193b758745))
* stop dev restart from killing the live service, cancel in-flight RPCs to fix heap growth ([#697](https://github.com/tstapler/stapler-squad/issues/697)) ([19f26e0](https://github.com/tstapler/stapler-squad/commit/19f26e04befa58b33bb5aa8503af4b80356a22bd))
* **streamhub:** force SIGWINCH on the hub's first post-restart resize ([a68d672](https://github.com/tstapler/stapler-squad/commit/a68d672c9bfda7cef56c750d2e4f6b705e74780e))
* **streamhub:** preserve websocket close semantics ([#701](https://github.com/tstapler/stapler-squad/issues/701)) ([1619512](https://github.com/tstapler/stapler-squad/commit/1619512709d76fd76f7517f2763d6d9f57ca7aa0))
* **streamhub:** unblock websocket reads on hub teardown ([#698](https://github.com/tstapler/stapler-squad/issues/698)) ([fa1b94d](https://github.com/tstapler/stapler-squad/commit/fa1b94dc559932247211a36d3fe71efceb5481dc))
* **terminal:** reconnect backoff never escalates — attempt counter always resets to 0 ([#690](https://github.com/tstapler/stapler-squad/issues/690)) ([f603c02](https://github.com/tstapler/stapler-squad/commit/f603c02916e922f3fa0523299781fae58ec1f6fb))
* **tests:** root-cause and fix two flakes in server/services surfaced by reflect-and-fix ([7440c94](https://github.com/tstapler/stapler-squad/commit/7440c941823a951f41076f634447cd45cb74db70))
* **tmux:** stop control-mode backlog from starving resync's shared deadline ([#724](https://github.com/tstapler/stapler-squad/issues/724)) ([d365f5c](https://github.com/tstapler/stapler-squad/commit/d365f5cbd520015e2582773aaa25efa29f4d0cf6))


### Performance Improvements

* cut GitProvider.GetStatus subprocess spawns 8→4, widen repo cache budget ([#695](https://github.com/tstapler/stapler-squad/issues/695)) ([8c74ede](https://github.com/tstapler/stapler-squad/commit/8c74ede9e3d747338093f8c6bbf95d0ee630edab))

## [1.51.0](https://github.com/tstapler/stapler-squad/compare/v1.50.0...v1.51.0) (2026-09-03)


### Features

* **orphan-sweep:** make orphaned-tmux reconciliation periodic, not startup-only ([326d285](https://github.com/tstapler/stapler-squad/commit/326d285e06bc0f54cdec71c4ff36746fd69084b3))
* **session/unfinished:** add gitCmd read-only command helper ([0e580cb](https://github.com/tstapler/stapler-squad/commit/0e580cb483e4605a1734b16083016c0f22827980))


### Bug Fixes

* **async-session-creation:** close /sdd:6-verify review findings ([c7229dc](https://github.com/tstapler/stapler-squad/commit/c7229dc5f4da179808a65e95f3eea7d9beefeb73))
* **async-session-creation:** stop the whole session list from hiding on a mutation error, fix flaky Cancel-button a11y test ([522cd06](https://github.com/tstapler/stapler-squad/commit/522cd0673520a43c0cb07077d77dc89b7e225d08))
* **auth:** resolve passkey rpID hostnames via known nameservers directly ([0d798f8](https://github.com/tstapler/stapler-squad/commit/0d798f85003c9a66512c9e1e802e6280dabb3623))
* **backlog:** give restarted work sessions a grace window before tombstoning ([46d1bd5](https://github.com/tstapler/stapler-squad/commit/46d1bd56563e21d863ed228c54b3dddecff4af96))
* **backlog:** stop Sessions list from disappearing on live updates ([#681](https://github.com/tstapler/stapler-squad/issues/681)) ([81e6b17](https://github.com/tstapler/stapler-squad/commit/81e6b17a60aef219eb7b92e336ac409459508833))
* **ci:** give web-lint job full checkout history so file-scoped diff works ([0daa822](https://github.com/tstapler/stapler-squad/commit/0daa82240f96aae38180882f95d31e3786fd25c7))
* **deps:** bump go-git/go-billy/grpc/Go toolchain to close 20 reachable vulns ([#675](https://github.com/tstapler/stapler-squad/issues/675)) ([bbe294d](https://github.com/tstapler/stapler-squad/commit/bbe294df031e0a1b6273b28ce29da3f4d52a5de1))
* **detection:** recognize current auto-mode footer for WaitingForAgent ([#678](https://github.com/tstapler/stapler-squad/issues/678)) ([7335c2d](https://github.com/tstapler/stapler-squad/commit/7335c2d7629ed8a06cf30c52956745ef159b5a89))
* **e2e:** stop notification interference and missing timeout flaking BUG-097 a11y test ([#683](https://github.com/tstapler/stapler-squad/issues/683)) ([477ea7d](https://github.com/tstapler/stapler-squad/commit/477ea7db6ad1ba2e6c12c2739424d5f509df130d))
* **log:** add injectable slog seam to stop test log-buffer races ([#672](https://github.com/tstapler/stapler-squad/issues/672)) ([a4cae21](https://github.com/tstapler/stapler-squad/commit/a4cae21aa59a315d9264ce84ff21581bff78a44d))
* **omnibar:** make footer reachable via scroll when Advanced Options expanded ([#632](https://github.com/tstapler/stapler-squad/issues/632)) ([b6df198](https://github.com/tstapler/stapler-squad/commit/b6df198dd7152dbf1e64a6a29f217426d3b335a7))
* **security:** resolve 8 critical/high-severity gosec findings ([#676](https://github.com/tstapler/stapler-squad/issues/676)) ([5e0ef86](https://github.com/tstapler/stapler-squad/commit/5e0ef86bfec1d3249ab21376c06db9beb52d2dc4))
* **security:** resolve gosec G115 integer-overflow findings (211 sites) ([#682](https://github.com/tstapler/stapler-squad/issues/682)) ([bf8afc7](https://github.com/tstapler/stapler-squad/commit/bf8afc7438e913500967d0053642f676a5891f6a))
* **security:** resolve gosec G304 path-traversal findings (96 sites) ([#679](https://github.com/tstapler/stapler-squad/issues/679)) ([10f8dff](https://github.com/tstapler/stapler-squad/commit/10f8dffc484bd158412dbb24205e0cc41767499c))
* **security:** tighten gosec G301/G302/G306 file-permission findings ([#677](https://github.com/tstapler/stapler-squad/issues/677)) ([c6395b4](https://github.com/tstapler/stapler-squad/commit/c6395b430640fa7adb3db1d35c4c8cb2dad4971b))
* **session-retention:** stop archived/backlog sessions from leaking forever ([25cf4e1](https://github.com/tstapler/stapler-squad/commit/25cf4e17d4ada7efceb4a9c3b399a40e30cfa81b))
* **session:** check err before changed in PR-discovery pollers ([#673](https://github.com/tstapler/stapler-squad/issues/673)) ([7fe0e70](https://github.com/tstapler/stapler-squad/commit/7fe0e703f64357a5963878ef3640a4e2211ee27e))
* **session:** read Instance.Path via lock-free Snapshot(), not the raw field ([e0fa72c](https://github.com/tstapler/stapler-squad/commit/e0fa72c6be7e1d643e886e2e2a3f5efae953bee3))
* **session:** route SetWindowSize through the started-actor readiness gate ([ec75f70](https://github.com/tstapler/stapler-squad/commit/ec75f707d0cc58cabf25b037c19f463fc70d025e))
* **streamhub:** fix input-not-showing bugs — actor readiness gate, control-mode restart, override key, and wire framing ([bdf3ad6](https://github.com/tstapler/stapler-squad/commit/bdf3ad6259072a7c59661db5a2aac6aa59345311))
* **terminal:** clear loading-content spinner on stream error ([9062479](https://github.com/tstapler/stapler-squad/commit/9062479dc4c3843b02e0004b049b386847b9c813))
* **ui:** wrap long path names in PathCompletionDropdown instead of truncating ([4e04a3c](https://github.com/tstapler/stapler-squad/commit/4e04a3c7a2299d6c95bc720856c3de5d23bf23bc))


### Performance Improvements

* fix CPU/allocation hotspots from live profiling + entfullscan static check ([#680](https://github.com/tstapler/stapler-squad/issues/680)) ([d04c184](https://github.com/tstapler/stapler-squad/commit/d04c1846969673c3974895ba7718dc61e8e05ce6))

## [1.50.0](https://github.com/tstapler/stapler-squad/compare/v1.49.0...v1.50.0) (2026-08-30)


### Features

* **backlog:** PR deep links and import dedup with progress ([#663](https://github.com/tstapler/stapler-squad/issues/663)) ([ccabdf0](https://github.com/tstapler/stapler-squad/commit/ccabdf05da0128ac99d37405272cb0dd5441e8dd))
* **session:** configurable retry backoff for crashed/stalled sessions ([#664](https://github.com/tstapler/stapler-squad/issues/664)) ([b7eab44](https://github.com/tstapler/stapler-squad/commit/b7eab4476ea9604dca730e0dc032c3ac9410badb))


### Bug Fixes

* **backlog:** trap keyboard focus in modal dialogs ([#665](https://github.com/tstapler/stapler-squad/issues/665)) ([876c786](https://github.com/tstapler/stapler-squad/commit/876c7866b9c15311c89dc8dbc913ae794a2e3142))
* **web-app:** stop flow-control-stress.test.ts full-suite timeout flake ([#660](https://github.com/tstapler/stapler-squad/issues/660)) ([6046f8c](https://github.com/tstapler/stapler-squad/commit/6046f8c02fcbfc11d3d80331b8c966a79d7640fa))

## [1.49.0](https://github.com/tstapler/stapler-squad/compare/v1.48.0...v1.49.0) (2026-08-29)


### Features

* **board:** board/kanban view toggle for sessions ([#644](https://github.com/tstapler/stapler-squad/issues/644)) ([9643938](https://github.com/tstapler/stapler-squad/commit/9643938945b8745458dd41d38c5fa3763e762a20))
* **detection:** use OSC title spinner/idle glyphs as high-priority status signals ([#654](https://github.com/tstapler/stapler-squad/issues/654)) ([abc2973](https://github.com/tstapler/stapler-squad/commit/abc29735ff864cd39ebb8c7b7c1911f0c05671f1))
* **install-service:** persist operator env vars across redeploys ([#618](https://github.com/tstapler/stapler-squad/issues/618)) ([284c62f](https://github.com/tstapler/stapler-squad/commit/284c62fa876afa66608c9ec3b2b2cdf349675d28))
* **lint:** add new-code-only Go duplication gate (dupl) + advisory web jscpd ([b61ea13](https://github.com/tstapler/stapler-squad/commit/b61ea1355f3fed3360a1aa4ce47be4d35a98e5ca))
* **logs:** parse JSON log lines and add a Patterns view ([#630](https://github.com/tstapler/stapler-squad/issues/630)) ([630a4e1](https://github.com/tstapler/stapler-squad/commit/630a4e1f5cdf3cdc58b0ac002bc42b41bebc2799))
* **notifications:** add MemoryPressureNotifier for cgroup memory ceiling warnings ([2e404ab](https://github.com/tstapler/stapler-squad/commit/2e404abc7c07937c7a14b87ba79d2f8596109335))
* **otel:** add opt-in compile-time auto-instrumentation build (otelc) ([#607](https://github.com/tstapler/stapler-squad/issues/607)) ([9389462](https://github.com/tstapler/stapler-squad/commit/9389462438cbb554c81aea1f1d11702c747bf193))
* restart with a compressed handoff summary ([#612](https://github.com/tstapler/stapler-squad/issues/612)) ([ab40c38](https://github.com/tstapler/stapler-squad/commit/ab40c38cf5431a620bb690411d3c9c44c27a6bbd))
* **review-queue:** add exclude filters, search, and responsive layout ([#598](https://github.com/tstapler/stapler-squad/issues/598)) ([6836ebf](https://github.com/tstapler/stapler-squad/commit/6836ebf14c55b1f03098a84d5a6eabbadcfbf97e))
* **services:** steer active sessions with PR-fix context instead of skipping respawn ([#645](https://github.com/tstapler/stapler-squad/issues/645)) ([bab20ea](https://github.com/tstapler/stapler-squad/commit/bab20ea530910908a96c10aa1a9b112d179f0776))
* **streamhub:** add a live global override toggle, no restart required ([b67f7f4](https://github.com/tstapler/stapler-squad/commit/b67f7f40fae3a3536f06cbad93eb6084ee7b3d99))
* **streamhub:** flip global default to on, matching control-mode convention ([4acdc6b](https://github.com/tstapler/stapler-squad/commit/4acdc6bf7d1265e2d35abf3781b76f25ee02d69a))
* **telemetry:** export cgroup memory metrics via OpenTelemetry ([874c6a5](https://github.com/tstapler/stapler-squad/commit/874c6a51a594308e0507c418b89a029db95f008f))
* **terminal:** default terminal:resync-exec-gate-fast-lane to on ([8ccec1a](https://github.com/tstapler/stapler-squad/commit/8ccec1a78b60e4e8731dadea805d2029b33895fe))
* **terminal:** watch the event bus for instance-started instead of polling ([dcfc9ed](https://github.com/tstapler/stapler-squad/commit/dcfc9ed9c419fa572d2d0c1520c81dc9ef6a876f))
* **tymux:** bundle, supervise, and make selectable the tymux backend ([#635](https://github.com/tstapler/stapler-squad/issues/635)) ([17b81a6](https://github.com/tstapler/stapler-squad/commit/17b81a64ec156d331eb195ef56c3f14972adb322))
* **vcs-widget:** redesign session VCS tab with commit history, checks, and reviews ([#649](https://github.com/tstapler/stapler-squad/issues/649)) ([7a95862](https://github.com/tstapler/stapler-squad/commit/7a9586221ac02f02f74a8e4b29b9d69ec767d4ab))
* **webhooks:** react to check_run/workflow_run/pull_request_review/issue_comment events ([#628](https://github.com/tstapler/stapler-squad/issues/628)) ([15702ae](https://github.com/tstapler/stapler-squad/commit/15702ae95d8383a2bb75fe172d420bb803456890))


### Bug Fixes

* **auth,executor:** dynamic WebAuthn RPID registration + Wait() race fix ([#626](https://github.com/tstapler/stapler-squad/issues/626)) ([03f31de](https://github.com/tstapler/stapler-squad/commit/03f31de50d4b8a04ea638ad0c17c3a499d01cc7f))
* **auth:** harden WebAuthn rpID trust model ([b18a689](https://github.com/tstapler/stapler-squad/commit/b18a6899559478b2502ce972c45e92a880196507))
* **auth:** harden WebAuthn rpID trust model ([e4c7cbc](https://github.com/tstapler/stapler-squad/commit/e4c7cbc582996a3778790d379cff5a489d455a27))
* **backlog:** restore focus to trigger element on modal close ([#641](https://github.com/tstapler/stapler-squad/issues/641)) ([63e283c](https://github.com/tstapler/stapler-squad/commit/63e283c65d9c4838be5b8ee06eff7f52feb45fb9))
* **ci:** stop required checks from permanently blocking path-irrelevant PRs ([#619](https://github.com/tstapler/stapler-squad/issues/619)) ([53655ed](https://github.com/tstapler/stapler-squad/commit/53655ed2552b410e0817144156a3ffa2616680ab))
* **ci:** stop the ESLint step failing on every direct push to main ([b5a200e](https://github.com/tstapler/stapler-squad/commit/b5a200ea6b9fa0a3acfad1e3c82a9c99b38c9e4b))
* **config:** prune orphaned test-&lt;pid&gt; dirs left by go test runs ([06140aa](https://github.com/tstapler/stapler-squad/commit/06140aa64422eaeb8f1edaf1ee7d4f71a73f47dd))
* **github:** derive omnibar enterprise-host detection from persisted keychain, not live cache ([4d2c16d](https://github.com/tstapler/stapler-squad/commit/4d2c16ddfd4435c470bdbcb5e1427b0a6c99be18))
* **log:** reduce log volume and add per-package log levels ([#627](https://github.com/tstapler/stapler-squad/issues/627)) ([495988f](https://github.com/tstapler/stapler-squad/commit/495988f29f25afd9716dd86380cf9d832ccbab2a))
* **log:** scope GetConfigDir to STAPLER_SQUAD_INSTANCE like config package ([#655](https://github.com/tstapler/stapler-squad/issues/655)) ([abb71b9](https://github.com/tstapler/stapler-squad/commit/abb71b99ddb80b87cd60056d326af92df29adea7))
* **perf:** stop background sweeps from pegging a CPU core and causing input lag ([#620](https://github.com/tstapler/stapler-squad/issues/620)) ([a0d5d5d](https://github.com/tstapler/stapler-squad/commit/a0d5d5dfb9c729d2734d1c22a621d6784bdaa11c))
* **perf:** stop gitignore-matcher rebuild on every commit ([#622](https://github.com/tstapler/stapler-squad/issues/622)) ([1c88409](https://github.com/tstapler/stapler-squad/commit/1c88409daf5f5ffd39fe3190c026fd03ebec606f))
* **registry:** consolidate proto enumeration in scanner tooling, wire headless.proto ([#642](https://github.com/tstapler/stapler-squad/issues/642)) ([b2dc926](https://github.com/tstapler/stapler-squad/commit/b2dc926185d31957c422d25f4fa23e7860255c02))
* **registry:** glob proto enumeration in scanner tooling, wire headless.proto ([#636](https://github.com/tstapler/stapler-squad/issues/636)) ([5ed55c3](https://github.com/tstapler/stapler-squad/commit/5ed55c383d4ab5964890a41b502f149758b4a995))
* **review-gate:** compute diff/base against item's own worktree, not shared repoPath ([#634](https://github.com/tstapler/stapler-squad/issues/634)) ([3a10d4d](https://github.com/tstapler/stapler-squad/commit/3a10d4d28d3f4e7e931788d9984f537e7fc0a866))
* **review-queue:** stack action buttons on mobile, add bulk skip ([#656](https://github.com/tstapler/stapler-squad/issues/656)) ([48403e8](https://github.com/tstapler/stapler-squad/commit/48403e8cd9d9d91b6bced1de9a778fd23a12ea8a))
* **server,session,config:** close fixed-tmp-filename write races surfaced by flaky-test triage ([#653](https://github.com/tstapler/stapler-squad/issues/653)) ([503116c](https://github.com/tstapler/stapler-squad/commit/503116c70fe7a521471bb6b79bfae1efa36a8fce))
* **server:** thread request ctx through handlers that discarded it for context.Background() ([e62d24b](https://github.com/tstapler/stapler-squad/commit/e62d24b19632494e27cef2bd233720c67bebae17))
* **service:** raise cgroup MemoryHigh/MemoryMax from 60%/80% to 80%/90% ([2af14ab](https://github.com/tstapler/stapler-squad/commit/2af14ab4f4e00122132fe59212b2765111f6e3e3))
* **session/git:** replace stderr matching with ground-truth re-query in worktree self-heal ([#615](https://github.com/tstapler/stapler-squad/issues/615)) ([ee17162](https://github.com/tstapler/stapler-squad/commit/ee17162ce82cf4fa53b69121895111b4d67ebaed))
* **session:** archive sessions not resident in the live poller ([#623](https://github.com/tstapler/stapler-squad/issues/623)) ([cd8ab5f](https://github.com/tstapler/stapler-squad/commit/cd8ab5f1bf62a02fba45035d276e3f77a078c093))
* **session:** close session-completion-summary e2e flake (grace period, exit race, UpdatedAt) ([#603](https://github.com/tstapler/stapler-squad/issues/603)) ([beee6d0](https://github.com/tstapler/stapler-squad/commit/beee6d0f2fb14086e137307f7726fc17aaf00b14))
* **session:** let report_duplicate claims reach a real reviewer instead of auto-FAIL ([#625](https://github.com/tstapler/stapler-squad/issues/625)) ([14c5abb](https://github.com/tstapler/stapler-squad/commit/14c5abb7a5e9a9ee5ccb3f72563acb82ae7e4400))
* **streamhub:** bound resize I/O with a caller-derived, cancelable deadline ([26cd3c4](https://github.com/tstapler/stapler-squad/commit/26cd3c407ed0d1593af9c0df13060565b73ef317))
* **streamhub:** bound withCursorSync's cursor lookup, fix a leak it exposed ([8c7b668](https://github.com/tstapler/stapler-squad/commit/8c7b668aa8ed150127a8f49ede1c8c8afa0c27de))
* **streamhub:** don't tear down the hub when a session is still cold-starting ([37161b5](https://github.com/tstapler/stapler-squad/commit/37161b575cb41b11ccde9bc64f7c4fa7451093f6))
* **streamhub:** restart the output pump when a torn-down hub reactivates ([9c604da](https://github.com/tstapler/stapler-squad/commit/9c604daccbe65dbf1bf165fa529002f16d443b76))
* **streamhub:** resubscribe to control-mode output after a mid-session crash/restart ([382c8e1](https://github.com/tstapler/stapler-squad/commit/382c8e1e46995fae39afc85ba8ea67a7601107ff))
* **streamhub:** stop broadcasting unprepared terminal snapshots on resize ([d2b06c3](https://github.com/tstapler/stapler-squad/commit/d2b06c31823c303f11e0644c252f1acb5b5d94cc))
* **telemetry:** resolve semconv schema-URL conflict in resource.Merge ([#651](https://github.com/tstapler/stapler-squad/issues/651)) ([c213548](https://github.com/tstapler/stapler-squad/commit/c2135485e3872f9651d711455f1976bd87f50672))
* **telemetry:** stop OTLP metrics export exceeding gRPC max message size ([#646](https://github.com/tstapler/stapler-squad/issues/646)) ([fc7b5fc](https://github.com/tstapler/stapler-squad/commit/fc7b5fcc84d97f137bd6da217dc269c26d62e5e8))
* **terminal:** bound resync fast-lane subprocess calls to under the client's watchdog ([eec06df](https://github.com/tstapler/stapler-squad/commit/eec06dff5f75f9a380ec02844dbacc9ca4593bae))
* **terminal:** send initial snapshot even when the pane is genuinely empty ([c70f641](https://github.com/tstapler/stapler-squad/commit/c70f641a7e48e516bc3c928eddfd8e3b1e6404dd))
* **terminal:** stop silently dropping mid-stream resync write errors ([d362a6c](https://github.com/tstapler/stapler-squad/commit/d362a6c476da0ec6add1b3ea944cafad67ca9273))
* **terminal:** wait for a concurrently-starting instance before attaching a hub ([aeae264](https://github.com/tstapler/stapler-squad/commit/aeae2648b8ba42f5872a552accc12f3a15a458b6))
* **tests:** resolve flaky test failures across services, session, and headless packages ([#595](https://github.com/tstapler/stapler-squad/issues/595)) ([8f96a44](https://github.com/tstapler/stapler-squad/commit/8f96a44abc07602aa6a3aa1bdbc81b69fde82d4b))
* **test:** use short temp dir for AF_UNIX socket paths on macOS ([#617](https://github.com/tstapler/stapler-squad/issues/617)) ([a09f002](https://github.com/tstapler/stapler-squad/commit/a09f0029d008fc792b14fc221de91465df9e55e6))
* **web-app:** memoize useGitHubIssuePicker's localRepos selector ([e46622a](https://github.com/tstapler/stapler-squad/commit/e46622a75cfb741d18858d78debf463d2cc953c3))
* **web-app:** send Connect-Timeout-Ms on every RPC through the shared transport ([62058e7](https://github.com/tstapler/stapler-squad/commit/62058e7114bb8b9aede5840adbb8e42ddd646d05))
* **webauthn:** don't fall back to a bare IP when all boot-time hostnames fail DNS re-verification ([22d24b1](https://github.com/tstapler/stapler-squad/commit/22d24b1e26161dd9c10369dbc1a920e2fc5575cb))

## [1.48.0](https://github.com/tstapler/stapler-squad/compare/v1.47.0...v1.48.0) (2026-08-23)


### Features

* **session/tymux:** add reconnect loop with backoff, resync, and daemon-restart detection (Epic 2.5) ([46ac1d7](https://github.com/tstapler/stapler-squad/commit/46ac1d71f82e1243234e6a42b8dce03509ee7af1))
* **session/tymux:** implement CellSGRRenderer for CapturePaneContent (Epic 2.6) ([eb82dfc](https://github.com/tstapler/stapler-squad/commit/eb82dfcf97394e5a70a07e7235f5be09f80d89ea))
* **session/tymux:** implement lifecycle, capture, and introspection methods (Epic 2.2) ([984609d](https://github.com/tstapler/stapler-squad/commit/984609d5d21066d28a28abb9e75ac5904509e3b5))
* **session/tymux:** open standing Attach stream with client-side fan-out (Epic 2.3) ([e68c4d4](https://github.com/tstapler/stapler-squad/commit/e68c4d4e922d3796cd622ca2c484dd8e29cca4a1))
* **session/tymux:** wire resize and fire-once exit-status callback (Epic 2.4) ([2ec2244](https://github.com/tstapler/stapler-squad/commit/2ec224445da802323b55b8f13918eca148e9322c))
* **session:** add TymuxBackend skeleton with per-session backend selection (Epic 2.1) ([acbbd57](https://github.com/tstapler/stapler-squad/commit/acbbd57273d19d8b5271372bf92666d6d160e01b))
* **web-app:** adopt ConnectRPC-native streaming for WatchSessions/WatchReviewQueue on TLS listener ([#605](https://github.com/tstapler/stapler-squad/issues/605)) ([9316ad9](https://github.com/tstapler/stapler-squad/commit/9316ad99893ff86856d2409bde499e8003ba0281))
* **web-app:** wire stream-hub rollout controls into the Feature Flags page ([19f92f5](https://github.com/tstapler/stapler-squad/commit/19f92f51f7d3dd73f22305ef812af83ccf47a5da))


### Bug Fixes

* **ci:** replace broken tymux sibling-checkout with plain git clone ([#604](https://github.com/tstapler/stapler-squad/issues/604)) ([deda08c](https://github.com/tstapler/stapler-squad/commit/deda08c594ae3cb34381c2964e532f3071bb220a))
* **ci:** use git clone instead of actions/checkout for the tymux sibling directory (Phase 6 fixes) ([b0a5387](https://github.com/tstapler/stapler-squad/commit/b0a53877a5269e6332f6ef92112ea111fc725d1e))
* **lint:** fix depguard files: glob bug hiding no_server_in_core/no_ent_in_services ([#608](https://github.com/tstapler/stapler-squad/issues/608)) ([a624930](https://github.com/tstapler/stapler-squad/commit/a624930879ba47730c1d6feccbbffc082e9645b1))
* **log:** stop defaulting to DEBUG on every boot, wire slog to the runtime level ([8414b42](https://github.com/tstapler/stapler-squad/commit/8414b4252de90dd9169bce0b77a3ad874239c252))
* **session/tymux:** close Phase 5 spec-compliance gaps ([f498c6b](https://github.com/tstapler/stapler-squad/commit/f498c6b21e80129f5d9ab84d27e596afb51acfa6))
* **session/tymux:** stop misclassifying clean exit as daemon restart, make reconnect-path calls interruptible (Phase 6 fixes) ([477eacd](https://github.com/tstapler/stapler-squad/commit/477eacd6af5a6f8f20b8ba00e41244732e0c84bc))
* **session/tymux:** thread context cancellation and preserve unreachable-vs-dead distinction in IsAlive (Phase 6 fixes) ([7cd632a](https://github.com/tstapler/stapler-squad/commit/7cd632a1ef6293b61ba52d8f3d1d0aeb3e02ce7a))
* **session:** bump UpdatedAt on status transitions so the frontend sees them ([#601](https://github.com/tstapler/stapler-squad/issues/601)) ([704f9c1](https://github.com/tstapler/stapler-squad/commit/704f9c1e879cc0b5ed69e6fa463fc77260405c20))
* **session:** durable signal + badge for lost-history cold restore ([#609](https://github.com/tstapler/stapler-squad/issues/609)) ([360d845](https://github.com/tstapler/stapler-squad/commit/360d845a0f813886aec2bdaf799186b0f6b1acb1))
* **session:** resolve worktree-path RepoPath to the main repo before anchoring ([1be9d69](https://github.com/tstapler/stapler-squad/commit/1be9d69104fe616e860ed8883d3ba358bc640699))
* **session:** stop backlog worktrees from silently branching off ambient HEAD ([43be584](https://github.com/tstapler/stapler-squad/commit/43be58416e3dcad5ed2b402e15cc54fcecef8930))
* **tmux:** eliminate goroutine leak from uncancellable capture-pane calls ([#597](https://github.com/tstapler/stapler-squad/issues/597)) ([47083ea](https://github.com/tstapler/stapler-squad/commit/47083ea7abe6df646afb72433be2261d033df98d))
* **web-app:** make /settings/features scroll on mobile ([aeeda53](https://github.com/tstapler/stapler-squad/commit/aeeda53aab47a364373349159d0c56cb9559b740))
* **web-app:** show linked backlog item on every session tab, scope workspace peers to literal path ([ab511c4](https://github.com/tstapler/stapler-squad/commit/ab511c42b07ef358f05dce33f7ad8cd8aa1be83f))

## [1.47.0](https://github.com/tstapler/stapler-squad/compare/v1.46.0...v1.47.0) (2026-08-22)


### Features

* **backlog:** add --list-known-hosts CLI command and registry observability logging ([d03cea4](https://github.com/tstapler/stapler-squad/commit/d03cea4a111d2b2dcc4459918f9936c9f45e0863))
* **backlog:** add gossip-based Workspace Host Registry (ADR-002) ([22299f7](https://github.com/tstapler/stapler-squad/commit/22299f702a0f136f5c0cd0100a8feeaf81f30ad8))
* **backlog:** add Linux ssq:// OS scheme registration and --open-url ([f762236](https://github.com/tstapler/stapler-squad/commit/f762236f3c1daa6a71f6ab0a2159c984c49bed0d))
* **backlog:** add ssq:// deep-link parsing and resolve UI surfaces ([d41af92](https://github.com/tstapler/stapler-squad/commit/d41af92c834fb1edc85fc0bb19c65e4887432473))
* **backlog:** add type-prefixed ULID BacklogItemID with additive migration ([3bb1ede](https://github.com/tstapler/stapler-squad/commit/3bb1ede74272dc9cf104566b4f97481e8e68ffa8))
* **headless:** require an explicit cost sink on every CallBlocking call ([#587](https://github.com/tstapler/stapler-squad/issues/587)) ([c14bf5e](https://github.com/tstapler/stapler-squad/commit/c14bf5e02a8708f3386bc873387f6383232b08b3))
* **mcp:** allow report_duplicate to archive unclaimed backlog items directly ([#589](https://github.com/tstapler/stapler-squad/issues/589)) ([bef2d40](https://github.com/tstapler/stapler-squad/commit/bef2d408df559176d57ce7ecf1b0d7b50506e0b5))
* **mcp:** link_session_to_item and get_linked_item backlog tools ([#586](https://github.com/tstapler/stapler-squad/issues/586)) ([06a9582](https://github.com/tstapler/stapler-squad/commit/06a95828f32afb3b0b91e9d805b90dbfcf7a2d71))
* one-click PR creation from session diff ([#580](https://github.com/tstapler/stapler-squad/issues/580)) ([59fa980](https://github.com/tstapler/stapler-squad/commit/59fa9806a39200225d47f921178519a621245ccd))
* **rules:** dynamic claude-settings rule reload without restart ([#538](https://github.com/tstapler/stapler-squad/issues/538)) ([4f40302](https://github.com/tstapler/stapler-squad/commit/4f40302eb50b188e22784248c52e9e243c2d8b82))
* **ssh-remote-workspaces:** SSH remote workspace support ([#571](https://github.com/tstapler/stapler-squad/issues/571)) ([ff4830c](https://github.com/tstapler/stapler-squad/commit/ff4830cbda0d82134a63bbf612eca3d6d02abd88))
* **streamhub:** add batch window and cross-subscriber sequencing ([c4fa026](https://github.com/tstapler/stapler-squad/commit/c4fa026b8d3c678825a2ecf8d2ae387c5383eb39))
* **streamhub:** add core types and Transport interface ([3818c35](https://github.com/tstapler/stapler-squad/commit/3818c35e6ef27b5ced5d9907a15ec37ab5ffc8be))
* **streamhub:** add in-memory transport and failure-mode test suite ([12664c0](https://github.com/tstapler/stapler-squad/commit/12664c0fd07fd1fe4a10a7d3ba9c164245450f4e))
* **streamhub:** add resize negotiation and owned capture pipeline ([40e20db](https://github.com/tstapler/stapler-squad/commit/40e20db8fa8d4d3bed56def7330f32859e1476e5))
* **streamhub:** add rollout mechanics and rollback rehearsal gate ([2c786ea](https://github.com/tstapler/stapler-squad/commit/2c786ea4150313dd999ac9607f1c681339c19126))
* **streamhub:** add sticky per-session StreamPath resolution ([bbb69a8](https://github.com/tstapler/stapler-squad/commit/bbb69a83b69f2e54dd92e05db5f5afd146916e00))
* **streamhub:** add structured observability and OverlapInvariant ([b8f1b3c](https://github.com/tstapler/stapler-squad/commit/b8f1b3c6a501c5c77f0d34f4baf62b7ca2275450))
* **streamhub:** add subscriber lifecycle, fan-out, and hub teardown ([dde5c5a](https://github.com/tstapler/stapler-squad/commit/dde5c5a1606fa095c0621824b945071956939568))
* **streaming:** add connection-count indicator UI ([00785f1](https://github.com/tstapler/stapler-squad/commit/00785f1b8eaa7a734b3d55994561b915f696d104))
* **streaming:** add ExternalTmuxStreamerTransport for the real ssq-mux path ([0ee2f58](https://github.com/tstapler/stapler-squad/commit/0ee2f58d0cc70ca9a79679668c074bfed34a324a))
* **streaming:** add ssq-mux output-only Transport adapter ([e8172fb](https://github.com/tstapler/stapler-squad/commit/e8172fbe08c90a69c6aacaf90a54d73e0291e6f0))
* **streaming:** add WebSocketTransport and hub-owned path (flagged off) ([a04075c](https://github.com/tstapler/stapler-squad/commit/a04075cee9e321fd39979345e8b7d754d4e8e7f7))
* **streaming:** attach ssq-mux MuxTransport to hub-owned sessions ([604a69b](https://github.com/tstapler/stapler-squad/commit/604a69b2b50bf4a3218807532c245aa2d3642795))


### Bug Fixes

* **a11y:** darken clean theme primary token to meet WCAG AA contrast ([#584](https://github.com/tstapler/stapler-squad/issues/584)) ([d41f3b0](https://github.com/tstapler/stapler-squad/commit/d41f3b06241e135234f831538b8402cb6587d436))
* **backlog:** add cold-retry heartbeat so parked remediation rows self-heal ([#572](https://github.com/tstapler/stapler-squad/issues/572)) ([70558c6](https://github.com/tstapler/stapler-squad/commit/70558c69b6cd07f4c96616bebaa4d96e6ae0d16c))
* **backlog:** close SSRF and query-injection gaps in deep-link handoff ([3aa6732](https://github.com/tstapler/stapler-squad/commit/3aa6732871075c96182be94ed87d6a44f426c0a5))
* **backlog:** dial peers over HTTPS with a scheme, fixing non-functional gossip/liveness ([7ae758a](https://github.com/tstapler/stapler-squad/commit/7ae758a069314c688d8300799d1e4ea62f9b60bc))
* **backlog:** expose public_id on BacklogItemSummary, fixing stale UUID display ([b1da171](https://github.com/tstapler/stapler-squad/commit/b1da171065abfb02f90746afd59f1c4a8e301bcf))
* **backlog:** populate allowedTransitions in ListBacklogItems DTO ([#585](https://github.com/tstapler/stapler-squad/issues/585)) ([f3945ed](https://github.com/tstapler/stapler-squad/commit/f3945ed4135b87eef9ca72f711ced44b1077ee1e))
* **backlog:** wire up registry-backed deep-link host resolver (Story 3.3) ([ec33700](https://github.com/tstapler/stapler-squad/commit/ec33700432634447883e3ddc7fffc20b94ea0c99))
* **fmt:** gofmt two files left unformatted by recent backlog changes ([#567](https://github.com/tstapler/stapler-squad/issues/567)) ([953d8c4](https://github.com/tstapler/stapler-squad/commit/953d8c4a3dae11d299752b5f60d1a4ca6e6efe65))
* **github:** distinguish no-token from rate-limit-exhausted errors ([#575](https://github.com/tstapler/stapler-squad/issues/575)) ([10c055b](https://github.com/tstapler/stapler-squad/commit/10c055b8f4b03e1d5e591d27c81adadc44337006))
* **gogitstore:** use CommandContextPG for fuzz-seed git subprocess ([#590](https://github.com/tstapler/stapler-squad/issues/590)) ([63cb9b3](https://github.com/tstapler/stapler-squad/commit/63cb9b39739ff5bd9292e0adf6806b07d4467ea2))
* **health:** avoid redundant IsAlive() call in checkSingleSession ([#592](https://github.com/tstapler/stapler-squad/issues/592)) ([be171b4](https://github.com/tstapler/stapler-squad/commit/be171b4957c98b97d96f407cd81a6c9ff572dd78))
* **log:** eliminate data race on global logger swap ([#576](https://github.com/tstapler/stapler-squad/issues/576)) ([320bd5f](https://github.com/tstapler/stapler-squad/commit/320bd5fde071e5769a83bbeee164265d927b332e))
* **mcp:** call log.InfoLog() instead of referencing it as a value ([4853ae0](https://github.com/tstapler/stapler-squad/commit/4853ae0c4a09f534b62fba9e9f165026f5e9c905))
* **mcp:** disambiguate ITEM_NOT_FOUND vs PERMISSION_DENIED for backlog link checks ([#581](https://github.com/tstapler/stapler-squad/issues/581)) ([f9bf813](https://github.com/tstapler/stapler-squad/commit/f9bf81359805a8122fec050a3d04dd7c1f2debc1))
* **mux:** close scheduling races in flaky mux tests ([#596](https://github.com/tstapler/stapler-squad/issues/596)) ([98be5bf](https://github.com/tstapler/stapler-squad/commit/98be5bf4c0f6ac3faf3eb48a10a89e0f68d11fbb))
* **server:** isolate history dir scanning from real ~/.claude/projects under test ([#555](https://github.com/tstapler/stapler-squad/issues/555)) ([10910c0](https://github.com/tstapler/stapler-squad/commit/10910c0acfe296d6f90f3c6bc6e0e0e760fe32c0))
* **services:** raise ListWorktrees timeout to absorb host-contention scheduling delay ([eb3c5ae](https://github.com/tstapler/stapler-squad/commit/eb3c5ae6ca78d29c6042356772fb26404826c6ea))
* **session:** sandbox HOME in dialog-gave-up test to stop real-disk-walk stall ([b9d1a2a](https://github.com/tstapler/stapler-squad/commit/b9d1a2a70669d57c96cfa16e3ac5e6e2179b6de4))
* **session:** skip tmux alive-probe for archived Stopped sessions ([c08513d](https://github.com/tstapler/stapler-squad/commit/c08513d479f28d552eed590a1000ea156b339b23))
* **streamhub:** close ownership-lock gap at StartControlMode, wire hub-start-failure banner ([4eec483](https://github.com/tstapler/stapler-squad/commit/4eec4830b1d1137102bff8eebe6ddc582aa140a2))
* **streamhub:** enforce mutual exclusion between hub and legacy paths ([2a62e58](https://github.com/tstapler/stapler-squad/commit/2a62e5847329b351ba9a1a27a81f7a93240b239d))
* **streamhub:** flush BatchWindow opportunistically from the production pump ([e41c9d5](https://github.com/tstapler/stapler-squad/commit/e41c9d57e2e9cd143bc3270193d9844cf2866838))
* **streamhub:** send CatchUpSnapshot from AttachSubscriber itself ([5437f7f](https://github.com/tstapler/stapler-squad/commit/5437f7fc9e03c3ddb7e1327872f46ae98d76945a))
* **streamhub:** serialize RequestResize negotiate+apply to stop concurrent applyNegotiatedSize runs ([f87941f](https://github.com/tstapler/stapler-squad/commit/f87941f48e7476be880f138d197437d09b88346e))
* **test:** eliminate flaky TestApprovalHandler global-mutation race ([e022630](https://github.com/tstapler/stapler-squad/commit/e022630f87388b1a4bc36f8c7eabe3a0c30ab920))
* **test:** eliminate flaky-test races (backlog hooks, tmux sockets, log redirection) ([#565](https://github.com/tstapler/stapler-squad/issues/565)) ([08d8eda](https://github.com/tstapler/stapler-squad/commit/08d8edaefd951ea76eaabca98369173bda095a36))
* **test:** eliminate remaining flaky-test races and a real timeout-classification bug ([#568](https://github.com/tstapler/stapler-squad/issues/568)) ([ffa8c94](https://github.com/tstapler/stapler-squad/commit/ffa8c9410c7d5a0b80c3a432c6d4cf4d8dbe0db0))
* **test:** scope tmux-forking package parallelism to fix flaky session tests under load ([#577](https://github.com/tstapler/stapler-squad/issues/577)) ([9a1813d](https://github.com/tstapler/stapler-squad/commit/9a1813d1566f44fb3a44950e91a166219b3d732d))
* **test:** widen e2e timeouts for connection-count-indicator flake ([63243e0](https://github.com/tstapler/stapler-squad/commit/63243e0faae7de6c29584e0d03a1dae4894d71b6))
* **tmux:** batch health-check pane status, close ADR-001/002 ([#588](https://github.com/tstapler/stapler-squad/issues/588)) ([ff7e7ae](https://github.com/tstapler/stapler-squad/commit/ff7e7ae75b9e66ef54baaaee6932aff93a43c368))
* **tmux:** eliminate AttachToExisting/RestoreWithWorkDir PTY-triple TOCTOU ([#583](https://github.com/tstapler/stapler-squad/issues/583)) ([192fead](https://github.com/tstapler/stapler-squad/commit/192fead0a298104686f692902c83dbe94cbf3935))
* **tmux:** give keystroke input its own exec-gate fast lane ([2ce4043](https://github.com/tstapler/stapler-squad/commit/2ce40432b07645b2f7fd5719cab3e64e189801f9))
* **web-app:** announce departure before unmounting ConnectionCountIndicator ([7f86a97](https://github.com/tstapler/stapler-squad/commit/7f86a974b9f34bef2d9643a7fefd985cae429b0c))


### Performance Improvements

* **scanbuf:** shrink pooled scan buffer default from 10MB to 64KB ([31ffc80](https://github.com/tstapler/stapler-squad/commit/31ffc8064151a00c5bf501b03f23edead54d165e))
* shared webpack cache + CSR-flattened search postings ([#562](https://github.com/tstapler/stapler-squad/issues/562)) ([c018b91](https://github.com/tstapler/stapler-squad/commit/c018b918b49ecee8caf269c72dd0f9e510a51eee))
* **tmux:** registry-gated fast path for DoesSessionExistNoCache ([#564](https://github.com/tstapler/stapler-squad/issues/564)) ([4bb0473](https://github.com/tstapler/stapler-squad/commit/4bb04738904119ee3bb962bf6a5f499208e6c173))

## [1.46.0](https://github.com/tstapler/stapler-squad/compare/v1.45.1...v1.46.0) (2026-08-20)


### Features

* **backlog:** add ungated activity log for backlog items ([#552](https://github.com/tstapler/stapler-squad/issues/552)) ([2297801](https://github.com/tstapler/stapler-squad/commit/2297801a8cb10b7bfe8f16cecde3ccbcfab65d8f))


### Bug Fixes

* **backlog:** improve headless review verdict parsing and no-diff schema example ([79239ec](https://github.com/tstapler/stapler-squad/commit/79239ecb58f023bbd30ea94b0f307842b651436d))
* **config,session:** close LoadConfig TOCTOU race and SessionDriver orphan-goroutine race ([#548](https://github.com/tstapler/stapler-squad/issues/548)) ([a32a01d](https://github.com/tstapler/stapler-squad/commit/a32a01d5d95652de0bde2442b38e24d231471420))
* **test:** dedupe in-memory-sqlite test helper, harden tmux subprocess flakes, fix wedged-git-subprocess timeout ([#559](https://github.com/tstapler/stapler-squad/issues/559)) ([6a1fccf](https://github.com/tstapler/stapler-squad/commit/6a1fccf2422ca8359d30050a6e61baa81f1536a0))
* **test:** resolve symlinks before comparing worktree path in TestWorkspace_UsesWorktreePath_WhenPresentOnDisk ([79ee345](https://github.com/tstapler/stapler-squad/commit/79ee3456e0d76e71556e3dc74b45e62b7ff2aa15))

## [1.45.1](https://github.com/tstapler/stapler-squad/compare/v1.45.0...v1.45.1) (2026-08-19)


### Bug Fixes

* **backlog:** recognize GitHub Enterprise URLs in report_pr_created/import_github_issue/report_duplicate ([5c3015e](https://github.com/tstapler/stapler-squad/commit/5c3015ef8919abfcd96266cbe60f829c61597106))
* **backlog:** sanitize LLM-controlled triage title against path traversal (security) ([#534](https://github.com/tstapler/stapler-squad/issues/534)) ([7b9aee4](https://github.com/tstapler/stapler-squad/commit/7b9aee4cd7b2bd463450b6ad79101cb2a008f987))
* **backlog:** strip ConnectRPC [code] prefix from error messages ([#549](https://github.com/tstapler/stapler-squad/issues/549)) ([b5acba7](https://github.com/tstapler/stapler-squad/commit/b5acba7a89e7487532997c3f228c1600c212521b))
* bound cmd.Wait() independently in gogitstore crash-subprocess harness ([#547](https://github.com/tstapler/stapler-squad/issues/547)) ([8f6cf22](https://github.com/tstapler/stapler-squad/commit/8f6cf22442473679d08d3ab05f99d7c1dd614cc8))
* **build:** add missing ent-gen/web-dist deps to lint, add make ready target ([7795ca7](https://github.com/tstapler/stapler-squad/commit/7795ca7a2e91532487ff632045bcbb4cefc85ee6))
* **concurrency:** serialize ent/atlas schema creation across independent clients ([702c86c](https://github.com/tstapler/stapler-squad/commit/702c86c017260e08201df822d6509e7847e0ef41))
* **deploy:** fix health-check timeout and rollback path bugs hit in a live incident ([88e819f](https://github.com/tstapler/stapler-squad/commit/88e819f140a0f8de6f30ba3988e0d0ecb83b0280))
* **github:** isolate session package's rate-limit test fixtures from the shared DefaultRateLimiter global ([#550](https://github.com/tstapler/stapler-squad/issues/550)) ([0b50326](https://github.com/tstapler/stapler-squad/commit/0b50326c5cd73b7a43d65717e595bb1c1c1b0905))
* **omnibar:** refetch GitHub Enterprise hosts when the omnibar opens ([7a52633](https://github.com/tstapler/stapler-squad/commit/7a5263301c0a013849b9a3f0cc6e56dbefba8548))
* **omnibar:** register GitHubEnterpriseURLDetector synchronously ([8c22835](https://github.com/tstapler/stapler-squad/commit/8c2283504d6e31155230f543b6da578d41ee8b69))
* **terminal:** prevent live-forward writes from racing resize/pane-capture snapshots ([77ebfc5](https://github.com/tstapler/stapler-squad/commit/77ebfc54362f72d5b16a52694ed709e90d5373c8))
* **terminal:** wait for real quiescence on control-mode reconnect ([d394352](https://github.com/tstapler/stapler-squad/commit/d3943524ba8dcfb962391591d00da18f855bb6e6))
* **test:** make goleak elision workaround tests deterministic ([#542](https://github.com/tstapler/stapler-squad/issues/542)) ([0297da8](https://github.com/tstapler/stapler-squad/commit/0297da8c0d1d6ae13dda2065fb28b88f2d919ece))
* **test:** root-cause and fix rotating cross-test flakes from t.Parallel() rollout ([30c6ce9](https://github.com/tstapler/stapler-squad/commit/30c6ce91478cb58e5ecbfc493db37b318621ae96))
* **triage:** classify subprocess-start failures instead of swallowing them into "other" ([#535](https://github.com/tstapler/stapler-squad/issues/535)) ([3d2a760](https://github.com/tstapler/stapler-squad/commit/3d2a7600bd3f1560fc37636d06194b5d667add6a))

## [1.45.0](https://github.com/tstapler/stapler-squad/compare/v1.44.1...v1.45.0) (2026-08-17)


### Features

* **insights:** surface cache read/write tokens across dashboard ([8ac1cca](https://github.com/tstapler/stapler-squad/commit/8ac1cca57fb41d8df75a7d5ae9397e794de95f95))
* **session:** add SetCommitStatus and PR head SHA tracking ([db4e208](https://github.com/tstapler/stapler-squad/commit/db4e20869e807e5930a2e1555235bce9c8b92c49))


### Bug Fixes

* **github:** fail fast on known rate limits instead of retrying blind ([a6e747e](https://github.com/tstapler/stapler-squad/commit/a6e747ef24c5dad9ed3cc055bc69caf8e552edc2))
* **server:** join fork-pressure/zombie-watcher/zombie-reaper goroutines in Shutdown() ([#531](https://github.com/tstapler/stapler-squad/issues/531)) ([658a7e9](https://github.com/tstapler/stapler-squad/commit/658a7e9cd3bfb4b54b59f92ec90799009a92d87a))
* **sqlite:** migrate to pure-Go modernc.org/sqlite driver for CGO_ENABLED=0 releases ([#526](https://github.com/tstapler/stapler-squad/issues/526)) ([0212d33](https://github.com/tstapler/stapler-squad/commit/0212d33002d41bd846d44010e9a52b1e108816f5))
* **web-app:** batch pending writes with Promise.all in flow-control stress test ([#539](https://github.com/tstapler/stapler-squad/issues/539)) ([ed5f596](https://github.com/tstapler/stapler-squad/commit/ed5f596b970de4e90c0dae1e94329bea11186c90))


### Performance Improvements

* **web-app:** preserve session entity refs on unchanged snapshot data ([a38f54f](https://github.com/tstapler/stapler-squad/commit/a38f54f219fceaa5e388a2578e1e1117347b41e3))

## [1.44.1](https://github.com/tstapler/stapler-squad/compare/v1.44.0...v1.44.1) (2026-08-17)


### Bug Fixes

* **insights:** fix broken virtualization and zero-value Tokens columns ([8a8917d](https://github.com/tstapler/stapler-squad/commit/8a8917d14e2ff08d5aff3ccf73b522a4f7bcf291))
* **insights:** restore missing sortOrderHint CSS export broken by 8a8917d14 ([47c75c5](https://github.com/tstapler/stapler-squad/commit/47c75c511e2f2343b5ce0df79b87110c277a0bdb))
* **server:** join fork-pressure/zombie-watcher/zombie-reaper goroutines in Shutdown() ([#533](https://github.com/tstapler/stapler-squad/issues/533)) ([d699554](https://github.com/tstapler/stapler-squad/commit/d6995542b8de58287a79b01b10f0e7a4d0e11155))
* **session:** use PID-keyed tmux exec-gate dir to avoid shared TempDir race ([4d7149f](https://github.com/tstapler/stapler-squad/commit/4d7149f6b72c9f6f3ea5b6c8f5b60c8c541d4b31))
* **session:** watch newly created subdirectories for history JSONL files ([bb71330](https://github.com/tstapler/stapler-squad/commit/bb71330e2832b2b23ebebcb539c7646cb1877c7c))
* **test:** resolve flaky SDD triage lifecycle test and ListWithOptions no-op ([#529](https://github.com/tstapler/stapler-squad/issues/529)) ([ccda7ae](https://github.com/tstapler/stapler-squad/commit/ccda7ae3e03b4aecf7f743871c183e84db938d30))

## [1.44.0](https://github.com/tstapler/stapler-squad/compare/v1.43.1...v1.44.0) (2026-08-16)


### Features

* **backlog:** add UnarchiveBacklogItem RPC and archive confirmation guard ([#499](https://github.com/tstapler/stapler-squad/issues/499)) ([8af1707](https://github.com/tstapler/stapler-squad/commit/8af1707bfd5d77e45854308e9705d34686cf5ceb))
* **backlog:** display current reworkCapOverride value to users ([#507](https://github.com/tstapler/stapler-squad/issues/507)) ([a89fe5d](https://github.com/tstapler/stapler-squad/commit/a89fe5d230b5abffabba4d4fbc89a0eae2b2bc2c))
* **backlog:** share filter/sort state between list and board views ([#506](https://github.com/tstapler/stapler-squad/issues/506)) ([b234af6](https://github.com/tstapler/stapler-squad/commit/b234af61743b35280da380e08be67225d303f18d))
* **backlog:** wire retry action into detail-page BlockerChip ([#510](https://github.com/tstapler/stapler-squad/issues/510)) ([54bd63b](https://github.com/tstapler/stapler-squad/commit/54bd63bcb5fd0c8faa65b25cfcf4845cfac2ee7c))
* **github:** add SetCommitStatus primitive for the Statuses API ([648bd24](https://github.com/tstapler/stapler-squad/commit/648bd24c1becb276087f7f463b5687ca47a8611b))
* **mcp:** expose backlog list/notification-history/history-search as MCP tools ([#502](https://github.com/tstapler/stapler-squad/issues/502)) ([24122b9](https://github.com/tstapler/stapler-squad/commit/24122b9b3862cc9ce9dcafd8ded93afe4ef0a7c5))
* **session:** clean up temp prompt files on destroy, add fast-lane pane capture ([3cb89cd](https://github.com/tstapler/stapler-squad/commit/3cb89cd0b95ddf4221eb728afe8e3d6184e1321f))
* **sessions:** add stale session detection and alerting ([#515](https://github.com/tstapler/stapler-squad/issues/515)) ([f5a78fb](https://github.com/tstapler/stapler-squad/commit/f5a78fb72338cecc075b6586ac08934a0cf41036))
* Slack webhook notifications for review queue ([#525](https://github.com/tstapler/stapler-squad/issues/525)) ([a3f57cf](https://github.com/tstapler/stapler-squad/commit/a3f57cf246970451eab5cc7b297a877a11b17995))
* **terminal-resync:** improve terminal resync reliability ([04ec32a](https://github.com/tstapler/stapler-squad/commit/04ec32a92af1a8ec3f7b66cd39e06f8a9a329258))


### Bug Fixes

* **autonomous-driver:** suppress duplicate nudges on fixed idle-settle cadence ([#511](https://github.com/tstapler/stapler-squad/issues/511)) ([bdfd947](https://github.com/tstapler/stapler-squad/commit/bdfd9479b7436c90814fd0fd00c39b982e70a842))
* **backlog:** derive board card primary action from real item state ([#500](https://github.com/tstapler/stapler-squad/issues/500)) ([bc05477](https://github.com/tstapler/stapler-squad/commit/bc054776cb7931b0429359b49706cc2bbd16141b))
* **backlog:** make sortable table headers keyboard-accessible ([#504](https://github.com/tstapler/stapler-squad/issues/504)) ([a64c2d5](https://github.com/tstapler/stapler-squad/commit/a64c2d52f7b325c2cb35f7aa593861141c2a0c85))
* **backlog:** restore focus to trigger element when modals close ([#516](https://github.com/tstapler/stapler-squad/issues/516)) ([eb01643](https://github.com/tstapler/stapler-squad/commit/eb016431e12e34ba7cd69c78a6cab34d4d092c90))
* **backlog:** trap keyboard focus in ReviewChangesModal and BacklogFileBrowserModal ([#508](https://github.com/tstapler/stapler-squad/issues/508)) ([d068cae](https://github.com/tstapler/stapler-squad/commit/d068caea8c361f8505942817d1df4636a53bed20))
* **ci:** widen Benchmark Gate timeout and unhide its output ([6f2dc5d](https://github.com/tstapler/stapler-squad/commit/6f2dc5d9bf52ce8a5663ea5e0ca203fce7434a82))
* **e2e:** stop review-queue.spec.ts's 10 failures at their real root causes ([#520](https://github.com/tstapler/stapler-squad/issues/520)) ([f8f3772](https://github.com/tstapler/stapler-squad/commit/f8f3772a24c6e5c2b8066a4ae07990d48c28267d))
* **git:** prevent SIGSEGV in DiffHashBetween on nil FilePatch.Files() ([28b06ac](https://github.com/tstapler/stapler-squad/commit/28b06ac25def918c700cc39370a30d0efeb6eef3))
* **gogitstore:** bound closeAll() to stop soak-test hang under sustained load ([#517](https://github.com/tstapler/stapler-squad/issues/517)) ([d7dce85](https://github.com/tstapler/stapler-squad/commit/d7dce85da6004c92853782e667862f485ce779b6))
* **gogitstore:** bound gitRunErr subprocesses with a real timeout ([#523](https://github.com/tstapler/stapler-squad/issues/523)) ([9de4fb9](https://github.com/tstapler/stapler-squad/commit/9de4fb940371665d53b9d99905953f2acac82187))
* **gogitstore:** bound test-fixture git subprocess calls with a timeout ([e952d2e](https://github.com/tstapler/stapler-squad/commit/e952d2eb71d1d3710cae46249294c81b24f820a0))
* **perf:** batch Associator lookups instead of per-result full scan ([623b770](https://github.com/tstapler/stapler-squad/commit/623b770d57172b826fa5130d0cb131e984cc2678))
* **perf:** prune stale ordinal counters in MangleCorrelator ([73c128c](https://github.com/tstapler/stapler-squad/commit/73c128c97782affa21c36dcb12d0cedbab8d9fbd))
* **safeexec:** escalate to SIGKILL after grace period in CommandContextPG ([7e92c29](https://github.com/tstapler/stapler-squad/commit/7e92c29cfedf1e0bd9054c64a47599c69ede3ff3))
* **safeexec:** instrument SIGKILL escalation with logs, metrics, and proc-state snapshot ([#514](https://github.com/tstapler/stapler-squad/issues/514)) ([3e4ddea](https://github.com/tstapler/stapler-squad/commit/3e4ddeac463d2420d148a4fea661b83d176df84a))
* **services:** bound DeleteSession cleanup goroutines and tmux kill-session timeout ([#503](https://github.com/tstapler/stapler-squad/issues/503)) ([e5252ab](https://github.com/tstapler/stapler-squad/commit/e5252abdb05388b695dbe2e28049af7caeb97996))
* **session-retention:** eager-load Worktree in retention sweep ([cce386f](https://github.com/tstapler/stapler-squad/commit/cce386fc15e635f7a4087bfba1879c0213d55c04))
* **session:** block PTYDiscovery.Stop() until monitorLoop exits ([c213aee](https://github.com/tstapler/stapler-squad/commit/c213aeec33123146cc0bac67a1f9f943a846fbb5))
* **session:** fix TestWaitForPaneSettle flake, join driver/hibernate goroutines before teardown ([#527](https://github.com/tstapler/stapler-squad/issues/527)) ([facfb86](https://github.com/tstapler/stapler-squad/commit/facfb869a3f337c4f23e6d3b202c5472bf2a5985))
* **session:** join PTYDiscovery.Stop() with monitorLoop to fix TempDir cleanup race ([#521](https://github.com/tstapler/stapler-squad/issues/521)) ([445e252](https://github.com/tstapler/stapler-squad/commit/445e2529a1a4e43a329add454ca73696f1bce830))
* **terminal-resync:** pick up live terminal:resync-batching flag toggle ([7e76f18](https://github.com/tstapler/stapler-squad/commit/7e76f18d1bdbae8e5cbefe03f921e1937e99637f))
* **terminal-resync:** route all CurrentPaneRequest replies through writeCurrentPaneResponse ([05bafa8](https://github.com/tstapler/stapler-squad/commit/05bafa83a8f9b9a28ad2ec2832f778eded574a7f))
* **terminal-resync:** use data-testid locators in feature flags e2e spec ([1aa7cfc](https://github.com/tstapler/stapler-squad/commit/1aa7cfc53edbeb5e73c3a308d527310bcd896af6))
* **test:** resolve symlinks before comparing worktree paths on macOS ([e6bc36c](https://github.com/tstapler/stapler-squad/commit/e6bc36cbfed439b6ffa085dcdc8712a6c05b610d))
* **tests:** update stale selective-loading assertions to match applyLoadOptions ([61b71a9](https://github.com/tstapler/stapler-squad/commit/61b71a95ddc2b64f024680f4eea4dd381cca8926))
* **tmux:** route Close()'s kill-session call through the injected executor ([f54fa69](https://github.com/tstapler/stapler-squad/commit/f54fa6991daa3ff25662831c38b3615694aba31a))
* **web-app:** prevent mobile overflow in Unfinished/backlog chip rows ([c91a831](https://github.com/tstapler/stapler-squad/commit/c91a8315339ecdf8e511baabf566f3e41b6da5be))
* **web-app:** wire triggerRef into remaining useFocusTrap call sites ([#518](https://github.com/tstapler/stapler-squad/issues/518)) ([4e5e318](https://github.com/tstapler/stapler-squad/commit/4e5e318b24957777ea3350f348ec1e69d803129d))
* **worktree:** resolve symlinks in worktree base directory ([c729c74](https://github.com/tstapler/stapler-squad/commit/c729c74e95892a07843138e622114f003fa28a3e))


### Performance Improvements

* **github:** coalesce concurrent keychain token reads with singleflight ([057d0ea](https://github.com/tstapler/stapler-squad/commit/057d0eae8f14e55b3e1015aa6eb870df6fbb2191))
* **github:** document why keychainMu stays a single global mutex ([d0392a1](https://github.com/tstapler/stapler-squad/commit/d0392a11ded29a27a2ec13d8839383a4ba2c373e))
* **git:** reuse ahead/behind cache on unchanged hashes, bound countCommitsTo ([6661fb4](https://github.com/tstapler/stapler-squad/commit/6661fb4065a412b45a05ac0d6f8b5988a51c825e))
* **gogitstore:** cache indexSnapshot to avoid per-lookup map copy ([3666e09](https://github.com/tstapler/stapler-squad/commit/3666e09c51a1d23ff74c27bf8b8f91b066a5b7d0))
* **gogitstore:** decouple gitignore matcher cache from cachedRepo TTL ([1c70e2c](https://github.com/tstapler/stapler-squad/commit/1c70e2c11a67a3405cd46cbb4fc106e2c9715faf))

## [1.43.1](https://github.com/tstapler/stapler-squad/compare/v1.43.0...v1.43.1) (2026-08-14)


### Bug Fixes

* **backlog:** stop Sessions list from disappearing on live updates ([#496](https://github.com/tstapler/stapler-squad/issues/496)) ([8b3020e](https://github.com/tstapler/stapler-squad/commit/8b3020e72161b528af7807bf7b58d4cbfcce8f82))
* **gogitstore:** add deterministic prober to eliminate mmap flake ([#471](https://github.com/tstapler/stapler-squad/issues/471)) ([23b8f08](https://github.com/tstapler/stapler-squad/commit/23b8f089905745903a87ea570e887bc0fe0e1c9a))
* **session:** make EntRepository.ListWithOptions respect LoadOptions ([#497](https://github.com/tstapler/stapler-squad/issues/497)) ([370fff4](https://github.com/tstapler/stapler-squad/commit/370fff454963c8ebbfcc6d8bcb248b3c9646ba88))

## [1.43.0](https://github.com/tstapler/stapler-squad/compare/v1.42.0...v1.43.0) (2026-08-14)


### Features

* **backlog:** add backlog item dependency ("blocked by") tracking ([#472](https://github.com/tstapler/stapler-squad/issues/472)) ([61e747e](https://github.com/tstapler/stapler-squad/commit/61e747eb674d35c01533873fece1b5467990ccec))
* **backlog:** add ClaimantHostID for cross-host claim provenance ([#489](https://github.com/tstapler/stapler-squad/issues/489)) ([370e1a5](https://github.com/tstapler/stapler-squad/commit/370e1a5455b6afa378332de5d21bb76253ce0038))
* **backlog:** chat-based backlog item creation and refinement ([#490](https://github.com/tstapler/stapler-squad/issues/490)) ([2676d14](https://github.com/tstapler/stapler-squad/commit/2676d1408dfef848e6e1a95333d240eb97083ed8))
* **backlog:** persist backlog view state across page reloads ([#465](https://github.com/tstapler/stapler-squad/issues/465)) ([add6387](https://github.com/tstapler/stapler-squad/commit/add6387ef640dd735210b70b4c362a657f8045b3))
* **backlog:** surface session commit/cost telemetry in UI ([#492](https://github.com/tstapler/stapler-squad/issues/492)) ([db732f9](https://github.com/tstapler/stapler-squad/commit/db732f970112eb3d65ea99f0babf81ee45ee61c3))
* **mcp:** add report_blocked tool for externally-blocked backlog items ([#470](https://github.com/tstapler/stapler-squad/issues/470)) ([578a5a8](https://github.com/tstapler/stapler-squad/commit/578a5a8981dd63c7a3a74b5e6feae3170d30f445))
* **session:** track and surface subagent count in WAITING_FOR_AGENT status ([#312](https://github.com/tstapler/stapler-squad/issues/312)) ([55d8cfa](https://github.com/tstapler/stapler-squad/commit/55d8cfaa59fe0b49f5353a7ca6a55f0057fdbaec))
* webhook/event-driven session creation and lifecycle callbacks ([#381](https://github.com/tstapler/stapler-squad/issues/381)) ([a68eda3](https://github.com/tstapler/stapler-squad/commit/a68eda32cb677c47d2456594a90bd44ead745acc))


### Bug Fixes

* **backlog:** explain why disabled card action buttons are disabled ([#495](https://github.com/tstapler/stapler-squad/issues/495)) ([9af1532](https://github.com/tstapler/stapler-squad/commit/9af1532b9c942d09794e98f3bbb9792ff4c27ad8))
* **ci:** extend tmux create-timeout override to remaining CI steps ([#474](https://github.com/tstapler/stapler-squad/issues/474)) ([790f6c8](https://github.com/tstapler/stapler-squad/commit/790f6c80c2dba7ccd5239cb3ec3a5415caeb8ba9))
* **github:** distinguish rate-limit 403s from real auth failures ([c437283](https://github.com/tstapler/stapler-squad/commit/c4372836a7ca088fd940d0ec98f5d8a024fc1a12))
* **github:** don't swallow rate limiting as unauthenticated in fetchLoginFromRequest ([bb549f8](https://github.com/tstapler/stapler-squad/commit/bb549f8cd4535d852cf2d010c504d702062f93ea))
* **git:** serialize worktree add/remove/prune across goroutines and processes ([de17465](https://github.com/tstapler/stapler-squad/commit/de174658fd14f652e8a9715ca6b89f0e124139af))
* **git:** stop DiffHashBetween from panicking on symlink/gitlink diffs ([6232a78](https://github.com/tstapler/stapler-squad/commit/6232a782ee5e8c55e41de59954eede51318cbbe2))
* **gogitstore:** bound crash-subprocess tests to prevent 600s test hang ([#473](https://github.com/tstapler/stapler-squad/issues/473)) ([a6700aa](https://github.com/tstapler/stapler-squad/commit/a6700aa38f04672c1756795c1b2d8a1c35cd743a))
* **gogitstore:** tie reader lifetime to real repack completion, not a 2s guess ([6834183](https://github.com/tstapler/stapler-squad/commit/68341839b481eb80810eb4c8783add26b50ba24a))
* **history:** resolve tmux session UUIDs to Claude conversation UUIDs in history lookups ([47a0f71](https://github.com/tstapler/stapler-squad/commit/47a0f71b300fb53872b9466f7362e8081c0ef1b5))
* **session-monitor:** stop polling a session's history once it 404s ([70ef739](https://github.com/tstapler/stapler-squad/commit/70ef739725e08f886a57c53089865f6e5c953639))
* **session:** defer initTmuxSession until after first-time worktree setup completes ([4989c1f](https://github.com/tstapler/stapler-squad/commit/4989c1f1abcf5b7c7f319aeaf76885dc1605f04b))
* **session:** fall back to repo root when worktree path is missing from disk ([9dbda9d](https://github.com/tstapler/stapler-squad/commit/9dbda9d2ebc7a963fcf140e9961b67224396b71f))
* **session:** stop phantom repeated keystroke replay on reconnect/flap ([#295](https://github.com/tstapler/stapler-squad/issues/295)) ([23437f0](https://github.com/tstapler/stapler-squad/commit/23437f05de5f3fe9716a0e929cddccc16586ea8e))
* **session:** suppress duplicate autonomous nudges within cooldown ([#493](https://github.com/tstapler/stapler-squad/issues/493)) ([dab7993](https://github.com/tstapler/stapler-squad/commit/dab799362d34170f5ddfc741e0586d5d58f87df5))
* **tests:** harden fake-claude fixture exec + confirm SIGBUS/SIGSEGV in gogitstore mmap test ([#469](https://github.com/tstapler/stapler-squad/issues/469)) ([d23ae33](https://github.com/tstapler/stapler-squad/commit/d23ae339eaf0cda58b44cbca8a471b972dd6b569))
* **vcs:** stop polling VCS status/diff for deleted sessions ([8a51e70](https://github.com/tstapler/stapler-squad/commit/8a51e70dc0da7fee43f645d6963cf2bd9fb75f90))
* **worktree:** close backlog worktree branch-collision race ([492b0d6](https://github.com/tstapler/stapler-squad/commit/492b0d6dfc03709ded9f1e39a4ca3d4334e34332))
* **worktree:** close CreateBacklogWorktree repair/setup race ([33cfab2](https://github.com/tstapler/stapler-squad/commit/33cfab20f9013f876419c1718085254b66a81a5a))
* **worktree:** stop misdiagnosing zero-commit repos as corrupted clones ([de73341](https://github.com/tstapler/stapler-squad/commit/de733418cc0a63c2bdf79812eb666ceed1d7305b))

## [1.42.0](https://github.com/tstapler/stapler-squad/compare/v1.41.0...v1.42.0) (2026-08-13)


### Features

* **agy:** full Antigravity CLI hook support in ssq-hooks and UI + SDD planning artifacts ([#382](https://github.com/tstapler/stapler-squad/issues/382)) ([715eec1](https://github.com/tstapler/stapler-squad/commit/715eec1bdec05af28c6263600610f3c21951c560))
* **analytics:** add all-sessions tab and per-session breakdown table ([aa3d6ce](https://github.com/tstapler/stapler-squad/commit/aa3d6ced076606f7d5937c12a5b266f8a1613e34))
* **analytics:** add GetEscapeAnalyticsGlobalSummary RPC for cross-session escape stats ([75783ce](https://github.com/tstapler/stapler-squad/commit/75783cedf0e380afc38a3ff90a1ccd02c255391c))
* **analytics:** add tab and breakdown table styles for global view ([c1b4665](https://github.com/tstapler/stapler-squad/commit/c1b4665f0f60d97d67362f59c777aa850ee4eae1))
* **analytics:** add useEscapeAnalyticsGlobalSummary hook ([510aac2](https://github.com/tstapler/stapler-squad/commit/510aac26969482e16b8c0630cb3e9121d8174814))
* **backlog:** add likely_flaky stuck-item detector (behavioral signal) ([#448](https://github.com/tstapler/stapler-squad/issues/448)) ([19221d9](https://github.com/tstapler/stapler-squad/commit/19221d9d5d3e362c4c8db2d8c8a5504513e2f7c9))
* **backlog:** close the operator feedback loop — triage Q&A, plan revisions, session steering ([#457](https://github.com/tstapler/stapler-squad/issues/457)) ([8dc8e7f](https://github.com/tstapler/stapler-squad/commit/8dc8e7f9d0796dafec5dfcdaf28911217809622d))
* **backlog:** durable escalation signals for bouncing/multi-reason stuck items ([#444](https://github.com/tstapler/stapler-squad/issues/444)) ([728f9a3](https://github.com/tstapler/stapler-squad/commit/728f9a39cb9348e8164c997ac82ab2176c3743da))
* **backlog:** pause/resume backlog automation on quota-headroom signal ([#412](https://github.com/tstapler/stapler-squad/issues/412)) ([70463fa](https://github.com/tstapler/stapler-squad/commit/70463fad7eceff10634b777de731f8749f4f1e73))
* **backlog:** persist full raw output when a headless triage/review call fails ([#328](https://github.com/tstapler/stapler-squad/issues/328)) ([4e3e365](https://github.com/tstapler/stapler-squad/commit/4e3e36540356c98f568882c09ce62d3856dea1ac))
* **ci:** wire web-app Jest suite into lint.yml CI gate ([#438](https://github.com/tstapler/stapler-squad/issues/438)) ([c6aa6a3](https://github.com/tstapler/stapler-squad/commit/c6aa6a36aaea87dd69469d5102ce8178adf6a3fe))
* **detection:** detect context-compaction state from Claude Code output ([#455](https://github.com/tstapler/stapler-squad/issues/455)) ([583852d](https://github.com/tstapler/stapler-squad/commit/583852dca19b7d4a336baa903ba60bb3b64cd943))
* **import-external-session:** import external tmux sessions into stapler-squad ([#433](https://github.com/tstapler/stapler-squad/issues/433)) ([af80447](https://github.com/tstapler/stapler-squad/commit/af80447ed009e072e254e7f3063d535495c335c2))
* **launcher-presets:** pre-configured agent launch commands from a JSON config file ([#451](https://github.com/tstapler/stapler-squad/issues/451)) ([e9fd0f9](https://github.com/tstapler/stapler-squad/commit/e9fd0f9f479fac741131fc6479ffa1bc964c902e))
* **mcp:** add wait_for_backlog_event tool to replace polling ([#447](https://github.com/tstapler/stapler-squad/issues/447)) ([678f1c8](https://github.com/tstapler/stapler-squad/commit/678f1c8161f3638508fd119fb58ac38b20e8ebb6))
* **search:** cross-session FTS search for triage context and prior art ([#324](https://github.com/tstapler/stapler-squad/issues/324)) ([307855e](https://github.com/tstapler/stapler-squad/commit/307855e3ed519216089b7476a2bc1c350f58e279))
* **session-card:** suppress secondary info rows that duplicate the title ([#454](https://github.com/tstapler/stapler-squad/issues/454)) ([d237637](https://github.com/tstapler/stapler-squad/commit/d2376370c763ab4a1062f9a9f39a1b85ea0cd586))
* **session:** add InhibitionEngine for secret redaction during history transfer ([#403](https://github.com/tstapler/stapler-squad/issues/403)) ([3fc253b](https://github.com/tstapler/stapler-squad/commit/3fc253bd13596bafc9488c927886f735caf2421e))
* **session:** surface yolo/auto-approve mode as a per-session setting ([#440](https://github.com/tstapler/stapler-squad/issues/440)) ([e21ad5d](https://github.com/tstapler/stapler-squad/commit/e21ad5d41211ac4deb22013b0dccffeb408a504c))
* severity levels on review queue items ([#411](https://github.com/tstapler/stapler-squad/issues/411)) ([80ab744](https://github.com/tstapler/stapler-squad/commit/80ab7441c3a20134bcaa72ee09023ec0ad49e081))
* **ssq-hooks:** replace open-code proxy wrapper with native plugin hook ([#431](https://github.com/tstapler/stapler-squad/issues/431)) ([0acbcce](https://github.com/tstapler/stapler-squad/commit/0acbcce49904d344362ff4f9d7c0073d7414ac36))
* **terminal:** add manual input-mode override, detect fine-pointer on mobile ([9739635](https://github.com/tstapler/stapler-squad/commit/97396354e36d28a38debb1811e6c53d1b135d257))
* **terminal:** foreground fast reconnect — shorter connect-timeout when selected ([#414](https://github.com/tstapler/stapler-squad/issues/414)) ([ecb6d67](https://github.com/tstapler/stapler-squad/commit/ecb6d677f5c0810998d3b067c869d6e8015aa1e2))
* **workflows:** fuzzy model autocomplete + server-resolved model families ([#420](https://github.com/tstapler/stapler-squad/issues/420)) ([27a1527](https://github.com/tstapler/stapler-squad/commit/27a152744895eee5251a872aabdced35aa70e03a))


### Bug Fixes

* **analytics:** backport cancellation guard and enabled flag into useEscapeAnalyticsSummary ([172f78a](https://github.com/tstapler/stapler-squad/commit/172f78acf86cfaf502748f012cdb4d0140e5614b))
* **analytics:** fix partial escape sequence truncation and total_count in escape analytics ([0e781f4](https://github.com/tstapler/stapler-squad/commit/0e781f4ddd120fae8d88d92886856890acf40d68))
* **auth:** tighten registration authorization check ([fd05297](https://github.com/tstapler/stapler-squad/commit/fd052974a12b400ffd8ac759c0f5d83f7544c366))
* **backlog,sessions:** recover 2 unshipped fixes from a stale stash ([#389](https://github.com/tstapler/stapler-squad/issues/389)) ([62638a6](https://github.com/tstapler/stapler-squad/commit/62638a689d1aa2b19af0d7a5d55308b35be1538b))
* **backlog:** allow report_pr_created to reassign PR from pr_pending ([#423](https://github.com/tstapler/stapler-squad/issues/423)) ([8a972b8](https://github.com/tstapler/stapler-squad/commit/8a972b8636e9b7898ac7e82f6a20a67a5ac3c1c6))
* **backlog:** allow report_pr_created to reassign PR from pr_pending ([#423](https://github.com/tstapler/stapler-squad/issues/423)) ([5c75ca5](https://github.com/tstapler/stapler-squad/commit/5c75ca58e7493db1ff351d712871a4a19be8a1cf))
* **backlog:** branch new work-session worktrees from origin/main's real tip ([cf0f939](https://github.com/tstapler/stapler-squad/commit/cf0f939fe5d3588aa07b5cbb5ee3e87d2dd4a5c1))
* **backlog:** close reconcileBouncingItems' direct in_progress-&gt;done gate bypass ([e48cc35](https://github.com/tstapler/stapler-squad/commit/e48cc35d28b37c887ed2a347e3b8a718c0038a75))
* **backlog:** don't trust a recycled worktree path's HEAD as shipped work ([fa5cf8e](https://github.com/tstapler/stapler-squad/commit/fa5cf8ea8cda796d11b7fb89f3df86501fa5d1a9))
* **backlog:** isolate SDD triage writes into a dedicated, reused worktree ([#397](https://github.com/tstapler/stapler-squad/issues/397)) ([47a599a](https://github.com/tstapler/stapler-squad/commit/47a599af1f6898f1a1f1751483bd2dc091900618))
* **backlog:** release triageInFlight before optional auto-spawn, not after ([#453](https://github.com/tstapler/stapler-squad/issues/453)) ([950ab86](https://github.com/tstapler/stapler-squad/commit/950ab86dfc4dfc0d370fd70529f75829fac7c745))
* **backlog:** resolve scaffolding excludes via --git-common-dir, name dirty paths in request_review ([#427](https://github.com/tstapler/stapler-squad/issues/427)) ([c57d4d3](https://github.com/tstapler/stapler-squad/commit/c57d4d3d73122839d756841b1af33e9b086561fe))
* **ci:** gate PR comments on actionable findings ([#462](https://github.com/tstapler/stapler-squad/issues/462)) ([562f26e](https://github.com/tstapler/stapler-squad/commit/562f26e327bedbe282068b412259bebb120005b8))
* **ci:** migrate from custom buf install to bufbuild/buf-action ([#459](https://github.com/tstapler/stapler-squad/issues/459)) ([05bc43d](https://github.com/tstapler/stapler-squad/commit/05bc43d06cd84165a8d53b30ad9792146c398b88))
* **ci:** pass github_token to buf-setup-action to avoid rate limits ([86700b1](https://github.com/tstapler/stapler-squad/commit/86700b173df48bf57ed87c3b259abb36e13ea050))
* **ci:** widen hook-URL wait budget to 60s and serialize race gate with -p 1 ([#300](https://github.com/tstapler/stapler-squad/issues/300)) ([aafb05d](https://github.com/tstapler/stapler-squad/commit/aafb05d9f835c6f1d2a6f965dfce02de44802b46))
* **detection:** loosen compile-budget test's wall-clock assertion under contention ([4d71ee1](https://github.com/tstapler/stapler-squad/commit/4d71ee1b1b0af344006d04f30004fad87770f6ea))
* **e2e:** create fixtures dir in global-setup before writing theme fixtures ([af80447](https://github.com/tstapler/stapler-squad/commit/af80447ed009e072e254e7f3063d535495c335c2))
* **e2e:** resolve ambiguous omnibar submit-button locator ([#415](https://github.com/tstapler/stapler-squad/issues/415)) ([8a73a05](https://github.com/tstapler/stapler-squad/commit/8a73a05fd6ca2d227ca32ec29aa5c3aefce7b8a5))
* **e2e:** scope escape-analytics-global-view locators to avoid strict-mode collisions ([3fab8e1](https://github.com/tstapler/stapler-squad/commit/3fab8e1e22a3d6db4c7bd878330680ca899dac34))
* **files-tab:** CodeMirror viewer, mobile pane fix, and review UX fixes ([#404](https://github.com/tstapler/stapler-squad/issues/404)) ([7533ee7](https://github.com/tstapler/stapler-squad/commit/7533ee75de443a6b0578bbaec4760b53a8b1234d))
* **git:** distinguish ErrReferenceNotFound from other repo.Reference() errors ([#442](https://github.com/tstapler/stapler-squad/issues/442)) ([a97829e](https://github.com/tstapler/stapler-squad/commit/a97829e922fb57c8e4546b1a96ec71eaa54f882d))
* **github:** migrate RepoRef struct literals to smart constructor ([e7c882d](https://github.com/tstapler/stapler-squad/commit/e7c882d71daf4bd2a0d4649136e8f4285b925c57))
* **github:** prefer github.com token in GetKeychainToken to fix 401s ([a9850ea](https://github.com/tstapler/stapler-squad/commit/a9850ea6fb2063296b60bece3e463c7e32c7c31f))
* **github:** route all GitHub HTTP calls through the rate-limit-aware client ([910592f](https://github.com/tstapler/stapler-squad/commit/910592f4b25d8d05823e0f5d1f739a0f92693711))
* **import-external-session:** commit missing generated proto bindings ([#445](https://github.com/tstapler/stapler-squad/issues/445)) ([ad72dec](https://github.com/tstapler/stapler-squad/commit/ad72decaed4e8c370ed06dd50f7013e21fef93d7))
* **logging:** stop streaming log/warn/debug console output by default ([a8870fa](https://github.com/tstapler/stapler-squad/commit/a8870faa819106a1829f89074909e9f8830521bd))
* **makefile:** match service-installed stapler-squad in restart pkill ([fa2926e](https://github.com/tstapler/stapler-squad/commit/fa2926e8d3f79384f55025d46072cbc4dd541495))
* **mobile:** reserve BottomNav space in detail pane full-screen overlay ([7e9e905](https://github.com/tstapler/stapler-squad/commit/7e9e905aed449148560437f55eb8a2d517903af3))
* **omnibar:** make footer reachable via scroll when Advanced Options expanded ([#437](https://github.com/tstapler/stapler-squad/issues/437)) ([b35add7](https://github.com/tstapler/stapler-squad/commit/b35add749a2f7192c2e83f625a8cb1829eba0d6e))
* **omnibar:** reset isSubmitting on success in SpawnShell and Alias branches ([#441](https://github.com/tstapler/stapler-squad/issues/441)) ([8680ee0](https://github.com/tstapler/stapler-squad/commit/8680ee0ad162f7ce117830079e10936ef79233f8))
* **review-gate:** block review on an empty committed diff instead of false-passing ([6fc5b74](https://github.com/tstapler/stapler-squad/commit/6fc5b7433e1454c3f5cfe3b9e1474dfe46271c73))
* **review-gate:** guard review/pr_pending-&gt;ready transition on PASS verdict ([#466](https://github.com/tstapler/stapler-squad/issues/466)) ([c1b6f62](https://github.com/tstapler/stapler-squad/commit/c1b6f626d511a672fdb0db9eb3e32249c868181e))
* **search:** isolate test-mode search index and skip disk persistence ([#391](https://github.com/tstapler/stapler-squad/issues/391)) ([3976520](https://github.com/tstapler/stapler-squad/commit/39765206cc70ce812da940ea642754105a358447))
* **server:** find UniFi-assigned LAN hostname via scoped-DNS reverse lookup ([8e3c91a](https://github.com/tstapler/stapler-squad/commit/8e3c91af6fd404a12158ab570c1c12aed5313884))
* **session,server:** close two unrelated CI flakes from PR [#385](https://github.com/tstapler/stapler-squad/issues/385) (torn read, Instance.Status race) ([#401](https://github.com/tstapler/stapler-squad/issues/401)) ([1b2818b](https://github.com/tstapler/stapler-squad/commit/1b2818b99cbe8000c482c0ecd41ae383b62129be))
* **session/git:** prevent path traversal in worktree/session names ([#393](https://github.com/tstapler/stapler-squad/issues/393)) ([d423af3](https://github.com/tstapler/stapler-squad/commit/d423af392053973fc522f0032dffe1f47568b3ff))
* **session:** delete shells before session to avoid FK constraint failure ([c35e68b](https://github.com/tstapler/stapler-squad/commit/c35e68bee55640fce76050163c3be70117547f00))
* **session:** fix root causes blocking one-off session STOPPED transition ([#432](https://github.com/tstapler/stapler-squad/issues/432)) ([03b2fab](https://github.com/tstapler/stapler-squad/commit/03b2fab881b7ffb5e1f35664a592c2c7747d1db0))
* **session:** gate workspace-peers nudge behind feature flag, fix format/sort bugs ([#413](https://github.com/tstapler/stapler-squad/issues/413)) ([e30c4c4](https://github.com/tstapler/stapler-squad/commit/e30c4c414af6ed83a865181fc4c7ab245967aa6d))
* **session:** populate GitHub PR URLs and fix macOS symlink test flake ([096ce79](https://github.com/tstapler/stapler-squad/commit/096ce7952694c3cd69cd923042fe3032047d8450))
* **session:** populate GitHubPRURL when creating a session from a PR URL ([1a41b15](https://github.com/tstapler/stapler-squad/commit/1a41b15ab17278158c9ce352637f22e5bf105356))
* **session:** recover conversation UUID from disk before cold-restore launch decision ([#439](https://github.com/tstapler/stapler-squad/issues/439)) ([e156a3f](https://github.com/tstapler/stapler-squad/commit/e156a3f9d7127e23eea9e71c50b60a6a6635c9d1))
* **session:** stop silently dropping history on unmatched program switches ([#419](https://github.com/tstapler/stapler-squad/issues/419)) ([4983bf3](https://github.com/tstapler/stapler-squad/commit/4983bf3884d87694776892da39f2a6a9c193e75d))
* **session:** use safeexec.CommandContext in diffhash test git helper ([d24c3f2](https://github.com/tstapler/stapler-squad/commit/d24c3f21d18e33b7849ca655d0ddcfd664f01fd5))
* **startup:** add instance lock and port-release wait to close service-restart race ([1c2774d](https://github.com/tstapler/stapler-squad/commit/1c2774d08b0aa2bfd0e0edff373ef59f4c476ef6))
* **terminal:** poll pane capture during resume instead of flashing stopped ([1ff3e12](https://github.com/tstapler/stapler-squad/commit/1ff3e12095d3d637f8f7d5e40d65e96ba6cd4fa3))
* **test:** serialize tmux-heavy integration test packages to fix flaky reconnect backoff test ([#436](https://github.com/tstapler/stapler-squad/issues/436)) ([97cbcea](https://github.com/tstapler/stapler-squad/commit/97cbcea8fb91e3bfdb5cea5a05d2e4279ef96ebf))
* **test:** use unique session title in StreamTerminal regression test ([852797d](https://github.com/tstapler/stapler-squad/commit/852797d8b5d75e6615edc90432562d86dbe7bfde))
* **test:** widen TestStreamTerminal_SendsRawOutput's stream wait budget for exec-gate contention ([#388](https://github.com/tstapler/stapler-squad/issues/388)) ([828d8b0](https://github.com/tstapler/stapler-squad/commit/828d8b057e2955b7dda213291e05a90ea27ee2b7))
* **tls:** enumerate all non-loopback interfaces for cert SANs and rpID ([9c0b81d](https://github.com/tstapler/stapler-squad/commit/9c0b81d757442cdb89120917c013d305075fefbc))
* **tls:** put literal IP hostnames in IPAddresses SAN, not DNSNames ([54c32c9](https://github.com/tstapler/stapler-squad/commit/54c32c9a83059473a3684e2a2187a7b77851695c))
* **tmux:** close slow control-mode subscribers instead of dropping bytes ([6e6a9f6](https://github.com/tstapler/stapler-squad/commit/6e6a9f676cc976a26fe477842d75c45abdad113e))
* **tmux:** give slow control-mode subscribers a grace period before closing ([b0416e2](https://github.com/tstapler/stapler-squad/commit/b0416e2243e108504ebc970f4bf20e248abd90f3))
* **tmux:** raise session-create poll loop's backoff cap to reduce self-inflicted subprocess contention ([#463](https://github.com/tstapler/stapler-squad/issues/463)) ([deedbe1](https://github.com/tstapler/stapler-squad/commit/deedbe19609f9a918db75220783be0584be6fbc5))
* **web-app:** mobile session panel tab bar overflow + pane chrome ([#418](https://github.com/tstapler/stapler-squad/issues/418)) ([c950dca](https://github.com/tstapler/stapler-squad/commit/c950dcaeee9bdf18bdf8a6db1a8807d2c5274be8))
* **web-app:** surface SpawnShell omnibar errors in discovery mode ([#443](https://github.com/tstapler/stapler-squad/issues/443)) ([e0d82f7](https://github.com/tstapler/stapler-squad/commit/e0d82f73de5869dd879f4690fb3aff65db5563ed))
* **worktree:** stop silently fabricating disconnected repos on missing paths ([9037ed5](https://github.com/tstapler/stapler-squad/commit/9037ed5e090f113e95e5dd7613cf0cf85564eacf))


### Performance Improvements

* **session-card:** reduce terminal snapshot overhead identified in browser profiling ([d90ae86](https://github.com/tstapler/stapler-squad/commit/d90ae8624d52b18dbd8c23a814f3876f93cc24a9))
* **session:** fix UpdateSession write amplification via narrow metadata UPDATE ([#421](https://github.com/tstapler/stapler-squad/issues/421)) ([541a9e8](https://github.com/tstapler/stapler-squad/commit/541a9e80f98c97aabce0bb680c5799f26b8ccd34))

## [1.41.0](https://github.com/tstapler/stapler-squad/compare/v1.40.1...v1.41.0) (2026-08-10)


### Features

* **backlog:** add category picker with per-category automation defaults ([#285](https://github.com/tstapler/stapler-squad/issues/285)) ([46b7e62](https://github.com/tstapler/stapler-squad/commit/46b7e6239e3c10d6214d254b6667fcb9798c44a5))
* **backlog:** auto-spawn ready items by priority by default ([f9aadda](https://github.com/tstapler/stapler-squad/commit/f9aadda7d9e68f293b63a4e388ccd9f25006e2d0))
* **backlog:** detect and address post-ship PR review feedback ([#309](https://github.com/tstapler/stapler-squad/issues/309)) ([e6160da](https://github.com/tstapler/stapler-squad/commit/e6160da84a322b69188f6a5e4be1e30da41ed43f))
* **backlog:** expand Description by default in item detail view ([#302](https://github.com/tstapler/stapler-squad/issues/302)) ([2a62181](https://github.com/tstapler/stapler-squad/commit/2a6218140ed345c22d12a5e16b7bc434c2df027d))
* **backlog:** manual escape hatch — associate PR / override status by hand ([#341](https://github.com/tstapler/stapler-squad/issues/341)) ([ee4c5cc](https://github.com/tstapler/stapler-squad/commit/ee4c5cc99091186f44243d0ed9f41f6c8cf30235))
* **backlog:** migrate GitHub source plugins to shared host-keyed keychain ([4584c1d](https://github.com/tstapler/stapler-squad/commit/4584c1d95c7bad34ab7e3c9397b36d082dbcccda))
* **backlog:** triage assigns priority and item category ([6393668](https://github.com/tstapler/stapler-squad/commit/63936680944377bed5f48f51b0af6c99f10d660f))
* **backlog:** two-way GitHub issue sync — provenance, forward/backward status sync, loop prevention ([#336](https://github.com/tstapler/stapler-squad/issues/336)) ([8a84747](https://github.com/tstapler/stapler-squad/commit/8a84747cae12a850c8ed3a9ee7cdfb68281892c4))
* CI/CD status in diff viewer ([#353](https://github.com/tstapler/stapler-squad/issues/353)) ([4443567](https://github.com/tstapler/stapler-squad/commit/4443567c1bf15e4daf1e41f644897e43007a8833))
* **detection:** user-extensible TOML agent-detector plugins ([#376](https://github.com/tstapler/stapler-squad/issues/376)) ([7dcd174](https://github.com/tstapler/stapler-squad/commit/7dcd174e2a869fbfb2c7dfe220d3392a1ffee13e))
* **github:** add personal access token auth as alternative to device flow ([c51ba77](https://github.com/tstapler/stapler-squad/commit/c51ba777b08595e957159365064db32c8dc84185))
* **github:** import accounts from gh CLI credentials ([789775f](https://github.com/tstapler/stapler-squad/commit/789775f4d673d9210d3f5820b873f40de45c8398))
* **github:** support GitHub Enterprise Server custom domains ([7daad3f](https://github.com/tstapler/stapler-squad/commit/7daad3f981f6dc81af542bfeb5ef73de14439a3d))
* **insights:** close remaining token-cost tracking gaps (AC-1..AC-7) ([#304](https://github.com/tstapler/stapler-squad/issues/304)) ([f214805](https://github.com/tstapler/stapler-squad/commit/f214805ca95afa4fbd7a8ef4fb2f43f3676c2e38))
* **mcp:** add create_backlog_item and import_github_issue tools ([8ddbafa](https://github.com/tstapler/stapler-squad/commit/8ddbafa583e4e0f605059a4c18d3b27453d10968))
* **mcp:** add workflow and approval-rule management tools ([7db255e](https://github.com/tstapler/stapler-squad/commit/7db255e6ef2c54fcbc789f7f42e6d14ce9824353))
* **mcp:** report_duplicate tool + request_review CAS generalization ([#308](https://github.com/tstapler/stapler-squad/issues/308)) ([a4793c1](https://github.com/tstapler/stapler-squad/commit/a4793c1d6858e8ae37c9f1a194bb7eed64c0e921))
* **review-queue:** escalation reasoning on review queue items ([#315](https://github.com/tstapler/stapler-squad/issues/315)) ([303d43f](https://github.com/tstapler/stapler-squad/commit/303d43fad345ec8a44980781235a3fe35656d239))
* **review-queue:** surface pending plan reviews and busy sessions ([1a75172](https://github.com/tstapler/stapler-squad/commit/1a751723b4ce38bb3b9f55700ba3bc896c1780c3))
* **session-summary:** session completion summary (proof-of-work document) ([#327](https://github.com/tstapler/stapler-squad/issues/327)) ([8bf21eb](https://github.com/tstapler/stapler-squad/commit/8bf21eb9e0ff64040e0ca83ff419c7091d322958))
* **session:** add markdown notes to sessions ([#383](https://github.com/tstapler/stapler-squad/issues/383)) ([fb29596](https://github.com/tstapler/stapler-squad/commit/fb2959628fed02828fb9dd24e7afa2975f9fdfe7))
* **session:** automatic retention cleanup sweep for archived sessions ([#303](https://github.com/tstapler/stapler-squad/issues/303)) ([bf2bb4e](https://github.com/tstapler/stapler-squad/commit/bf2bb4ea1ca35c959b869571b627f19260c9a9d6))
* **session:** preview destination checkout path for new_worktree and github_url modes ([0e724d7](https://github.com/tstapler/stapler-squad/commit/0e724d7a50abce450a1ec306a1bc66403e4d3751))
* **session:** resolve GitHub Enterprise URLs in omnibar session creation ([#343](https://github.com/tstapler/stapler-squad/issues/343)) ([aa29bcc](https://github.com/tstapler/stapler-squad/commit/aa29bccd251928c5a6421468211e701c94f57cdd))
* **session:** surface dead tmux panes as a distinct Crashed status ([#384](https://github.com/tstapler/stapler-squad/issues/384)) ([d46c099](https://github.com/tstapler/stapler-squad/commit/d46c0998d8ac547e500a04076a8ed5f43bd8667b))
* **web-app:** give repo path field parity with other path pickers ([#296](https://github.com/tstapler/stapler-squad/issues/296)) ([8813545](https://github.com/tstapler/stapler-squad/commit/8813545392a4f537a5c012ff592d36e2d90b0ee5))


### Bug Fixes

* **autonomous:** orchestrator response parser tolerates directive with no leading separator ([e66492c](https://github.com/tstapler/stapler-squad/commit/e66492c78c7b6b4b73eac8412728c38cbe8accd8))
* **backlog:** Approve Plan / triage-failed banner no longer dead-end for gated items with no plan ([#322](https://github.com/tstapler/stapler-squad/issues/322)) ([e41c670](https://github.com/tstapler/stapler-squad/commit/e41c6706ae8f1f2c1b9cc5280bda1133df18c685))
* **backlog:** attribute shutdown-killed triage sessions correctly (BUG-065) ([#370](https://github.com/tstapler/stapler-squad/issues/370)) ([d5ae229](https://github.com/tstapler/stapler-squad/commit/d5ae229429b1ba3a90586875640f51e3bc36996c))
* **backlog:** centralize headless-triage liveness check, raise staleness margin ([f7ab0c9](https://github.com/tstapler/stapler-squad/commit/f7ab0c9ad6e9480fb71b9a7f64b4b9b41c57b9ff))
* **backlog:** close lost-update race in SetBacklogItemPRAndTransition CAS ([#333](https://github.com/tstapler/stapler-squad/issues/333)) ([ba76043](https://github.com/tstapler/stapler-squad/commit/ba7604308092ef134a112b03621e16d0bc0e02da))
* **backlog:** closeIfSupersededByMain false-positives on empty BaseCommitSha (BUG-066) ([#371](https://github.com/tstapler/stapler-squad/issues/371)) ([0bbb46f](https://github.com/tstapler/stapler-squad/commit/0bbb46ff268a871e534be7439af3e5281dbb8bae))
* **backlog:** fail loudly instead of silently spawning sessions in the main checkout ([26e0d61](https://github.com/tstapler/stapler-squad/commit/26e0d610fe449a9b5fe53be8b6e0161ad4c24886))
* **backlog:** gate PR-fix respawns with backoff, notify on failed autonomous respawn ([#284](https://github.com/tstapler/stapler-squad/issues/284)) ([054f3fe](https://github.com/tstapler/stapler-squad/commit/054f3fe27297207aef3ad3b3ffd73c6b3939c81b))
* **backlog:** generalize orphaned-triage detector to cover queued items with no usable plan ([#321](https://github.com/tstapler/stapler-squad/issues/321)) ([d115a1c](https://github.com/tstapler/stapler-squad/commit/d115a1c7dbad73ffb9062ca6450a9ad34cd79681))
* **backlog:** kill tmux pane, not just archive, on terminal work/review sessions ([8be3f24](https://github.com/tstapler/stapler-squad/commit/8be3f242b386bf13e5a4b0e0308a6b88bcc056fc))
* **backlog:** record an audit trail when auto-respawn is skipped for an active session ([#319](https://github.com/tstapler/stapler-squad/issues/319)) ([36ae435](https://github.com/tstapler/stapler-squad/commit/36ae4352216282dae8484e395eaed7f26c0170f2))
* **backlog:** recover items wedged in review by an idle-but-alive reviewer (recovers [#342](https://github.com/tstapler/stapler-squad/issues/342)) ([#347](https://github.com/tstapler/stapler-squad/issues/347)) ([86b41f5](https://github.com/tstapler/stapler-squad/commit/86b41f53fef50f8594721e2ac4ecfee4873b0dae))
* **backlog:** recover sdd-pipeline triage stuck on premature-completion placeholder ([#290](https://github.com/tstapler/stapler-squad/issues/290)) ([1f8aa26](https://github.com/tstapler/stapler-squad/commit/1f8aa268a5066da5309f019a10bb9a79159e67c5))
* **backlog:** request_review permanently stuck once a zombie reviewer's FAIL verdict is auto-processed ([#320](https://github.com/tstapler/stapler-squad/issues/320)) ([bf2cdd8](https://github.com/tstapler/stapler-squad/commit/bf2cdd8cae0c2c1d296ee5305fc2fabdf8f191e0))
* **backlog:** stale-work remediation races onSessionExited, silently skips respawn (BUG-063) ([#365](https://github.com/tstapler/stapler-squad/issues/365)) ([661b986](https://github.com/tstapler/stapler-squad/commit/661b9869e18361e79bbd93608ec7c30e03cf9b20))
* **backlog:** stop auto-closing live PRs as "superseded" against the session's own base commit ([#346](https://github.com/tstapler/stapler-squad/issues/346)) ([04d485a](https://github.com/tstapler/stapler-squad/commit/04d485a4401539430f54ebc4d762808279266c51))
* **backlog:** stop orphaned-triage recovery from over-penalizing shutdown kills and duplicating live calls ([0ac6760](https://github.com/tstapler/stapler-squad/commit/0ac676001d50402c9b5ea840567a2a3887a2b992))
* **backlog:** stop plan-approval UI flicker on stuck items and item detail ([#386](https://github.com/tstapler/stapler-squad/issues/386)) ([ed0fda7](https://github.com/tstapler/stapler-squad/commit/ed0fda703f44e6424073703286e7c2e8d140f90f))
* **backlog:** stop zero-diff PASS items from landing in pr_pending/pr_number=0 or stalling forever ([#364](https://github.com/tstapler/stapler-squad/issues/364)) ([ed1a5b5](https://github.com/tstapler/stapler-squad/commit/ed1a5b52991d2013c16cc334c2bea45295789b89))
* **backlog:** surface classified EndReason in orphaned-triage stuck context ([#356](https://github.com/tstapler/stapler-squad/issues/356)) ([dcf4b0b](https://github.com/tstapler/stapler-squad/commit/dcf4b0bf29c918dbe25870fc84e03d5f08fee363))
* **backlog:** surface review verdict outcome/summary in bouncing stuck context ([#358](https://github.com/tstapler/stapler-squad/issues/358)) ([7178ead](https://github.com/tstapler/stapler-squad/commit/7178eadf1e0b3c2eb01ca7621a27078fc1d7ffae))
* **backlog:** surface staleness signal in blocked-spawn error ([#292](https://github.com/tstapler/stapler-squad/issues/292)) ([cf452de](https://github.com/tstapler/stapler-squad/commit/cf452dea732c9e02701f8c936124c42c58d997de))
* **backlog:** trigger auto-triage from MCP-created backlog items (BUG-061) ([#357](https://github.com/tstapler/stapler-squad/issues/357)) ([2b4ef51](https://github.com/tstapler/stapler-squad/commit/2b4ef51323cc94a7353bb507628ae01a1732bdee))
* **backlog:** validate repo_path is an absolute existing directory before triage ([#359](https://github.com/tstapler/stapler-squad/issues/359)) ([abbeed4](https://github.com/tstapler/stapler-squad/commit/abbeed45929bf5ed75ddac3cd3ad73cd2038c8c1))
* **detection:** recognize batched multi-tool-call summary lines as Active ([#385](https://github.com/tstapler/stapler-squad/issues/385)) ([dc75dad](https://github.com/tstapler/stapler-squad/commit/dc75dad148225ab0d9c56f55b41b0dbaeb8d67f9))
* **diff:** sanitize invalid UTF-8 in git diff output before proto marshal ([9f3845b](https://github.com/tstapler/stapler-squad/commit/9f3845bbfc3aea1094b3c7c1db8689b21e6cd10b))
* **e2e:** drop brittle exact-class fallback selector in SessionsPage ([#338](https://github.com/tstapler/stapler-squad/issues/338)) ([2621b7a](https://github.com/tstapler/stapler-squad/commit/2621b7abbaaa3fe043852c3130ec2c335bbf56cb))
* **escalation-reasoning:** sdd:6-verify findings — poller race, fragile mutation, shared category type ([#325](https://github.com/tstapler/stapler-squad/issues/325)) ([fc9198d](https://github.com/tstapler/stapler-squad/commit/fc9198dd7d687535e07b2d852004bd38d7b6f4c2))
* **github:** honor dynamically-added accounts in CreateSession host detection ([3536f4a](https://github.com/tstapler/stapler-squad/commit/3536f4a05df610584371ad7da4397abd4f56cec4))
* **github:** honor EnterpriseBaseURLOverride in graphQLURLForHost, isolate search index in tests ([#387](https://github.com/tstapler/stapler-squad/issues/387)) ([9c901ca](https://github.com/tstapler/stapler-squad/commit/9c901ca152133754b1a2c802b52ca3591bd8f5ad))
* **github:** include dynamically-added accounts in enterprise host detection ([a101f5e](https://github.com/tstapler/stapler-squad/commit/a101f5e22f8189122e41b2f927bb635d0d9c324b))
* **github:** serialize keychain access to close BUG-052 data race ([#287](https://github.com/tstapler/stapler-squad/issues/287)) ([db66eb3](https://github.com/tstapler/stapler-squad/commit/db66eb3ccb6ccf81e02679760d2a399d4582b037))
* **gogitstore:** canonicalize commondir path to fix cross-worktree store sharing ([77bd60a](https://github.com/tstapler/stapler-squad/commit/77bd60ab50e0d6cea534b2e67b6cc08577ac3c9b))
* **hooks:** stop URL-prefix collision from dropping/corrupting PostToolUse hook entries ([#329](https://github.com/tstapler/stapler-squad/issues/329)) ([65c0e01](https://github.com/tstapler/stapler-squad/commit/65c0e018f20aaff4b6865ccbe254278da5eaa5ca))
* **mcp:** allow report_pr_created to accept a fallback-branch PR with an audited override ([#351](https://github.com/tstapler/stapler-squad/issues/351)) ([645f211](https://github.com/tstapler/stapler-squad/commit/645f211f076bb0456c4aaa7695c38ea3ff53beea))
* **mcp:** close report_duplicate's CAS-race test flake via shared read seam ([#332](https://github.com/tstapler/stapler-squad/issues/332)) ([dcc939e](https://github.com/tstapler/stapler-squad/commit/dcc939e659f5f8172d0ca94fb32c5f735ea316f6))
* **notifications:** wrap header row and fix vertical scroll on narrow viewports ([#291](https://github.com/tstapler/stapler-squad/issues/291)) ([14e26b7](https://github.com/tstapler/stapler-squad/commit/14e26b7ba7c474118d57eebe84fbdbed5e32561c))
* **omnibar:** make suggested session names repo-first and owner-prefixed ([f0b67a3](https://github.com/tstapler/stapler-squad/commit/f0b67a3c4543557af282524e7d10d81ecc23ecc1))
* **repo:** drop LFS tracking and demo gifs to stop exceeding LFS budget ([#294](https://github.com/tstapler/stapler-squad/issues/294)) ([adebd19](https://github.com/tstapler/stapler-squad/commit/adebd196a9de158a0ff36717c1f8bc2a4544dcc3))
* **review-queue:** show Create Rule button for orphaned pre-deploy approvals ([#373](https://github.com/tstapler/stapler-squad/issues/373)) ([ee6d0bb](https://github.com/tstapler/stapler-squad/commit/ee6d0bb50ba7b07649d161261079ac6b796acdaa))
* **sdd:** remove unrelated context-compaction-detection file from prior commit ([3ef07de](https://github.com/tstapler/stapler-squad/commit/3ef07de64fc920aa1678430c1002c202dfb6c288))
* **services:** stop AnalyticsStore flush goroutine leak on SessionService shutdown ([#366](https://github.com/tstapler/stapler-squad/issues/366)) ([aeb5c1a](https://github.com/tstapler/stapler-squad/commit/aeb5c1a6ff958abfe9824b3562c0e4b6d526853e))
* **session:** exclude archived sessions from Review Queue polling ([#301](https://github.com/tstapler/stapler-squad/issues/301)) ([e6b1824](https://github.com/tstapler/stapler-squad/commit/e6b1824f641c46377834f8f17f7f613795bcecf7))
* **session:** register sessions with HistoryLinker and persist conversation UUID immediately ([d9816ec](https://github.com/tstapler/stapler-squad/commit/d9816ec779ad03d009873169a88b276c9d0b2322))
* **session:** stop nil GitWorktree panic in BenchmarkSessionRestorePerformance ([f3c08b8](https://github.com/tstapler/stapler-squad/commit/f3c08b8a6d9f955630849f86517b2fff26a438ad))
* **terminal:** cursor-sync post-resize snapshots so TUI repaints stop stacking ([#293](https://github.com/tstapler/stapler-squad/issues/293)) ([99c8d30](https://github.com/tstapler/stapler-squad/commit/99c8d30039787a4ca2bc3584ac8f34bea71d6a26))
* **tests:** fix flaky/failing tests across executor, tmux, gogitstore, and git packages ([dccee74](https://github.com/tstapler/stapler-squad/commit/dccee742a47e35f1001f2777da543607184ba1b3))
* **tests:** raise ManagedProcess_Wait timeout to 15s to reduce flakiness ([90ad5be](https://github.com/tstapler/stapler-squad/commit/90ad5be87d801fff03e531f2cfa1f995e07f906e))
* **tmux:** decouple pane-exit detection from reconnect backoff, close test-race ([#378](https://github.com/tstapler/stapler-squad/issues/378)) ([a2b8b8d](https://github.com/tstapler/stapler-squad/commit/a2b8b8dd4434909dcadc40abaa6f62724be75be2))
* **tmux:** guard PTY triple with ptmxMu to eliminate ptmx data race ([#377](https://github.com/tstapler/stapler-squad/issues/377)) ([5c1600c](https://github.com/tstapler/stapler-squad/commit/5c1600c1db6cc12eb003a389e17b5d25933b71bb))
* **tmux:** route production tmux exec calls through Binary()+ResolveSocket ([#363](https://github.com/tstapler/stapler-squad/issues/363)) ([2bab287](https://github.com/tstapler/stapler-squad/commit/2bab2878cd520fbfd582479c733087979846b7f4))
* **web-app:** add listGitHubCLIHosts mock to GitHubPRsSection.test.tsx ([#368](https://github.com/tstapler/stapler-squad/issues/368)) ([a10eb74](https://github.com/tstapler/stapler-squad/commit/a10eb74e1a7395d56dade4df39310b511786d347))
* **web-app:** move GitHubBadge to shared/ to fix boundaries/dependencies lint error ([84e107f](https://github.com/tstapler/stapler-squad/commit/84e107f8416be454a0b24f7704b1e18b9bf54306))
* **web-app:** un-quarantine BacklogEmptyState and SessionDetail.embedded suites ([#354](https://github.com/tstapler/stapler-squad/issues/354)) ([bf5b19f](https://github.com/tstapler/stapler-squad/commit/bf5b19f201bda366b9a290406cf5e32f2a60cbcd))


### Performance Improvements

* pool bufio.Scanner buffers to cut allocation churn ([5a4fb9d](https://github.com/tstapler/stapler-squad/commit/5a4fb9d6b93ed3102df1ac9576f4c0831a0cfa79))

## [1.40.1](https://github.com/tstapler/stapler-squad/compare/v1.40.0...v1.40.1) (2026-07-28)


### Bug Fixes

* **insights:** close pricing gaps and unaccounted costs on the Insights page ([#280](https://github.com/tstapler/stapler-squad/issues/280)) ([95ed72d](https://github.com/tstapler/stapler-squad/commit/95ed72d34fb224cced334016138b86a64896e67d))
* **notifications:** suppress dead-end notifications for headless review/triage sessions ([#227](https://github.com/tstapler/stapler-squad/issues/227)) ([5b4d9ea](https://github.com/tstapler/stapler-squad/commit/5b4d9ea307402a9bf9fce609f27c559d1f1bbb53))
* **session:** rebase pause/resume-500 fix onto the actor-based concurrency model ([#278](https://github.com/tstapler/stapler-squad/issues/278)) ([42b743d](https://github.com/tstapler/stapler-squad/commit/42b743d6b50620ebe0f55b5fb4c2192041f2d9cb))
* **web:** dead-band terminal resize loop, RPC dedup, and WebGL fallback ([#272](https://github.com/tstapler/stapler-squad/issues/272)) ([9651edd](https://github.com/tstapler/stapler-squad/commit/9651edd5ea2e485684545af235cc6b9155a8627e))

## [1.40.0](https://github.com/tstapler/stapler-squad/compare/v1.39.0...v1.40.0) (2026-07-27)


### Features

* **backlog:** add BacklogItemEvent proto schema and WatchBacklogItems RPC ([fd80654](https://github.com/tstapler/stapler-squad/commit/fd80654db228789043c59c14e2a1381939fce8ee))
* **backlog:** add backlogItemsSlice with normalized state and memoized selectors ([92fa823](https://github.com/tstapler/stapler-squad/commit/92fa8232567ad26abc0fb589049e1efcddd9678d))
* **backlog:** add column-transition fade to Kanban board on live status changes ([bf04a6a](https://github.com/tstapler/stapler-squad/commit/bf04a6a04caf375cf4f91b245924bebf5f9bc606))
* **backlog:** add flash-on-update visual treatment respecting prefers-reduced-motion ([fc370b9](https://github.com/tstapler/stapler-squad/commit/fc370b9d50306a82cd00bb73e8f91dfa0c364ee5))
* **backlog:** add ItemChangePublisher interface and event-bus adapter ([57ceff6](https://github.com/tstapler/stapler-squad/commit/57ceff66899a68466a93d1259069d895c27ad0d1))
* **backlog:** add useWatchBacklogItems hook with idle-staleness backstop ([d366c26](https://github.com/tstapler/stapler-squad/commit/d366c268d9f1eae19f7878fec6d560ba3012c7ee))
* **backlog:** configurable WIP cap + queued status for backlog work items ([#199](https://github.com/tstapler/stapler-squad/issues/199)) ([32405b1](https://github.com/tstapler/stapler-squad/commit/32405b161e4c02bb6f2ad033315bb194945d8e6f))
* **backlog:** expose item ID + deep link, restore board detail pane ([#216](https://github.com/tstapler/stapler-squad/issues/216)) ([b7bfb30](https://github.com/tstapler/stapler-squad/commit/b7bfb308e5380ccad74a35b4120b76dfafbc7cf7))
* **backlog:** fade out list rows that leave the active filter live (Epic 6.3) ([6da72a0](https://github.com/tstapler/stapler-squad/commit/6da72a00b9c7d41ff569674fd6afe5e9388a108f))
* **backlog:** implement WatchBacklogItems streaming RPC handler ([00c49a5](https://github.com/tstapler/stapler-squad/commit/00c49a5acd014cd9f41ed3beb914f1c08ebe05a2))
* **backlog:** mount ConnectionIndicator across all backlog live views ([36dabca](https://github.com/tstapler/stapler-squad/commit/36dabca490fa4fa5451b30577cc592a62fa93db5))
* **backlog:** PostToolUse git-drift steering hook for autonomous sessions ([1ac4bbd](https://github.com/tstapler/stapler-squad/commit/1ac4bbd483d14923b812a0e5234590f8fd5c376c))
* **backlog:** progressive disclosure + session diagnostics for item detail panel ([#208](https://github.com/tstapler/stapler-squad/issues/208)) ([8b37535](https://github.com/tstapler/stapler-squad/commit/8b37535575b47675866f2dec98d6b2e9ae0e2286))
* **backlog:** publish BacklogItemEvent from remaining mutation methods ([9e39106](https://github.com/tstapler/stapler-squad/commit/9e39106968ef4b0df7408fea0a8adf2186bff50e))
* **backlog:** publish BacklogItemEvent from TransitionBacklogItemStatus ([36286d6](https://github.com/tstapler/stapler-squad/commit/36286d634bd2077aa38f5a0d9782741b3db9a188))
* **backlog:** report_pr_created MCP tool + orphaned-PR reconciliation backstop ([547eeda](https://github.com/tstapler/stapler-squad/commit/547eeda578e7d4a4384082df074889dad8ee81d7))
* **backlog:** seed an sdd PipelineMode and an opt-in default-selection flag ([c2adbc7](https://github.com/tstapler/stapler-squad/commit/c2adbc7a6274e1d864a12de7f38595a01b43fb9b))
* **backlog:** wire /backlog list to live WatchBacklogItems stream ([6ab62d0](https://github.com/tstapler/stapler-squad/commit/6ab62d0f0fabb0268526fa942496e1571d131b09))
* **backlog:** wire /backlog/board to live WatchBacklogItems stream ([be7f46c](https://github.com/tstapler/stapler-squad/commit/be7f46c9becd6f8c17d4f2e408f832d27b7858ce))
* **backlog:** wire BacklogItemDetail to live WatchBacklogItems stream ([241bdb6](https://github.com/tstapler/stapler-squad/commit/241bdb6852179caf500ed2f2169e1e670c1364cf))
* **backlog:** wire BacklogItemPanel to live WatchBacklogItems stream ([31b774d](https://github.com/tstapler/stapler-squad/commit/31b774daeeefb8b13e50c9f40e97140db80b0cea))
* **events:** add BacklogItemChanged event type and payload ([ef2f9f7](https://github.com/tstapler/stapler-squad/commit/ef2f9f70b208bb501bb994504afb862cd9de94de))
* **git-history-cutover:** add 05-local-resync.sh for post-rewrite pull-down ([63581ed](https://github.com/tstapler/stapler-squad/commit/63581ed36fee3edd36dae65b8cd458c3dfc29f89))
* **session-list:** add collapsible category headers ([#211](https://github.com/tstapler/stapler-squad/issues/211)) ([bc31485](https://github.com/tstapler/stapler-squad/commit/bc314858d63ec2d448559eebc278b289c4982522))
* **session:** add workspace peer awareness across sessions ([#215](https://github.com/tstapler/stapler-squad/issues/215)) ([cce887b](https://github.com/tstapler/stapler-squad/commit/cce887bb74420c2b80c3e1f84d039a9b7948b903))
* **shell:** stream shell tabs through the control-mode pipeline ([716bd91](https://github.com/tstapler/stapler-squad/commit/716bd91271c194e556fade5e520ebac955c1dd67))
* **skills:** add git-history-cutover skill to drive the LFS purge runbook ([0a7026b](https://github.com/tstapler/stapler-squad/commit/0a7026b166e076b13c21787358adff6a82067f3e))
* **unfinished:** rebrand to "Up Next" with backlog queue + GitHub issue import ([#212](https://github.com/tstapler/stapler-squad/issues/212)) ([2d8560f](https://github.com/tstapler/stapler-squad/commit/2d8560f033c6e80b9257cb3c8ddd30e344febb96))
* **web:** always stream log/warn/error to server, gate only console.debug behind toggle ([30010bf](https://github.com/tstapler/stapler-squad/commit/30010bf207e128b8e85d2d7dca7a9eaae724c88e))
* **workflows:** add Simple/Advanced cron schedule widget ([#218](https://github.com/tstapler/stapler-squad/issues/218)) ([23ea31e](https://github.com/tstapler/stapler-squad/commit/23ea31ee1e53a6feed47d4e88309f4e0491bc05c))


### Bug Fixes

* **backlog:** add missing live-update flash to /backlog list rows ([ab13ec2](https://github.com/tstapler/stapler-squad/commit/ab13ec247d851a10b26dadb306c8ab5b448517bc))
* **backlog:** add missing readOnly prop to GateVerdictBox, backfill required mock fields ([175e698](https://github.com/tstapler/stapler-squad/commit/175e69882c08a6aaa6ea3400dabb270c881e3057))
* **backlog:** check for already-shipped work before reopening a closed PR ([365e98c](https://github.com/tstapler/stapler-squad/commit/365e98cf32d6941b319a81cf8c52ab02593a4c71))
* **backlog:** check RemediationBlocked(bouncing) before renotifying no-verdict review exits ([1b1fb20](https://github.com/tstapler/stapler-squad/commit/1b1fb209370326e3e55f73f488662ea50be54516))
* **backlog:** close remaining publish-hook bypasses on ItemSession mutations ([902a8de](https://github.com/tstapler/stapler-squad/commit/902a8de853a80582b52a63213e69b5c1e0ecdef1))
* **backlog:** close SkipReviewGate gap, surface fetch failures, link pipeline modes ([#273](https://github.com/tstapler/stapler-squad/issues/273)) ([ac0c9d0](https://github.com/tstapler/stapler-squad/commit/ac0c9d0facfec0aa85fdac450fb706137d1ee3fe))
* **backlog:** darken InlineNotice's accent text/icon color for WCAG AA contrast ([7013060](https://github.com/tstapler/stapler-squad/commit/70130601ec57749170c8f7771c97f893352b2975))
* **backlog:** debounce reconnecting-&gt;live flicker, announce status changes ([3bbc99a](https://github.com/tstapler/stapler-squad/commit/3bbc99af2958d1634a84802de503130b976f3c84))
* **backlog:** eager-load ItemSessions so live events don't blank verdict/triage data ([65c53b7](https://github.com/tstapler/stapler-squad/commit/65c53b74fa18b88bde4373c67273fbe029229f24))
* **backlog:** give stuck review-role autonomous_stuck rows a remediation path (BUG-048) ([36249ac](https://github.com/tstapler/stapler-squad/commit/36249ac1b5288490813a53dcd3e31d1b506f1db7))
* **backlog:** guard commit/push staging against already-tracked scaffolding files ([#206](https://github.com/tstapler/stapler-squad/issues/206)) ([92c1c71](https://github.com/tstapler/stapler-squad/commit/92c1c7113590b48bb2f51e5f4ee407eeda62c08f))
* **backlog:** harden TriggerReReview's diff/codebase-read path against a gone worktree ([fee6ad2](https://github.com/tstapler/stapler-squad/commit/fee6ad2ee2851408d7666cc65170b510c3a18725))
* **backlog:** implement GitHub issue import + reachable Approve Plan action ([#220](https://github.com/tstapler/stapler-squad/issues/220)) ([2f3fe9e](https://github.com/tstapler/stapler-squad/commit/2f3fe9e46c98e4b1623f2a7d525e75e91e4d5345))
* **backlog:** make main-sync a precondition of review, not a PR-fix side effect ([4aca93c](https://github.com/tstapler/stapler-squad/commit/4aca93cffa924c9ee154b518ccf2593acf711e9a))
* **backlog:** notify operator when reopen is blocked by a stale-but-alive work session ([86665d2](https://github.com/tstapler/stapler-squad/commit/86665d26dcd01acb69fa9cb7a8c373d6d2c6ca17))
* **backlog:** nudge work sessions toward isolated manual testing ([6c8e788](https://github.com/tstapler/stapler-squad/commit/6c8e788ffc1404c0bc57f1da3c935ec4eefbbc1f))
* **backlog:** pin edit-mode buffered-update banner outside scrollArea (Epic 6.4) ([cf37d10](https://github.com/tstapler/stapler-squad/commit/cf37d10052984c3dbb9da45291d5dfbdc1691251))
* **backlog:** publish live event when ReconcileStuckItems transitions status ([959715d](https://github.com/tstapler/stapler-squad/commit/959715dbac2aa082f13648166d775d07752d44c6))
* **backlog:** recalibrate stale-session thresholds + durable rework-block trace ([#219](https://github.com/tstapler/stapler-squad/issues/219)) ([b2a12ea](https://github.com/tstapler/stapler-squad/commit/b2a12eac2090109aacc808ec9b08d3714d182feb))
* **backlog:** record status-change audit events on all mutation paths ([#198](https://github.com/tstapler/stapler-squad/issues/198)) ([5d6b41e](https://github.com/tstapler/stapler-squad/commit/5d6b41eb860a7ff9f98c7c947709b645150a80c6))
* **backlog:** refuse codebase-read review fallback to shared main checkout (BUG-045) ([20eeaa8](https://github.com/tstapler/stapler-squad/commit/20eeaa8a22442114ac8ce7873dda9c2821e8583d))
* **backlog:** render queued/pr_pending/refining items on the kanban board ([23d173e](https://github.com/tstapler/stapler-squad/commit/23d173e3575515e1c2b62c2f96df9ae203cefba7))
* **backlog:** resolve any stuck reason on terminal status, not just autonomous_stuck/push_failed ([#204](https://github.com/tstapler/stapler-squad/issues/204)) ([a758b3a](https://github.com/tstapler/stapler-squad/commit/a758b3ae0d3b45ff21aca0c1b3111218490b8587))
* **backlog:** resolve orphaned push_failed rows on item completion ([#203](https://github.com/tstapler/stapler-squad/issues/203)) ([a5053cc](https://github.com/tstapler/stapler-squad/commit/a5053cc3de443ced34fb8eed26368f529617d2bd))
* **backlog:** restore status-change audit trail (events, triggeredBy, empty state) ([#214](https://github.com/tstapler/stapler-squad/issues/214)) ([c20be97](https://github.com/tstapler/stapler-squad/commit/c20be974f4eb64f152b8d0cf896fe43511c1958c))
* **backlog:** show gate verdict in BacklogItemPanel ([e71c06b](https://github.com/tstapler/stapler-squad/commit/e71c06b44dfcb8182c91a39c43ab9331704fa6be))
* **backlog:** show last review verdict read-only after item leaves review status ([897d3de](https://github.com/tstapler/stapler-squad/commit/897d3de803f903a01b8cc6ed9448c2b6bd5fb125))
* **backlog:** stop a fresh worktree's own base commit from reading as shipped ([31fb6d4](https://github.com/tstapler/stapler-squad/commit/31fb6d4a74c4434b5e8a9a83aa7f41fc78e67de0))
* **backlog:** stop abandoned_review from burning its budget on respawns the bouncing gate will discard ([d9aa2b5](https://github.com/tstapler/stapler-squad/commit/d9aa2b50cbe341e5e4086214161c0eb23610ace8))
* **backlog:** stop AutonomousDriver's orchestrator-inferred DONE from forcing premature review ([#222](https://github.com/tstapler/stapler-squad/issues/222)) ([03e6414](https://github.com/tstapler/stapler-squad/commit/03e64143d41d2f1e5638875a14d6e9c1791b2b44))
* **backlog:** stop flagging bouncing items whose PR already merged ([e310108](https://github.com/tstapler/stapler-squad/commit/e31010815e376c6c28c5e59d0e97622f97911329))
* **backlog:** stop pr_pending items from losing their PR reference forever ([b235f86](https://github.com/tstapler/stapler-squad/commit/b235f86aa02be83a7629f2baaf7995b5ca11e9fa))
* **backlog:** stop the stuck-review liveness checker from starving review-gate sessions ([b653b4f](https://github.com/tstapler/stapler-squad/commit/b653b4fa5ba3abe05bfca1dd284e113ee69ca60c))
* **backlog:** stop trusting a stale base-commit SHA as proof of shipped work ([eda0e0e](https://github.com/tstapler/stapler-squad/commit/eda0e0e1bcb90b3d0fb317f0c361d7f2a2cec080))
* **backlog:** stop unprocessed-review-verdict sweep from renotifying the same dead session every tick ([78f5bf7](https://github.com/tstapler/stapler-squad/commit/78f5bf7be3e1da8ca9130d87db5c7bdc4a4344d7))
* **backlog:** stop wasted rework cycles from two review-reconciliation gaps ([3203fbe](https://github.com/tstapler/stapler-squad/commit/3203fbe260683b714ba97ee5e0b0ee71f982b0d1))
* **backlog:** stop WatchBacklogItems hanging when nothing to report ([3df0d29](https://github.com/tstapler/stapler-squad/commit/3df0d290673fece745f81c5e80d5194d8c0d4f38))
* **backlog:** surface queued items permanently blocked by the planning gate ([68f1c9a](https://github.com/tstapler/stapler-squad/commit/68f1c9a7e874028b62af72314e94160ba5e59444))
* **backlog:** surface silent status-transition write failures instead of only logging ([#275](https://github.com/tstapler/stapler-squad/issues/275)) ([927b2c7](https://github.com/tstapler/stapler-squad/commit/927b2c70d67897bd7a57d1d1c46fa4a85ce5503d))
* **backlog:** surface swallowed AutoReopenAfterFailedReview spawn+rollback failures ([3b7f3ba](https://github.com/tstapler/stapler-squad/commit/3b7f3baef0b3f5683a365b191a74d20ab0b02d5a))
* **backlog:** unstick bouncing items whose code shipped without a PR ([fdf3522](https://github.com/tstapler/stapler-squad/commit/fdf352203484952072e018afd06ea81266729e54))
* **backlog:** update remaining TransitionBacklogItemStatus call sites for merged 5-arg signature ([3b6efd6](https://github.com/tstapler/stapler-squad/commit/3b6efd682d38736a023e3428ad1d95e7f0d3675c))
* **backlog:** wire orphaned_triage into the remediation backoff framework ([#274](https://github.com/tstapler/stapler-squad/issues/274)) ([f528f74](https://github.com/tstapler/stapler-squad/commit/f528f74eced4c4d59b6e5a4fb32e82bb2f9701ae))
* **backlog:** wire pr_pending_no_pr remediation action ([df9f558](https://github.com/tstapler/stapler-squad/commit/df9f5588e70144e8d9f0d0d30443cfb6fe8fdb8e))
* **ci:** skip LFS checkout in build/benchmark jobs that don't need it ([#276](https://github.com/tstapler/stapler-squad/issues/276)) ([5885c20](https://github.com/tstapler/stapler-squad/commit/5885c20314878b81d59f47a34b31272bf0d6f3a4))
* **gogitstore:** replace direct exec.Command with safeexec.CommandContext ([#223](https://github.com/tstapler/stapler-squad/issues/223)) ([42808a2](https://github.com/tstapler/stapler-squad/commit/42808a249e35cf6488615c5ea1cac57b9975ddd6))
* **headless:** surface swallowed ctx-timeout errors, revert bypassPermissions, add failure telemetry ([#221](https://github.com/tstapler/stapler-squad/issues/221)) ([2403d8f](https://github.com/tstapler/stapler-squad/commit/2403d8f4d20a78c87b0a5a1cecc8d3ee3bd5e985))
* **mcp:** resolve terminal tool mutations against the live instance, not a fresh deferred-start reload ([76c9076](https://github.com/tstapler/stapler-squad/commit/76c9076fb8ec26f82d0819532ce90587de944235))
* **omnibar:** bound worktree/session-create requests to fix indefinite hangs ([#207](https://github.com/tstapler/stapler-squad/issues/207)) ([3482017](https://github.com/tstapler/stapler-squad/commit/3482017504c9404036ca96609d7d6503e88cb0a3))
* **server:** bind both loopback addresses on dual-stack hosts ([9d3b455](https://github.com/tstapler/stapler-squad/commit/9d3b45528a2dbb2fc7f4d5566a9512fe64d6d4b6))
* **session:** avoid tmux command-too-long failure on large claude prompts ([219e4d9](https://github.com/tstapler/stapler-squad/commit/219e4d96209f7eecf4d775a74b2b3a9dd03ceb45))
* **session:** keep external tmux streamers in sync with shell lifecycle ([187f9c4](https://github.com/tstapler/stapler-squad/commit/187f9c40b75fb7a32280a5ffd4147431930df08f))
* **session:** notify backlog lifecycle listeners on operator-initiated session stop ([dd32916](https://github.com/tstapler/stapler-squad/commit/dd32916175cea39c86e98169dfc9434ec324257e))
* **session:** rate-limit backlog nudge retry on SendKeys failure (BUG-041) ([b8763c6](https://github.com/tstapler/stapler-squad/commit/b8763c63d1a2de3317a9d7c007d0d3786c2212f4))
* **session:** refuse to persist a worktree session's WorkingDir if it escaped the worktree ([e67f85e](https://github.com/tstapler/stapler-squad/commit/e67f85efaac069840213bc3fd6e07d621bf7bb09))
* **session:** split autonomous-driver turn injection into separate paste+submit writes ([96a2d22](https://github.com/tstapler/stapler-squad/commit/96a2d223684a75eb0c958dac337b6924dac941a9))
* **session:** use carriage return not newline to submit WriteToSession input ([4d2fab6](https://github.com/tstapler/stapler-squad/commit/4d2fab668a527795eb9db4d3010d5ecbf14fca5e))
* **shell:** fall back to capture-pane polling after early control-mode exit ([d146b96](https://github.com/tstapler/stapler-squad/commit/d146b96139a3d497ccc29e1a90b6ff5e607b4fb2))
* **terminal:** fix xterm theme flip and unpainted rows beyond 80x24 ([01cc299](https://github.com/tstapler/stapler-squad/commit/01cc299a779480e79863336ca920a9148b181efb))
* **tmux:** kill orphaned control-mode clients left over from a prior process instance ([b6e76be](https://github.com/tstapler/stapler-squad/commit/b6e76be7ddf8aba4cd51f6421309b160a4a8f1cf))
* **unfinished:** fix mobile sizing on Unfinished page and its modals ([#210](https://github.com/tstapler/stapler-squad/issues/210)) ([aa976a7](https://github.com/tstapler/stapler-squad/commit/aa976a7ac52f93d164d49580416f881843faae7a))
* **unfinished:** stop the scanner's watch list from growing forever ([8fd954d](https://github.com/tstapler/stapler-squad/commit/8fd954de61f9167365335a8befb1f2777d3b49ce))

## [1.39.0](https://github.com/tstapler/stapler-squad/compare/v1.38.0...v1.39.0) (2026-07-21)


### Features

* **backlog:** add durable ship-status widget for done items ([e5d72b2](https://github.com/tstapler/stapler-squad/commit/e5d72b24890beffa2371c866b0abf62b77a46fa0))
* **backlog:** auto-archive done items after 3 days, fix archived-item leak in default view ([#194](https://github.com/tstapler/stapler-squad/issues/194)) ([3dd9285](https://github.com/tstapler/stapler-squad/commit/3dd9285e58a02bbc2b2e5072762e7868769ad9a0))
* **backlog:** automated push_failed remediation with backoff gate ([#187](https://github.com/tstapler/stapler-squad/issues/187)) ([7c3508a](https://github.com/tstapler/stapler-squad/commit/7c3508a0dce2c1317f1d426b8eebdebd1e771af8))
* **backlog:** configurable rework cap + surface review verdicts to running sessions ([d0d2237](https://github.com/tstapler/stapler-squad/commit/d0d22371514f74267f834692ad7869972cfe2491))
* **backlog:** opt-in auto-create-PR policy for Review Queue ([#159](https://github.com/tstapler/stapler-squad/issues/159)) ([809b8a3](https://github.com/tstapler/stapler-squad/commit/809b8a344e92018e50e30177283b41f9c8e9f314))
* **backlog:** Phase A stuck-item auto-remediation with exponential backoff ([#185](https://github.com/tstapler/stapler-squad/issues/185)) ([b0f2678](https://github.com/tstapler/stapler-squad/commit/b0f2678567dd81e10848a4742df000cdb1607f48))
* **backlog:** richer ship-status widget — commit list + working diff view ([2072651](https://github.com/tstapler/stapler-squad/commit/2072651b4451693a7eabbec4ceb55459fba8e65a))
* **backlog:** route the automatic review gate through PipelineEngine and surface an empty-pipeline-modes hint ([#178](https://github.com/tstapler/stapler-squad/issues/178)) ([ad01a13](https://github.com/tstapler/stapler-squad/commit/ad01a1310d29d3e977381e1e83b02b4c87ba2511))
* **backlog:** self-service "Ship PR" action on the item detail page ([311228f](https://github.com/tstapler/stapler-squad/commit/311228f421753ba2e3eb9eb711e4fc04a27dbcdd))
* **backlog:** tell the agent to sync with main via the existing context file ([58ca3f1](https://github.com/tstapler/stapler-squad/commit/58ca3f1cd27147c330b91d42a30e8b35f332d2d0))
* **file-browser:** line-count badges, sort/filter, diff gutter markers, backlog status badges ([6272b9c](https://github.com/tstapler/stapler-squad/commit/6272b9ce555bfeb5d65ce586b7a23e200ac2c910))
* **scripts:** add sync-worktrees to merge main into every worktree ([f4395e6](https://github.com/tstapler/stapler-squad/commit/f4395e65c4a0b8738a07bbcb0af45edebaf22a1f))
* **server:** add actuator-style /actuator/health and /actuator/metrics ([d0baa1c](https://github.com/tstapler/stapler-squad/commit/d0baa1c48fa9860fd10ec57f51de2723d66e9334))
* **telemetry:** add an OTel MeterProvider alongside the existing tracer ([64eb073](https://github.com/tstapler/stapler-squad/commit/64eb073827be341608cee3815f90114c9bfe7945))
* **unfinished:** expose blobCache hit/miss stats via /debug/blob-cache ([367af95](https://github.com/tstapler/stapler-squad/commit/367af95e35578e5026e8d4e0c25adcaeb00d56ca))
* **vcs-widget:** 5 stateless sub-components (Phase 2 Epic 2.1) ([94f4e0b](https://github.com/tstapler/stapler-squad/commit/94f4e0bd932d21f78d164dc462fccbe25ae1e61d))
* **vcs-widget:** CaptureShipSnapshot + ReconcilePRPending wiring (Phase 3.3) ([2984f3d](https://github.com/tstapler/stapler-squad/commit/2984f3d9dd97149b5839c6085e14a852f21e8d66))
* **vcs-widget:** feature registry entries + Playwright e2e coverage (Phase 5) ([2a6df86](https://github.com/tstapler/stapler-squad/commit/2a6df86fc26204679f5afd3cfb864bbd15b04a3d))
* **vcs-widget:** FileStatsBetween go-git diff-stat helper (Phase 3.2) ([af072f2](https://github.com/tstapler/stapler-squad/commit/af072f2b43509136b13ba84e3a238c4ac4af7c87))
* **vcs-widget:** populate durable snapshot fields in GetBacklogItemShipStatus (Phase 3.4) ([8221b78](https://github.com/tstapler/stapler-squad/commit/8221b789064380af9238370015e7ffe0b37dca04))
* **vcs-widget:** proto + ent schema for durable ship-snapshot fields (Phase 3.1) ([191e34f](https://github.com/tstapler/stapler-squad/commit/191e34f47a8f9628d6be4be831a5e5a46cfaecc7))
* **vcs-widget:** render durable snapshot data + capture-failure copy (Phase 4) ([ac1a0d3](https://github.com/tstapler/stapler-squad/commit/ac1a0d3533c22876567114bf0ea41c08a0cffea1))
* **vcs-widget:** VcsWidget top-level composition (Phase 2 Story 2.2.1) ([cff0e16](https://github.com/tstapler/stapler-squad/commit/cff0e164fdffa78178bbee14748ae15e4198b0f9))
* **vcs-widget:** VcsWidgetData types, adapters, and mergeability derivation (Phase 1) ([df47728](https://github.com/tstapler/stapler-squad/commit/df477286e7971d2a7d474aa4486fc6ff58d3a22e))
* **vcs-widget:** wire VcsWidget compact mode into Unfinished item detail (Phase 2 Story 2.2.4) ([b17d72b](https://github.com/tstapler/stapler-squad/commit/b17d72b95bd867d93321ffb6521097b054b91cda))
* **vcs-widget:** wire VcsWidget into Backlog item detail (Phase 2 Story 2.2.3) ([f752bb6](https://github.com/tstapler/stapler-squad/commit/f752bb6c9d50419f0d5c43725a1331386ae4b1ab))
* **vcs-widget:** wire VcsWidget into Session detail VCS tab (Phase 2 Story 2.2.2) ([9d67a5a](https://github.com/tstapler/stapler-squad/commit/9d67a5a97fb7db9bba8c3bd2a3aacbbe37c1afbf))
* **vcs:** rich file status treatment and per-file diff stats in VcsPanel ([#161](https://github.com/tstapler/stapler-squad/issues/161)) ([752c1f7](https://github.com/tstapler/stapler-squad/commit/752c1f75be2b74ece1f004fd2e73edafd2aaafdd))


### Bug Fixes

* **backlog,settings:** dedup push-failure toast, fix empty diff modal, add config-tab timeout ([#179](https://github.com/tstapler/stapler-squad/issues/179)) ([7a06815](https://github.com/tstapler/stapler-squad/commit/7a06815fc0d42a875b15445bdf5489f0177ca28c))
* **backlog:** archive work sessions so they stop accumulating forever ([#191](https://github.com/tstapler/stapler-squad/issues/191)) ([19a0b68](https://github.com/tstapler/stapler-squad/commit/19a0b686ac7ec44b6817c51f93dd7262304b9627))
* **backlog:** auto-remediate stale work sessions instead of notify-only ([#196](https://github.com/tstapler/stapler-squad/issues/196)) ([410db67](https://github.com/tstapler/stapler-squad/commit/410db67b955bc5b6083be5ba8764a1d828daca9e))
* **backlog:** auto-resolve autonomous_stuck rows once the item finishes ([#200](https://github.com/tstapler/stapler-squad/issues/200)) ([721e6f9](https://github.com/tstapler/stapler-squad/commit/721e6f9217ef553a6990984a3a86ccb702b14f6d))
* **backlog:** auto-respawn review for items stuck abandoned in review ([#168](https://github.com/tstapler/stapler-squad/issues/168)) ([fc8c12a](https://github.com/tstapler/stapler-squad/commit/fc8c12ae2fc3ed5cf94666d3cafd9ae776f22213))
* **backlog:** close TOCTOU race that let a stale reopen clobber an already-shipped item ([#197](https://github.com/tstapler/stapler-squad/issues/197)) ([ce4783c](https://github.com/tstapler/stapler-squad/commit/ce4783c2fba379aa8ae102c99d346373aaf6e719))
* **backlog:** give agent sessions a bounded escape hatch out of the review loop ([#189](https://github.com/tstapler/stapler-squad/issues/189)) ([4f786f0](https://github.com/tstapler/stapler-squad/commit/4f786f0bb8675ad49638f30513841f039bedff7b))
* **backlog:** per-action + per-card pending state and toast feedback ([#167](https://github.com/tstapler/stapler-squad/issues/167)) ([68c339f](https://github.com/tstapler/stapler-squad/commit/68c339fff4aca4a42db2787747dae3106df3ebf2))
* **backlog:** recover PR-lifecycle drift when a real PR outlives its status ([#202](https://github.com/tstapler/stapler-squad/issues/202)) ([01db9b7](https://github.com/tstapler/stapler-squad/commit/01db9b7febad723a11362a42693012424ee32062))
* **backlog:** require code verified on main, not just PrURL set, before done ([95f23a2](https://github.com/tstapler/stapler-squad/commit/95f23a21ca13b31cd583c910441568dd8ff938ce))
* **backlog:** resolve autonomous_stuck rows when the pipeline later succeeds ([#177](https://github.com/tstapler/stapler-squad/issues/177)) ([a1c5cfe](https://github.com/tstapler/stapler-squad/commit/a1c5cfefc6f84206e47b63de9a67b8a9611309c8))
* **backlog:** reuse the same branch across rework/reopen spawns ([3675da9](https://github.com/tstapler/stapler-squad/commit/3675da970cda04ed30d17f992f0d38a810b61e17))
* **backlog:** self-heal already-tracked scaffolding files, add CI backstop ([#195](https://github.com/tstapler/stapler-squad/issues/195)) ([bd7933c](https://github.com/tstapler/stapler-squad/commit/bd7933c3c55de8f6c2ac02b88c2679fcc0480d17))
* **backlog:** serialize SpawnSessionFromItem per item to close a duplicate-work-session race ([#182](https://github.com/tstapler/stapler-squad/issues/182)) ([0f7d167](https://github.com/tstapler/stapler-squad/commit/0f7d167a2b1f79380e92fe035dace5113c56bbdb))
* **backlog:** set SkipTriage on tests that drive explicit status transitions ([#181](https://github.com/tstapler/stapler-squad/issues/181)) ([4574e0e](https://github.com/tstapler/stapler-squad/commit/4574e0eaf985d53c344a6c7400b41e9d5feaff9a))
* **backlog:** ship PASS-verdict PRs via a headless agent run before the mechanical fallback ([#193](https://github.com/tstapler/stapler-squad/issues/193)) ([1c310eb](https://github.com/tstapler/stapler-squad/commit/1c310eb5138d1c551441ef424fb56aee81a5dd5d))
* **backlog:** stop deleting a rework's worktree out from under itself ([653d04e](https://github.com/tstapler/stapler-squad/commit/653d04e13e457f712662257f07373a7421a2732f))
* **backlog:** stop the autonomous-driver bounce loop on turn-cap stops ([#180](https://github.com/tstapler/stapler-squad/issues/180)) ([dd3a287](https://github.com/tstapler/stapler-squad/commit/dd3a287f6a7645348cc9077c3ca1ee21995c6c89))
* **backlog:** sync PR branch with main before respawning a fix session ([#163](https://github.com/tstapler/stapler-squad/issues/163)) ([eb5c3bd](https://github.com/tstapler/stapler-squad/commit/eb5c3bd657b809f616385003048defed78d82681))
* **backlog:** tombstone confirmed-dead sessions in the stuck-item sweep ([a6e65dc](https://github.com/tstapler/stapler-squad/commit/a6e65dccd69d63f063a82e994b936e564d925f06))
* **backlog:** transition item to pr_pending when PR created via RunOneShot ([#160](https://github.com/tstapler/stapler-squad/issues/160)) ([0fd35e7](https://github.com/tstapler/stapler-squad/commit/0fd35e7edfd9b18c7fc38d7b128bafdeec0993cf))
* **backlog:** use earliest work session's base SHA for item diffs ([#188](https://github.com/tstapler/stapler-squad/issues/188)) ([ff684ee](https://github.com/tstapler/stapler-squad/commit/ff684ee907dc55809d9919d6b39cd4053d7b52ed))
* **git:** don't reuse a worktree left locked by an interrupted `worktree add` ([1375fee](https://github.com/tstapler/stapler-squad/commit/1375fee7b2984de4d9fbfe348d68e445b262b364))
* **mcp:** add missing backlogEnabled arg to NewCore call in integration test ([#192](https://github.com/tstapler/stapler-squad/issues/192)) ([468a39a](https://github.com/tstapler/stapler-squad/commit/468a39a94426a394458d80859950216a119d3798))
* **notifications:** thread backlog item ID as sessionID for coalescing ([#183](https://github.com/tstapler/stapler-squad/issues/183)) ([c8be796](https://github.com/tstapler/stapler-squad/commit/c8be796739f1c185c8922d54567f4414ce6f1843))
* **perf:** remove per-call logging from ClaudeCommandBuilder.Build ([d74c020](https://github.com/tstapler/stapler-squad/commit/d74c020074dc7d097f3bde69a941a8ffabdd7199))
* **session:** close ReviewState data race in HibernationSweeper and ReviewQueuePoller ([#186](https://github.com/tstapler/stapler-squad/issues/186)) ([d132bcb](https://github.com/tstapler/stapler-squad/commit/d132bcb03e1e024d4001c95af78bccf89be3ae1f))
* **session:** fail sessions loudly instead of silently landing in $HOME ([6fc7ce9](https://github.com/tstapler/stapler-squad/commit/6fc7ce960bdc9f7882c98dc0f6a6dd47bfef2994))
* **sessions:** named instances (e2e/preview/coverage) must not sweep the shared tmux socket ([9e0df51](https://github.com/tstapler/stapler-squad/commit/9e0df515db1343e98b3eb0ddbe2c6a73200cb62e))
* **test:** close a second git auto-maintenance trigger and harden fixture-rebuild cleanup in gogitstore ([#201](https://github.com/tstapler/stapler-squad/issues/201)) ([5d5ae4d](https://github.com/tstapler/stapler-squad/commit/5d5ae4d0b1fd43482ebaeb95aaf33b0afd6d7c74))
* **test:** disable gc.auto in gogitstore fixtures to stop concurrent-repack pack-count flakes ([#190](https://github.com/tstapler/stapler-squad/issues/190)) ([79594d8](https://github.com/tstapler/stapler-squad/commit/79594d873acca2f550aaa66d0a9f119311462353))
* **test:** share one tmux-socket reaper across session, session/mux, session/tmux ([b8b7077](https://github.com/tstapler/stapler-squad/commit/b8b7077d4051d7a9ea28ea84afb73bfb73bbf7b4))
* **test:** stop DefaultCapabilitySelfCheck singleton from poisoning backlog tests ([e164c2e](https://github.com/tstapler/stapler-squad/commit/e164c2efd4023a5d6efb1f3e4dd82cc3db8739b9))
* **test:** stop gogitstore heap-benchmark tests flaking under CI load ([#162](https://github.com/tstapler/stapler-squad/issues/162)) ([5908c76](https://github.com/tstapler/stapler-squad/commit/5908c762f983caa7d45ea6eb248834885bdaa95a))
* **test:** update FallbackBehaviorWhenWorktreePathMissing for the new fail-loud contract ([b70ef33](https://github.com/tstapler/stapler-squad/commit/b70ef3372097084f90356dc125b4d9b046776bd9))
* **vcs-widget:** close 3 parity gaps — browse-files wiring, deleted-branch copy, last-commit fallback ([ffb4f6c](https://github.com/tstapler/stapler-squad/commit/ffb4f6c5449e2cfa0eb0713220fa26ac470d4ce2))
* **vcs-widget:** fire neutral no-history copy on missing snapshot alone ([a254aba](https://github.com/tstapler/stapler-squad/commit/a254abaa3864543922f54eae117743dcb3d2983f))


### Performance Improvements

* **unfinished:** stop wiping blobCache on HEAD move, bound it with a fair-share LRU ([e5ddfe9](https://github.com/tstapler/stapler-squad/commit/e5ddfe92b56da39de2b382cdc7995211b829e9da))

## [1.38.0](https://github.com/tstapler/stapler-squad/compare/v1.37.0...v1.38.0) (2026-07-17)


### Features

* **backlog:** add pipeline-mode selector, management UI, and what-ran surface ([54a34cc](https://github.com/tstapler/stapler-squad/commit/54a34cc47e563039adf3f6bbc85d4086cbf614d9))
* **backlog:** add PipelineMode CRUD RPCs with structural validation ([edcf2f2](https://github.com/tstapler/stapler-squad/commit/edcf2f233e18945c8905bd70b7c25edfb41eeb57))
* **backlog:** add PipelineMode data model and PipelineEngine seam ([37daaed](https://github.com/tstapler/stapler-squad/commit/37daaed8dfdcee61cdffcc5fa33f719aa5b70b30))
* **backlog:** durable stuck-item visibility on /unfinished ([a0ebca8](https://github.com/tstapler/stapler-squad/commit/a0ebca880b0aeb58591272e9b56d304a72bc9c42))
* **backlog:** grant reviewer bounded codebase read access on empty-diff reviews ([#155](https://github.com/tstapler/stapler-squad/issues/155)) ([9697b86](https://github.com/tstapler/stapler-squad/commit/9697b869bce12b0f242ef697b249a255c863d9dd))
* **backlog:** opt-in auto-spawn-session toggle + fix a partial-update clobbering bug ([b28ace2](https://github.com/tstapler/stapler-squad/commit/b28ace2f5679a307a79b06ba494c2cee9c032757))
* **backlog:** standing detector for orphaned triage sessions ([60c8a2a](https://github.com/tstapler/stapler-squad/commit/60c8a2ab729237f3b19f3f92a81883e31c477243))
* **unfinished:** control gogitstore's mmap index via feature flags ([9da5dfa](https://github.com/tstapler/stapler-squad/commit/9da5dfacef9f23eee1f7204c21136b9c7bdc3dd9))
* **unfinished:** gogitstore production hardening — eviction, refcounting, mmap index ([97251a5](https://github.com/tstapler/stapler-squad/commit/97251a542b43d2bfd385a5d82c4fefe33ffcdc6f))


### Bug Fixes

* **actor:** route MCP server URL backfill through SetMCPServerURL ([c1c9e5e](https://github.com/tstapler/stapler-squad/commit/c1c9e5eb968fd70b5f810bb3558ee34cdc80aeb4))
* auto-regenerate ent ORM code on build (self-heal missing packages) ([81fa981](https://github.com/tstapler/stapler-squad/commit/81fa981a6a7e5d00b664f8cda3b92268824a84b4))
* **backlog:** auto-transition re-review PASS verdict to done; close bucket-2 manual-gates audit ([4d1501a](https://github.com/tstapler/stapler-squad/commit/4d1501a9ee489ea90ec363d2b31b9f9d45283836))
* **backlog:** AutoReopenForPRFix skips status churn when a fix is already active ([f8f788a](https://github.com/tstapler/stapler-squad/commit/f8f788ab46683e944f77acd1f20c73da88623170))
* **backlog:** distinguish real lookup failures from expected not-linked case ([d13755d](https://github.com/tstapler/stapler-squad/commit/d13755da8caf6ada2199abf5cf55693d41ed3377))
* **backlog:** notify on silent auto-merge fallback; dedup stuck-resolve idiom ([47bbe05](https://github.com/tstapler/stapler-squad/commit/47bbe05dfd42a7b79fff664f9e12009421ff98b4))
* **backlog:** notify operator when post-triage persistence fails ([11570a2](https://github.com/tstapler/stapler-squad/commit/11570a2c3b004ec50e58a4008ac4a9e5635bbb54))
* **backlog:** reconcile review-session-spawn refactor with pipeline-mode wiring ([7042dc8](https://github.com/tstapler/stapler-squad/commit/7042dc8c000df67ff810c0d660da1c8489c769f2))
* **backlog:** surface status-transition failure in autonomous-complete notification ([5a809a6](https://github.com/tstapler/stapler-squad/commit/5a809a6d0277794168fa2f5d313c40c28b1c7560))
* **backlog:** tombstone dead work sessions blocking respawn ([af426f2](https://github.com/tstapler/stapler-squad/commit/af426f27aea0152269179acf699e1bde4ffd0e4f))
* **backlog:** unrecognized session role still notifies the operator ([3295389](https://github.com/tstapler/stapler-squad/commit/329538912876a8d6ed6aa6ad6268e50839edd29c))
* **ci:** bump release build Go version to match go.mod ([7cde747](https://github.com/tstapler/stapler-squad/commit/7cde7473da66c24944ec3fab19be668d6f10ff65))
* **ci:** fetch the tmux submodule in every checkout that needs it ([8c30912](https://github.com/tstapler/stapler-squad/commit/8c309121f233a983bb911f8b0691b616427c0981))
* **ci:** make release builds structurally independent of tag-push recursion ([03ec5ab](https://github.com/tstapler/stapler-squad/commit/03ec5abfa791b6fd6b8ccc9ff2e41920fb5776c3))
* extract full tmux release tarball, not just configure ([c9a2528](https://github.com/tstapler/stapler-squad/commit/c9a2528cfc39e7968e2ba8f681638ccbb8071e22))
* **git:** stop deleting worktree branches on cleanup/reset ([a1e8efd](https://github.com/tstapler/stapler-squad/commit/a1e8efdf79eee2f22e34debea55df2f26914743a))
* **lint:** clear golangci-lint findings blocking CI ([3657cb0](https://github.com/tstapler/stapler-squad/commit/3657cb0ee8372d0cf938b1b1f0defef1be8a46dd))
* re-register third_party/tmux as a real git submodule gitlink ([7058d92](https://github.com/tstapler/stapler-squad/commit/7058d92fee95f47cc2e741c1d11afbd0872d17c1))
* remove broken Bazel/rules_foreign_cc tmux build path ([c4adbbf](https://github.com/tstapler/stapler-squad/commit/c4adbbfca5b35a3ca7578bf5c17c56e557d8a637))
* simplify build-tmux Makefile target and stamp prerequisite ([5e69576](https://github.com/tstapler/stapler-squad/commit/5e695769bda25e1e51ee1316fd247aa5e3bc8602))
* **test:** derive MCP tool count from registration, not a hardcoded literal ([e2302f0](https://github.com/tstapler/stapler-squad/commit/e2302f0a37ff1863383c36c88b7e88950e599bd7))
* **test:** eliminate two more tmux integration test flakes ([1f91b1b](https://github.com/tstapler/stapler-squad/commit/1f91b1b0a357300bb0f9a1c62c3cf999ad7513a3))
* **test:** retry transient git-gc failures in gogitstore test fixtures ([b78b6c8](https://github.com/tstapler/stapler-squad/commit/b78b6c8dbf8118871ac7a079f6694e60cf0c65c5))
* **test:** stimulate PTY output in TestStreamTerminal_SendsRawOutput to eliminate a real flake ([7ff0ac9](https://github.com/tstapler/stapler-squad/commit/7ff0ac99d5f337cd126c658cc9d9d8184b215dae))
* **test:** update MCP tool count assertion to 26 ([6a00974](https://github.com/tstapler/stapler-squad/commit/6a00974e59eb2a3d487f7e9aae1a55466e2f2f08))
* **tmux:** recover EnsureServerRunning from a transient check-race ([0d1272b](https://github.com/tstapler/stapler-squad/commit/0d1272b5f7b82e100aac4c8846b0a8ec481f980a))
* **unfinished:** harden gogitstore mmap index for production readiness ([cfa0121](https://github.com/tstapler/stapler-squad/commit/cfa01210ee88530af21c5f3a15bedc2dedba0f37))
* **unfinished:** memory-based cache eviction and event-driven scanning ([c998fa9](https://github.com/tstapler/stapler-squad/commit/c998fa900c5e90b268d0f59e6f151cdd141a6d80))
* **unfinished:** shrink and share go-git's per-repo object cache ([ed6d85a](https://github.com/tstapler/stapler-squad/commit/ed6d85ae9d66866dfed2588b6aa95ac38ff81f8c))

## [1.37.0](https://github.com/tstapler/stapler-squad/compare/v1.36.0...v1.37.0) (2026-07-14)


### Features

* **agy,opencode:** add comprehensive CLI parity for Antigravity and OpenCode ([#135](https://github.com/tstapler/stapler-squad/issues/135)) ([38d8a29](https://github.com/tstapler/stapler-squad/commit/38d8a297b67d1fdbb13811a12ce0d7ddb5273222))
* **alias:** add name_prefix field + fix session name oscillation ([9c730be](https://github.com/tstapler/stapler-squad/commit/9c730bec10bbb84e7a8e3ab4a48015b542057602))
* **analytics:** bulk rule creation + page density improvements ([7ae2910](https://github.com/tstapler/stapler-squad/commit/7ae2910e41afd07b0ec1fa3495426a3f8a62d055))
* **analytics:** program detail panel + copilot review fixes ([2774602](https://github.com/tstapler/stapler-squad/commit/2774602a7b4f4cd89baf5d3f8abcabfa21e6a052))
* **analytics:** program detail panel with subcommand drill-down ([29c7af8](https://github.com/tstapler/stapler-squad/commit/29c7af8c25f81b935b048e8a23e27eab06e11a48))
* **analytics:** unify activity tables into single filterable view ([36de4b8](https://github.com/tstapler/stapler-squad/commit/36de4b80f50681cf33e070348eca34f40a457dd5))
* **backlog:** add feedback field to TriggerTriage proto for refine loop ([15d7082](https://github.com/tstapler/stapler-squad/commit/15d70824c0edddf4471bd1f45b2e0a76752f9d57))
* **backlog:** add feedback textarea + Refine action to TriageReviewPanel ([897aa5b](https://github.com/tstapler/stapler-squad/commit/897aa5b3bba4a9f058d2bcfa56bd33d3f1c7e710))
* **backlog:** add hard delete for backlog items ([56483ca](https://github.com/tstapler/stapler-squad/commit/56483ca2ffa65f7b0b60c7a12d40f52df6481875))
* **backlog:** add pr_pending state with GitHub PR push + merge polling ([3714852](https://github.com/tstapler/stapler-squad/commit/37148527b6e6e4a11cbb09ea134195b123ab40a3))
* **backlog:** add review context and View Changes modal to review panel ([92e5d38](https://github.com/tstapler/stapler-squad/commit/92e5d38b1a0b3b8816796f3ab9daa90151cc9d28))
* **backlog:** add UNVERIFIABLE verdict + duplicate session guard + review polling ([67ea766](https://github.com/tstapler/stapler-squad/commit/67ea7660142cfdbfd98963b5bf745ed471ac5325))
* **backlog:** allow backward status transitions to any earlier state ([5b3c4e8](https://github.com/tstapler/stapler-squad/commit/5b3c4e82389e954fa7c4465971e7cebbdc6468eb))
* **backlog:** auto-reopen for rework after FAIL/PARTIAL review; add note to status events ([cf1742b](https://github.com/tstapler/stapler-squad/commit/cf1742b11ec01f41b62d2fafa3da3fa7f2e6966e))
* **backlog:** block review→done when worktree commits exist without a PR ([7111268](https://github.com/tstapler/stapler-squad/commit/7111268a8e691722c5098624286bde1d8eaf833e))
* **backlog:** cap concurrent in-progress items with a WIP limit ([#150](https://github.com/tstapler/stapler-squad/issues/150)) ([91063c4](https://github.com/tstapler/stapler-squad/commit/91063c437871e8d4a4392235f801445477297cc8))
* **backlog:** detect PR merge conflicts and auto-spawn fix sessions ([8413f09](https://github.com/tstapler/stapler-squad/commit/8413f09e1fe2974a6cf1945d80781e08315024a3))
* **backlog:** extend restart to review status + reset to in_progress ([3c9f5dc](https://github.com/tstapler/stapler-squad/commit/3c9f5dc9e045633a1e81ae5f9b99d22509322b8c))
* **backlog:** finish GitHub sync — TriggerSync/GetSyncHistory RPCs, tests, settings UI ([#138](https://github.com/tstapler/stapler-squad/issues/138)) ([9c5927b](https://github.com/tstapler/stapler-squad/commit/9c5927b2551c8fced04723f010aba5424cec97b2))
* **backlog:** fix Changes view + show review criteria for all verdicts + mobile Shift key ([20e70f7](https://github.com/tstapler/stapler-squad/commit/20e70f70a846650a219f2b4146d0e58a2d9e1971))
* **backlog:** fix re-review + add manual review submission ([d164e9e](https://github.com/tstapler/stapler-squad/commit/d164e9e5bc1ce5a2bff7736ffbb778e0b6e421f1))
* **backlog:** gate backlog behind feature flag on all layers ([66b1d83](https://github.com/tstapler/stapler-squad/commit/66b1d831c9d8bcc0df3d9ee654d2fd8822165283))
* **backlog:** gate backlog behind feature flag on all layers ([1186494](https://github.com/tstapler/stapler-squad/commit/1186494baa7d7f9429030f7703ad1e6e4b7e7132))
* **backlog:** git worktree per work session + restart button + review SHA fix ([cea3ae1](https://github.com/tstapler/stapler-squad/commit/cea3ae1d5af69c83d49767fac04261592ec5120a))
* **backlog:** GitHub issue picker — browse repos and issues to import ([4157558](https://github.com/tstapler/stapler-squad/commit/4157558b1309879e570cb5a360288ca24fcaffde))
* **backlog:** ignore injected backlog files in worktrees and repo ([0ee9e14](https://github.com/tstapler/stapler-squad/commit/0ee9e14ac2865261dcb5152fe11ed2331caea049))
* **backlog:** implement CancelTriage RPC and session delete button ([a690c36](https://github.com/tstapler/stapler-squad/commit/a690c366d6704651b913a60dab6b8774303a7f45))
* **backlog:** import backlog items from GitHub issues ([46cf6d4](https://github.com/tstapler/stapler-squad/commit/46cf6d431f8604be9c645b7614278cf73f24bfdf))
* **backlog:** introduce BacklogItemSummary for list-view queries (Epic 5.1) ([10fa01e](https://github.com/tstapler/stapler-squad/commit/10fa01e80094e196db65cbb1a45b10cb08cd90a9))
* **backlog:** PR iteration with CI + review checks, done items visible ([33e54b1](https://github.com/tstapler/stapler-squad/commit/33e54b1195cef1023ba6cfc3d574118d7a8cf068))
* **backlog:** reopen-for-revision spawns new work session with feedback ([0fbf275](https://github.com/tstapler/stapler-squad/commit/0fbf2754c898cbf76168648ff735ba98ab0fe802))
* **backlog:** revision sessions get numbered names and backlog:revision tag ([acef346](https://github.com/tstapler/stapler-squad/commit/acef346f4c59c9819dc7c7bbc5fd2a2ce728dd5b))
* **backlog:** show VCS state, worktree path, and add file/diff navigation ([540bc23](https://github.com/tstapler/stapler-squad/commit/540bc234726f5799e7170516ba497b9b5a189d3e))
* **backlog:** track estimated session cost via existing TokenStore ([658d876](https://github.com/tstapler/stapler-squad/commit/658d876cc17e51b130b71b7c849d1c30f93bdf77))
* **backlog:** wire feedback-driven refine into TriggerTriage ([749cf72](https://github.com/tstapler/stapler-squad/commit/749cf72831c5dd168e5106697dce1aa9d3e86664))
* **backlog:** worktree cleanup, ship skill, branch visibility ([b77665d](https://github.com/tstapler/stapler-squad/commit/b77665dfc73102b5d30df62e27bb1f4ccf0de53f))
* **files:** file browser UX overhaul — mobile, a11y, perf ([169879b](https://github.com/tstapler/stapler-squad/commit/169879b7e631bea2305e2db2e22c637cfc5653ed))
* **files:** wire up the premium LocalFileBrowser component to the files page ([3743b94](https://github.com/tstapler/stapler-squad/commit/3743b945cb6085d160ed5734361b99442a66d9dc))
* GitHub work continuity — persistence, annotation fallback, and type-safe RepoRef ([3be7e09](https://github.com/tstapler/stapler-squad/commit/3be7e0902f57295fb17953d9ff3a84cabcfd3b9f))
* GitHub work continuity — UserPRCache, GitHubUserService, and Unfinished Tab integration ([#141](https://github.com/tstapler/stapler-squad/issues/141)) ([e322a7e](https://github.com/tstapler/stapler-squad/commit/e322a7ebf798ba9e18543fd9d84e396ad065d501))
* **harness:** headless triage test harness + alias kebab-case fix ([7ad3340](https://github.com/tstapler/stapler-squad/commit/7ad33400c273dcc3dc1ec6a210e3cdc4509fa2cf))
* **insights:** link backlog sessions to Insights SessionsTable ([46b66f9](https://github.com/tstapler/stapler-squad/commit/46b66f9799b6c6517deaecdbe3901e214de67a40))
* **nav:** group navigation into 4 sections, restore mobile access ([a2f78a3](https://github.com/tstapler/stapler-squad/commit/a2f78a38698a4a8414d1640a6b0c16795c527418))
* **omnibar:** replace Create shortcut hint with clickable Create Session button ([670caef](https://github.com/tstapler/stapler-squad/commit/670caeffd64e6e89aaf13df26c692580aa4effe0))
* **omnibar:** replace Create shortcut hint with clickable Create Session button ([250e640](https://github.com/tstapler/stapler-squad/commit/250e64071b9ddb72d44ca85cd6f620988f6bfb33))
* **omnibar:** replace Create shortcut hint with clickable Create Session button ([bc794b7](https://github.com/tstapler/stapler-squad/commit/bc794b7fc4e88b39dbc86ece70a5c086e48d47b6))
* **onboarding:** offer to install Claude Code hooks during onboarding ([#138](https://github.com/tstapler/stapler-squad/issues/138)) ([41e0206](https://github.com/tstapler/stapler-squad/commit/41e0206f54acbf58203959fbc697e173cb7471fb))
* **perf:** add singleflight + hasUncommitted TTL cache to GoGitVCSReader ([6fc0fb2](https://github.com/tstapler/stapler-squad/commit/6fc0fb20f187116698196946f82d707e3dc21f7a))
* **perf:** invalidate IsDirty cache on session Pause and Resume ([4cee38d](https://github.com/tstapler/stapler-squad/commit/4cee38dc0ffd2f164ce19dad01e4fab7fb543955))
* **pr-status:** show PR badge in row mode and use go-git for branch detection ([664fbfb](https://github.com/tstapler/stapler-squad/commit/664fbfb118d036a7ef52e0519a05d9e8368f22ca))
* **reconnect:** jittered backoff reconnect for session-watch and terminal streams ([#136](https://github.com/tstapler/stapler-squad/issues/136)) ([837ba8c](https://github.com/tstapler/stapler-squad/commit/837ba8cc70eb6f637c2b3bab2a4b27838e1d1113))
* **rules:** auto-suggest rule name from criteria inputs ([#140](https://github.com/tstapler/stapler-squad/issues/140)) ([d072abc](https://github.com/tstapler/stapler-squad/commit/d072abc37fcb228dd052cd38cb8c324eb8c3bdcf))
* **services:** extract CheckpointSvc, TerminalSvc, FeatureFlagSvc; delegate ListBranches+workflow (CDD Epic 1) ([8936b3a](https://github.com/tstapler/stapler-squad/commit/8936b3afc3ad039de23ee952e80979efdd45ca5a))
* **session-list:** bulk selection for row mode with undo-on-delete ([#137](https://github.com/tstapler/stapler-squad/issues/137)) ([3571d03](https://github.com/tstapler/stapler-squad/commit/3571d037fa81e3f3b1a804da21dbb6adbf7376ba))
* **session:** actor goroutine + mailbox + sendSync + goleak verification (IAC Epic 3) ([8adc0c9](https://github.com/tstapler/stapler-squad/commit/8adc0c9be7c2699fc506b365ba4f0bdd45e18790))
* **session:** bidirectional session history transfer between Claude and Antigravity ([#130](https://github.com/tstapler/stapler-squad/issues/130)) ([08d3f87](https://github.com/tstapler/stapler-squad/commit/08d3f87b06a954acff5ab0a567defe97db407bed))
* **session:** confirm dialog + re-sync guard for the program-change picker ([f781d7c](https://github.com/tstapler/stapler-squad/commit/f781d7cd3ac3640a3984282be3092294cff77880))
* **session:** IAC Epic 4 — actor-path state-machine core migration ([7bcc479](https://github.com/tstapler/stapler-squad/commit/7bcc479642a682671acd26d80cb618779614e418))
* **session:** InstanceSnapshot + atomic.Pointer read path, snapshot publish in all mutators (IAC Epic 1) ([e8cfafc](https://github.com/tstapler/stapler-squad/commit/e8cfafc44a56c217b4bfdb03a69b418ea8124ecd))
* **session:** migrate all unguarded readers to snapshot.Load() (IAC Epic 2) ([f491483](https://github.com/tstapler/stapler-squad/commit/f491483a76b7b5ff1fef2d6dc2131ff882ebe5ba))
* **session:** pending-program-change badge on the session card ([442380e](https://github.com/tstapler/stapler-squad/commit/442380e9b904c3bf6b9e971666a5e6f51ac34cb8))
* **session:** Registry + LiveInstance type-split lifecycle layer (IAC Epic 2.5) ([4232806](https://github.com/tstapler/stapler-squad/commit/42328063146596b88000b022ce0022f9e6341653))
* **settings:** add UpsertAlias and DeleteAlias RPCs with AliasesManager UI ([b695764](https://github.com/tstapler/stapler-squad/commit/b695764e9a5d12827da7db0815d81db262288dd9))
* **settings:** add UpsertAlias and DeleteAlias RPCs with AliasesManager UI ([f5f7f36](https://github.com/tstapler/stapler-squad/commit/f5f7f3618271b62783ca906274a5d4cac8eae13c))
* support Antigravity CLI hooks.json format in ssq-hooks ([55df54d](https://github.com/tstapler/stapler-squad/commit/55df54d4f60be8cddf6082c8ed64621f60db26de))
* **tmux:** add cross-process concurrency gate for tmux subprocess execution ([00988ac](https://github.com/tstapler/stapler-squad/commit/00988acc82fd3b344dcb3a1570cc037c56b7f3f6))


### Bug Fixes

* address copilot review comments on analytics drill-down ([077f53f](https://github.com/tstapler/stapler-squad/commit/077f53f6e075ef467f61022a3be28321f56cc387))
* **alias:** default session type + name oscillation ([4d33c7d](https://github.com/tstapler/stapler-squad/commit/4d33c7d50c4cd66ed4cbbd585d9556329259f050))
* **analytics:** escape analytics session_id mismatch and dead mangle detection ([#149](https://github.com/tstapler/stapler-squad/issues/149)) ([a121de8](https://github.com/tstapler/stapler-squad/commit/a121de83717185a5a42183288ffde1f8e0a298cf))
* **approval:** inject PermissionRequest hook on CreateSession and RestartSession ([8238a64](https://github.com/tstapler/stapler-squad/commit/8238a64c57033833615cfa7dc83c26f2db57bd0b))
* **arch:** architecture review fixes — ctx ordering, lint, and recovered stash deletions ([d63388e](https://github.com/tstapler/stapler-squad/commit/d63388e410604a6866350436fefc45bfbbfc6d25))
* autonomous sessions rejected with "path is required" via omnibar ([#157](https://github.com/tstapler/stapler-squad/issues/157)) ([5ab6c4a](https://github.com/tstapler/stapler-squad/commit/5ab6c4a08a03dbb6b28e5ae98975a72b543878d6))
* **autonomous:** send raw \r instead of \r\n for turn injection ([b758451](https://github.com/tstapler/stapler-squad/commit/b758451e6fc790dfa3dd4c3e757085a09336c950))
* backlog/triage sessions die on launch (shell injection + flag-parsing crash) ([#150](https://github.com/tstapler/stapler-squad/issues/150)) ([8016921](https://github.com/tstapler/stapler-squad/commit/8016921fa302c01ed9c16c5f568e410b9081b2b7))
* **backlog:** add SessionVcsProvider to ReviewChangesModal and fall back to DB for GetSessionDiff ([3da4a42](https://github.com/tstapler/stapler-squad/commit/3da4a42c25d21ae16b27497ca3127f1c08e812aa))
* **backlog:** address architecture-review follow-ups from post-merge audit ([#142](https://github.com/tstapler/stapler-squad/issues/142)) ([7791548](https://github.com/tstapler/stapler-squad/commit/7791548c1f3b633033975cdc4b2d6b44f0a7fc17))
* **backlog:** backfill pr_number when set to 0 despite a real pr_url ([4e411f5](https://github.com/tstapler/stapler-squad/commit/4e411f5b29bd137542d39467fa0c7d3850a68e6e))
* **backlog:** capture base SHA at session spawn so review sees full diff ([b6ff13a](https://github.com/tstapler/stapler-squad/commit/b6ff13aadf703e51e18901f8deab2661ad6e41a3))
* **backlog:** capture base SHA in AttachSessionToItem + fix WorkingDir race ([30c2590](https://github.com/tstapler/stapler-squad/commit/30c2590990ab35d2bd974be11856e0d102a5ae52))
* **backlog:** categorize backlog-spawned sessions as "Backlog" ([#149](https://github.com/tstapler/stapler-squad/issues/149)) ([f65c4a1](https://github.com/tstapler/stapler-squad/commit/f65c4a1796d6a7481989d2554f66cf5b37d630a6))
* **backlog:** enable Reopen for Revision in pending state, add files tab UX improvements ([859b71a](https://github.com/tstapler/stapler-squad/commit/859b71aa58e1ef9d5ee1cdd91b41788e93395eb9))
* **backlog:** fix approve flow and synthetic session display ([de58992](https://github.com/tstapler/stapler-squad/commit/de58992337c9caa60ab12d73d8382efa14fa6e44))
* **backlog:** fix review gate receiving empty diffs + restore sessionCreator nil guard ([9436a9a](https://github.com/tstapler/stapler-squad/commit/9436a9a3aefcec50cd094a31a14ccd5f9ef4096d))
* **backlog:** fix triage sessions tombstoned immediately on GetBacklogItem ([dc131c2](https://github.com/tstapler/stapler-squad/commit/dc131c2d45f27228e7d0ee77a2e10f3fa74cb760))
* **backlog:** fix triage spinner, delete, nav, stderr capture, and artifact dir ([aebc872](https://github.com/tstapler/stapler-squad/commit/aebc87204568de026e62dd70644b3816d6a25efd))
* **backlog:** GitHub URL repo-path support, first-visit tour, and two related bugs ([#152](https://github.com/tstapler/stapler-squad/issues/152)) ([6ef8164](https://github.com/tstapler/stapler-squad/commit/6ef8164b215f0c08c4a497b00fd33da516e9a288))
* **backlog:** harden claude binary lookup against a stale Linux PATH ([#136](https://github.com/tstapler/stapler-squad/issues/136)) ([6839082](https://github.com/tstapler/stapler-squad/commit/68390826f0a22d380c04a1163c65017a113e8583))
* **backlog:** harden the review-&gt;PR-&gt;merge reconciler and autonomous session UX ([bb5fa80](https://github.com/tstapler/stapler-squad/commit/bb5fa80ebc1ea520708606bc498da19b5e96cb03))
* **backlog:** harden triage JSON parser against stray braces in preamble ([#134](https://github.com/tstapler/stapler-squad/issues/134)) ([fd56d6a](https://github.com/tstapler/stapler-squad/commit/fd56d6ae1e5fa73a86c42b2ef245c0ca7d10fba3))
* **backlog:** harden triage parser and add repoPath UI gate ([06f9857](https://github.com/tstapler/stapler-squad/commit/06f98573b53af59afab38dfb0684edcc59210531))
* **backlog:** include repo name in spawned session title ([880af9e](https://github.com/tstapler/stapler-squad/commit/880af9ef378633283ce29f30b76e1c12d35a90ac))
* **backlog:** inject MCP config when spawning backlog work sessions ([3ccfc42](https://github.com/tstapler/stapler-squad/commit/3ccfc42a57f7852ed06ce8ee7bc5527389932a2a))
* **backlog:** make autonomous mode properly integrated with backlog store ([a84e89b](https://github.com/tstapler/stapler-squad/commit/a84e89bb25053510c8d718289434f21d71cbcc26))
* **backlog:** review gate produces empty/wrong diffs for fast work sessions ([39f3f7b](https://github.com/tstapler/stapler-squad/commit/39f3f7b94f803e544af0ddfa2bdef273b76adcf1))
* **backlog:** run autonomously + lifecycle safety nets ([19f35ac](https://github.com/tstapler/stapler-squad/commit/19f35ac9e8864f09b884c1c43c3c7ec165b15fbe))
* **backlog:** skip gitManager.Setup() for ExistingWorktree sessions ([06a6b46](https://github.com/tstapler/stapler-squad/commit/06a6b4677aa14367f079e25998a0efd1b47af8de))
* **backlog:** store AC notes in separate field, use nudge grace period ([3705e48](https://github.com/tstapler/stapler-squad/commit/3705e4885a07ab407f3d71bdbbb409afe4a7f14d))
* **backlog:** surface work-session verification evidence to the review gate ([#152](https://github.com/tstapler/stapler-squad/issues/152)) ([70e33b0](https://github.com/tstapler/stapler-squad/commit/70e33b0d077506fef2e0942c9046edf258b9558a))
* **backlog:** triage now writes ACs; review includes plan; AC merge semantics ([d1103aa](https://github.com/tstapler/stapler-squad/commit/d1103aa1c20a44e27cd7d5b5a05edd2041e97de0))
* **backlog:** TriggerTriage's cleanupCtx expired before it was ever used ([#137](https://github.com/tstapler/stapler-squad/issues/137)) ([6552ec9](https://github.com/tstapler/stapler-squad/commit/6552ec9039b1a9f364e874e552ecb9cea7f04530))
* **backlog:** uncommitted-changes guard + TriggerTriage race fix ([15f1f9e](https://github.com/tstapler/stapler-squad/commit/15f1f9e36a581fcc8941129c7e840c58f59d0ecb))
* **backlog:** use auto permission mode, short session names, autonomous tag ([c770fcd](https://github.com/tstapler/stapler-squad/commit/c770fcd5bf914b105f232de4be723780944590cc))
* **backlog:** use earliest work session SHA in TriggerReReview ([447a056](https://github.com/tstapler/stapler-squad/commit/447a056b2282e1f758adf65821e65a33c1b4d904))
* **backlog:** use worktree path and base SHA for all review diffs ([82cf2ea](https://github.com/tstapler/stapler-squad/commit/82cf2ea0c7a02fbc05fdafc838745f1f4f250601))
* **backlog:** wire review sessions + recover stuck review items ([d7e05c7](https://github.com/tstapler/stapler-squad/commit/d7e05c7e012a6a60ae673e27d3a19a7542797d7d))
* **build:** decouple lint from binary build; fix proto duplicate + GitHub RPC stubs ([cb20700](https://github.com/tstapler/stapler-squad/commit/cb20700b95b8ffa28eb60b55e388e370e08e00ea))
* **ci:** resolve lint/build failures on main ([e656a02](https://github.com/tstapler/stapler-squad/commit/e656a02cfcc7df04db6b43800950a358daf7fccb))
* **ci:** serve the static export in Lighthouse CI instead of next start ([8470143](https://github.com/tstapler/stapler-squad/commit/847014300b28cfe2ebd978efac761d8a5f3601eb))
* **codesign:** correct otool byte-order in verify-codesign plist decode ([ca60c0a](https://github.com/tstapler/stapler-squad/commit/ca60c0ae893ba542a62cc46c5789af38fb57da4c))
* **css:** enable scroll on unfinished tab container ([fa5f37e](https://github.com/tstapler/stapler-squad/commit/fa5f37e25607ca094858655a57cbc0ca9202f368))
* **detection:** detect dynamic workflows + expand turn-marker to ✦ ([2fad2c0](https://github.com/tstapler/stapler-squad/commit/2fad2c0eacc453b5a729b05d185774007622095f))
* **files:** inject &lt;base&gt; tag into HTML served by /api/files/raw ([2bfbf17](https://github.com/tstapler/stapler-squad/commit/2bfbf1705731270c8b9141dc3ee3491b7c0031fc))
* **files:** rewrite relative HTML asset URLs instead of injecting &lt;base&gt; tag ([49e391d](https://github.com/tstapler/stapler-squad/commit/49e391d4954eaa7b1c8ab212d2ba8ce35c42e0ff))
* **github:** centralize rate-limit handling in transport; read all rate-limit headers ([7fd1d77](https://github.com/tstapler/stapler-squad/commit/7fd1d7703d174943e5eb474bdac97982b883ab63))
* **github:** prevent data race in UserPRCache.Start() via sync.Once ([9ec03fb](https://github.com/tstapler/stapler-squad/commit/9ec03fb5ce53102cc7243e8dfd946063f175e2bb))
* **github:** remove duplicate maxRetryAfterSleep declaration ([c9b21aa](https://github.com/tstapler/stapler-squad/commit/c9b21aa759cab7d56dbf0c5bc6708264131488c5))
* **github:** use conditional PR discovery in PRStatusPoller + fix 403 error messages in repos.go ([c65ffbc](https://github.com/tstapler/stapler-squad/commit/c65ffbcafcc3183d2ec4ac45c196a85266671487))
* **git:** shell out to git CLI for HEAD SHA instead of go-git ([#151](https://github.com/tstapler/stapler-squad/issues/151)) ([70fe264](https://github.com/tstapler/stapler-squad/commit/70fe264d73257626762d735d4b9d25b27baf8d83))
* **git:** use fmt.Fprintf instead of WriteString(fmt.Sprintf(...)) ([7909e2f](https://github.com/tstapler/stapler-squad/commit/7909e2fbef3960a1bf5f83f2814a6859d8825672))
* **headless:** use Setsid instead of Noctty for headless runner subprocess ([095e09e](https://github.com/tstapler/stapler-squad/commit/095e09e33e2d01b9164cc5e0da707ed9fa83f35f))
* **install:** skip FDA prompt for non-admin users with cert-signed binary ([c24d088](https://github.com/tstapler/stapler-squad/commit/c24d088cd1bdb72225f0ac81cb16846b7d637c2a))
* **lint:** add concurrency:1 to avoid golangci-lint v2.11.4 race on go1.26 deps ([3407f0c](https://github.com/tstapler/stapler-squad/commit/3407f0c161e3132362be9f175118be02a692480a))
* **lint:** add concurrency:1 to avoid golangci-lint v2.11.4 race on go1.26 deps ([43110eb](https://github.com/tstapler/stapler-squad/commit/43110ebdf64d99b3ebe3bd6f1fc5adefeee190b9))
* **lint:** analytics-exempt line order; chore(ci): make demo GIFs manual-only ([1255f16](https://github.com/tstapler/stapler-squad/commit/1255f168a5ecbebc7c1d3ad88c58fdd1e0401711))
* **lint:** move analytics-exempt to line 1 in backlog-sources page ([51ced91](https://github.com/tstapler/stapler-squad/commit/51ced915db251b07b68f575fe3e96bb71b042dca))
* **lint:** resolve 4 violations surfaced after golangci-lint go1.26 rebuild ([9c69d79](https://github.com/tstapler/stapler-squad/commit/9c69d797ab0a4fec0461a9e9223af32fdc34eaba))
* **lint:** resolve blocking ESLint errors surfaced by push-to-main full scan ([64cc150](https://github.com/tstapler/stapler-squad/commit/64cc150fd84908ee70d576adb40cd1e3ebbf85fe))
* **lint:** return empty map instead of nil in GetAllInstanceArtifacts ([c8b9780](https://github.com/tstapler/stapler-squad/commit/c8b97803aa46a02fa3b801ee073f1f45a2232a0e))
* **lint:** suppress norawexec on lookPathOnlyExecutor stub ([d054495](https://github.com/tstapler/stapler-squad/commit/d054495cb49d5a4151475df6fa0fe2e8cb99edc2))
* **lint:** use correct nolint directives for lookPathOnlyExecutor stub ([8987673](https://github.com/tstapler/stapler-squad/commit/898767374dad24c5c6ab8e30aecf4ec5c96c5c29))
* **lint:** widen forbidigo + depguard exclusions to cover P1 split files ([1f3a64e](https://github.com/tstapler/stapler-squad/commit/1f3a64e3590e552387924acac9f2813a5e899ff0))
* **mcp:** transition item to review status in request_review tool ([003e078](https://github.com/tstapler/stapler-squad/commit/003e07857736162b4461cdd8a83e27834e368138))
* **mcp:** use stateless session mode to survive server restarts ([9f462de](https://github.com/tstapler/stapler-squad/commit/9f462dea91dddb6dd95e12b3f2f9c152198036a0))
* **mcp:** write project MCP config to .mcp.json instead of settings.local.json ([7d47dbb](https://github.com/tstapler/stapler-squad/commit/7d47dbbdd1ad6d932ebbb1b6dd68db48722c26b6))
* **mobile:** prevent horizontal scroll on notifications and other pages ([759a100](https://github.com/tstapler/stapler-squad/commit/759a1006c2f4ad90b304793293dc89d46a693ac1))
* **nav:** add Feature Flags to navigation menu ([3fa665c](https://github.com/tstapler/stapler-squad/commit/3fa665cf20b250f51d09bb880fdcd9f1a7164c94))
* **omnibar,tmux:** kebab-case session names and fix tmux name mismatch ([#162](https://github.com/tstapler/stapler-squad/issues/162)) ([0c805fb](https://github.com/tstapler/stapler-squad/commit/0c805fb41c52f5d18cfc76fa829e823316959c52))
* **pane:** restore session peek modal integration in pane picker ([6aef840](https://github.com/tstapler/stapler-squad/commit/6aef84015c5dba709b17f812b8b1810abb601f5e))
* **perf:** downgrade snapshot-cache hot-path logging to Debug ([119782a](https://github.com/tstapler/stapler-squad/commit/119782a31758e4bbd9c5088d66539957f276f81b))
* **perf:** release entry.mu before OS stat walk in HasUncommitted; typed nil returns in Do bodies ([71f52b3](https://github.com/tstapler/stapler-squad/commit/71f52b39bc907b69b7c6103db641ed59c6e92db0))
* **perf:** rename misleading panic test, add scope comment, move InvalidateDirtyCache post-transition ([799a352](https://github.com/tstapler/stapler-squad/commit/799a3521a5a040772cf9aa23a071b4a84361eaf0))
* **poller:** add rate-limit backoff, no-PR backoff, and ETags to WorktreePRPoller ([3f4c5ca](https://github.com/tstapler/stapler-squad/commit/3f4c5caf11a25a6f717c0f15d30663b5ee92abea))
* **process:** reap tmux control-mode children on ungraceful parent death ([2f93900](https://github.com/tstapler/stapler-squad/commit/2f93900cc6cb001bd5a5ac0a45527e52350e2207))
* publish session update event on controller status change ([9241d3e](https://github.com/tstapler/stapler-squad/commit/9241d3e0bcb89c0f65971f64435f4afe4fab1064))
* **registry:** add alias RPCs to scanner methodToID map ([a1ac791](https://github.com/tstapler/stapler-squad/commit/a1ac791b11dfa3d38dfa81ee56106221286b9987))
* repair broken release pipeline and build-from-source path ([#147](https://github.com/tstapler/stapler-squad/issues/147)) ([1fc2ff6](https://github.com/tstapler/stapler-squad/commit/1fc2ff6c90fe88af32f14fa600bdfc03a63fcf54))
* repair main — duplicate actor declarations + orphaned config-file-rules stubs ([#140](https://github.com/tstapler/stapler-squad/issues/140)) ([9fa5059](https://github.com/tstapler/stapler-squad/commit/9fa5059d1da8090680499d35113a9cb912bcf049))
* review queue auto-advance respects preference after approve/deny ([c63886a](https://github.com/tstapler/stapler-squad/commit/c63886aa90a2354e41140a51280ad86eadfc06df))
* **review-gate:** include staged/unstaged changes in GetGitDiff ([c0e57ca](https://github.com/tstapler/stapler-squad/commit/c0e57ca1411f7e814126a896b61aa147031517f3))
* **review-gate:** two PASS/UNVERIFIABLE transition bugs ([98c8e8a](https://github.com/tstapler/stapler-squad/commit/98c8e8a9b4f43042d2e6b887c0425dd2247feebe))
* **review-queue:** resolve UUID→Title before Remove so approved/deleted sessions leave the queue ([ea94659](https://github.com/tstapler/stapler-squad/commit/ea94659ff329737bc7a15fab2bfb9c927a2ed943))
* **review-queue:** show INPUT_REQUIRED items + UX improvements ([757666a](https://github.com/tstapler/stapler-squad/commit/757666aff79b654bcb8a52468ce7a26778ebeb11))
* **review-queue:** suppress auto-advance on session status transitions ([c3fa5e3](https://github.com/tstapler/stapler-squad/commit/c3fa5e3f523d070ccbada952a157a36b67206335))
* **review-queue:** suppress auto-advance on session status transitions ([#135](https://github.com/tstapler/stapler-squad/issues/135)) ([8ec3e9d](https://github.com/tstapler/stapler-squad/commit/8ec3e9d4d170c86ce751858f4b62e6f6caafc2d9))
* **server:** bound shutdown-hook execution to prevent SIGKILL on restart ([9631fd1](https://github.com/tstapler/stapler-squad/commit/9631fd1b8b09267d893324120146bc0247411506))
* **service:** fall back to launchctl load when bootstrap fails on macOS ([46bd0ea](https://github.com/tstapler/stapler-squad/commit/46bd0ea9f5d92153f7bb279f56b2cbc0fcfdca56))
* **session-driver:** add live output check before prompt injection ([aa9834c](https://github.com/tstapler/stapler-squad/commit/aa9834cdc11b87460eb2d706946cc1c4e07eac2f))
* **session:** defer session Start() so the HTTP server binds immediately ([cc0903e](https://github.com/tstapler/stapler-squad/commit/cc0903e554cc14ceb4d5e79c1c765de6d5e70335))
* **session:** hot-attach to already-running tmux session on restore ([7d42363](https://github.com/tstapler/stapler-squad/commit/7d42363cac0e39c243b2bb3572b2f0b57c3cff64))
* **session:** program switching now saves correctly for all cases ([914138e](https://github.com/tstapler/stapler-squad/commit/914138ec162e494f9d90818182c93d3bb0a2ae53))
* **session:** release stateMutex before calling Start() in SwitchWorkspace ([f6f89d8](https://github.com/tstapler/stapler-squad/commit/f6f89d84868fc89e9242f6d3c68541548295dfbc))
* **session:** replace nil,nil return with ErrInstanceDataNotFound sentinel (nilnil lint) ([e2248ba](https://github.com/tstapler/stapler-squad/commit/e2248bac6bf0e8d8efc9a2ad7269dfad2a268525))
* **session:** respawn panes killed under remain-on-exit ([3d7c075](https://github.com/tstapler/stapler-squad/commit/3d7c075677be45b6f7f30faa84954a13817535fc))
* **session:** serialize SwitchProgram to prevent race on concurrent switches ([16bdf0f](https://github.com/tstapler/stapler-squad/commit/16bdf0f5a1447b1ed228a5297e130b80d95a14b0))
* **sessions:** prevent Claude process orphaning after server restart ([da222c2](https://github.com/tstapler/stapler-squad/commit/da222c259e1303a9b084489d550138fbb4539074))
* **session:** stop discarding the program-change save promise, surface save errors inline ([a478983](https://github.com/tstapler/stapler-squad/commit/a47898328421f5080ba0a8e79413269ee4d5576b))
* **session:** stop repeated "1" keystroke on directory-approval prompts ([#146](https://github.com/tstapler/stapler-squad/issues/146)) ([7948dae](https://github.com/tstapler/stapler-squad/commit/7948daebae68406b15d67bb9669e1ac0fc7eef6e))
* skip shell sourcing in test mode to prevent service test timeout ([49eb0ba](https://github.com/tstapler/stapler-squad/commit/49eb0ba5dab6438f9796f36fa6ff8da55b10875a))
* **terminal:** correctly scan OSC/DCS escape sequences to stop render artifacts ([#156](https://github.com/tstapler/stapler-squad/issues/156)) ([2151b4b](https://github.com/tstapler/stapler-squad/commit/2151b4b2186627c64c1be1617e4e096918d5b491))
* **terminal:** repair escape code pipeline for new Claude Code renderer ([#139](https://github.com/tstapler/stapler-squad/issues/139)) ([dc71b82](https://github.com/tstapler/stapler-squad/commit/dc71b828a6d6a61883cd12b7c666e836eda97c90))
* **test:** prevent tests from spawning a real, unbounded claude agent ([cd124e7](https://github.com/tstapler/stapler-squad/commit/cd124e7bfde6b863cd382b60a82155574c3c40f1))
* **tests:** recognize shared isolated tmux socket in leaked-server reaper ([f3b7ce4](https://github.com/tstapler/stapler-squad/commit/f3b7ce43018f825fb6f13763633de10114ba2201))
* **tmux:** always include session UUID in MCP HTTP config header ([63e21a7](https://github.com/tstapler/stapler-squad/commit/63e21a7743a7b9470942c370d17d872bdd5a907f))
* **tmux:** coalesce concurrent DoesSessionExistNoCache calls ([a9616bf](https://github.com/tstapler/stapler-squad/commit/a9616bfea47eea2268db1b27591e45a2fe9f2a0b))
* **tmux:** flush stale exists-cache in RestoreWithWorkDir and add --tmux-keep-server to plist ([12b992a](https://github.com/tstapler/stapler-squad/commit/12b992a32ca5e9997f6b042e719bc49ef99eec91))
* **triage:** silent storage error, hung session timeout, and Claude detection false positives ([cc82510](https://github.com/tstapler/stapler-squad/commit/cc8251090c0d6987e8f439fb1ba7b8cbce5d41e7))
* **ui:** prevent N×5 dispatch storm freezing home page on load ([6d0859d](https://github.com/tstapler/stapler-squad/commit/6d0859d26265c6f4c11cf12f9e1a3371f3635090))
* **unfinished:** stack GitHub auth banner vertically so Connect button is always visible ([750d252](https://github.com/tstapler/stapler-squad/commit/750d252092abf455d7c20ad8ad143486e28674d2))
* **ux:** address 8 UX review findings from 2026-06-30 ([4780b94](https://github.com/tstapler/stapler-squad/commit/4780b94df04df4fc3334bd0d238a269601a95574))
* **vcs:** periodically clear go-git repo cache to bound memory usage ([6a3e5dd](https://github.com/tstapler/stapler-squad/commit/6a3e5dd13811bd4416468ba67b0f656c385ac0f8))
* web-build target doesn't generate proto bindings on a clean clone ([#155](https://github.com/tstapler/stapler-squad/issues/155)) ([1bb135e](https://github.com/tstapler/stapler-squad/commit/1bb135e8d93456c70db12ceb77b9f335369925f9))


### Performance Improvements

* **mcp:** make stapler-squad --mcp a thin proxy of the running server ([6d6d1aa](https://github.com/tstapler/stapler-squad/commit/6d6d1aa8aa5747a9e6fd648fe121e0a3a1bdfff0))
* **tmux:** add semaphore to cap concurrent capture-pane subprocesses ([fa54896](https://github.com/tstapler/stapler-squad/commit/fa548964a70cc757ac46a5d49b810ca389b53f90))
* **unfinished:** cut go-git diff scanner allocations and bound worst-case cost ([#153](https://github.com/tstapler/stapler-squad/issues/153)) ([a45fa20](https://github.com/tstapler/stapler-squad/commit/a45fa20f6ed92afae1f928c381edeeaf71221c56))
* **vcs:** cache reachableSet results and batch-read blobs under single lock ([125f4ef](https://github.com/tstapler/stapler-squad/commit/125f4ef7e3f32f0a1f05c213cd394e4ab2e5e3bd))


### Reverts

* remove incorrect InjectMCPConfig from SpawnSessionFromItem ([0595394](https://github.com/tstapler/stapler-squad/commit/05953949b118b91c27ea892126b086283fb6e8fe))
* remove incorrect per-session hook injection in session_service ([cfdf4ff](https://github.com/tstapler/stapler-squad/commit/cfdf4ffb2d2ded1fb4604742da83f20ab44378c7))

## [1.36.0](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.35.0...v1.36.0) (2026-07-10)


### Features

* **analysis:** add gVisor checklocks + annotate critical mutex-protected fields ([bea8cde](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/bea8cde8d627a3aa2bbb6fc2e08114eff52e3819))
* **tmux:** add Socket value type and tmuxsocketscope lint pass; fix remaining gaps ([5b61c3e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/5b61c3e7fb9460ad1167bf3c89ebf0fc0fbb2cc3))


### Bug Fixes

* **build:** download tmux configure from release tarball, add ensure-tmux-configure target ([5612c89](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/5612c892b91c528542fc842e86e45a3b94b3c196))
* **server:** stop integration tests from killing production tmux sessions ([bf9e78e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/bf9e78e96bc584f45f0c098d6c681d709ba81a02))
* **session:** resolve tmux multi-socket reconcile bug and hibernation resurrection bug ([666d8ad](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/666d8ad39d1f3b13c474f5bb084595107f353cf4))
* **tmux:** close remaining gaps in per-process tmux socket isolation ([8885672](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/88856728d2d0f7c5f2b9f27a3e5b9440d90876ec))


### Performance Improvements

* **adapter:** compute GetStatus once per InstanceToProto instead of 3x ([4836f7a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/4836f7abfb933f2df2a3babf6a4eebef63ada8a3))
* **analytics:** drop hex.EncodeToString per parsed escape sequence ([81fc691](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/81fc691c9d05fd4bdb67447bcb13f70c15565177))
* **analytics:** eliminate string allocs in charset and SGR description paths ([7d463f6](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/7d463f6423d3b3eba5037a2a5b7cfe0d8295ee9b))
* **analytics:** replace fmt.Sprintf string keys with zero-alloc struct keys ([b7f7807](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b7f7807e5c8fb7707d7b59afdf73103d9a1ee0f5))
* **analytics:** return ParsedEscapeCode by value to eliminate per-sequence heap alloc ([f350b4c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/f350b4c5dea98065f79cdee544917bda77ea32d2))
* **analytics:** skip all extraction when escape writer is Noop (no DB configured) ([163dbe2](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/163dbe21642c4d89f07995c526871be5cafd8fbd))
* **analytics:** skip escape extraction in Parse when captureLevel is off ([7ebce9f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/7ebce9fa439447301d50108331626c565ba30510))
* **analytics:** skip mutex in EscapeCodeStore.Record when store is disabled ([e88d819](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e88d819ee3404d0a54cf97e1aeb90f3b27170bdd))
* batch tag updates, eliminate bytes.Buffer in decode, strings.Cut on hot path ([3b121f9](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3b121f9114e4be89c8552c9a8e8d54f08a5e53a5))
* **buffer:** make TotalBytesWritten lock-free via atomic.Int64 ([a5e8a0d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a5e8a0d09d4941a8dd8e78a1a0a382a80144d304))
* cache capture-pane/PanePID, lazy-load SessionDetailView, memoize SessionRow ([8d816ea](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/8d816ea806bb15d9eed2f8b700496158e2154abf))
* cache GetRemoteURL, GH keychain token; increase IsDirtyCacheTTL to 30s ([74e343b](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/74e343b8c0feedf7ef84b4c0be664b153d0bc5ef))
* cacheMu Mutex→RWMutex in pollerContentProvider for concurrent cache reads ([bb3cb6b](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/bb3cb6b7b72b4e0459e011b26cd47e94ebc13196))
* **cache:** replace 4-map+RWMutex with xsync.MapOf in pollerContentProvider ([13f3230](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/13f32303f492d574a0ebab9fb6ebc5549f28c1a7))
* **cache:** replace Locked[cacheState] with atomic.Pointer in hot poll path ([0cbcab4](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/0cbcab45750b918294a6c9371571e7fd425e4371))
* **cache:** skip 4KB alloc on status cache hit via GetRecentHash ([79525c6](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/79525c60a8cf0a717c6ad8307140a69a435ff1e7))
* **controller:** add started atomic.Bool + filterTmuxMetadata fast path ([7259e6b](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/7259e6ba987c06480959fd4fa6aa46849b6b6ca7))
* **controller:** fix GetRecentOutput(n) to read only n bytes, not full 10MB buffer ([f1c6580](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/f1c6580a416b523defa3d304d26a2f50b5bc0f2e))
* **detect:** eliminate string(raw) alloc in hasScreenOverwrite ([5012711](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/50127111c88ef61619e219beba6c21b444d83f5f))
* **detection:** remove PatternSet mutex — struct is immutable after construction ([54dc79c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/54dc79c14a30b1395c7aecd242c2abbcc736a54b))
* **detection:** replace patternSet RWMutex with atomic.Pointer ([92e5151](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/92e51515ee1fb8f814408948dfb3ca4e81361159))
* **detect:** narrow lock scope in DetectStateFromContent/DetectState ([66633e0](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/66633e0cd45089cca222107e1ff9833ac3b534cd))
* **detect:** scan lastNLines backward to avoid splitting discarded prefix ([e470e15](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e470e15f475ccb6eb1b778433189a85f4fe60ef0))
* **detect:** skip []byte round-trip in detectFromLines via string variant ([a4d24a9](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a4d24a9bf58b3665e342606a89f1a5823cdadc66))
* **detect:** use IndexByte instead of ContainsRune for ASCII '\r' scan ([ea572e6](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/ea572e6ecacebc90a996883fe78e29458584e4fa))
* **dirty:** replace sync.RWMutex+2fields with atomic.Value on IsDirty fast path ([2ce0f7e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/2ce0f7e135ecf0df57fffde4db0587a94cf7c947))
* GetQueuedCommandsCount avoids slice alloc, drop Sprintf on hot status path ([c04db64](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c04db6414a23b7330d3e55f4c22722287472970d))
* **hash:** avoid []byte copy in ComputePromptSignature via unsafe.StringData ([c286c3e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c286c3e43c78155c4792ca2cc6ec2857d2f072db))
* **hash:** replace FNV+alloc with murmur3 for status cache keys ([0ea1f63](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/0ea1f6305f7e67e9a4e507202884e70f3ee8104a))
* HasMeaningfulContent strings.Cut iteration, zero alloc vs strings.Split ([50c0256](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/50c0256641a94d9ef600d70c95d14a973c6b68ae))
* **idle:** replace GetLastActivity RLock with lock-free atomic read ([e319a89](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e319a89bf393f97adf17cf69cd67ad4d14486652))
* **idle:** skip mutex in RecordActivity via atomic debounce check ([9bc90b3](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/9bc90b3168ccf795961d9e2c1b12047fdaa07420))
* **lock:** replace deadlock.RWMutex with sync.RWMutex on hot paths ([f3e3300](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/f3e3300990a2411637b900c14e67a5345b9f653a))
* **log:** demote hot-path log.Info to log.Debug in checkSession ([43182e8](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/43182e8c39f45faa65e09960a728d65929704713))
* **pool:** eliminate 4KB alloc on status-cache miss via sync.Pool ([7c21eee](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/7c21eee6250d4779fee01f90661581f6263ca10d))
* **pty:** remove outer RLock from buffer accessors on immutable field ([346cffe](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/346cffe4aa4ef96be17e68208b0a67f71c2f8f10))
* replace InfoLog.Printf with log.Debug in hot determiner path ([06b7279](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/06b7279d1307b7cade83185ae872e0cd88409adb))
* **server:** cache available programs at startup, not on every server-info request ([82b9cec](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/82b9cecf1cf5a8fd8f216cf1f4669622b189db5c))
* **session:** replace ControllerManager RWMutex with atomic.Pointer ([a1fe6f9](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a1fe6f9208c7ba66aaabeadb75325d01a28ae63a))
* **session:** replace TmuxProcessManager session RWMutex with atomic.Pointer ([fbe7f3a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/fbe7f3a7a67e7d72e5f6020f17062a7754da81f0))
* **snapshot:** skip buildSnapshot when terminal timestamps unchanged ([4c52474](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/4c5247411a0b8197748ecf751a48b47eb15c6a3b))
* **status:** combine GetCurrentStatus+GetIdleState into one hash+cache read ([103e6a4](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/103e6a4d169585825556d3cb502bdbc3e22df85a))
* **status:** replace InstanceStatusManager map+RWMutex with xsync.MapOf ([c7692fa](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c7692fa5dce141be4e16dc353e4d52f69b0176ca))
* **stream:** eliminate per-read mutex by reading exitTail from circular buffer ([97b91a1](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/97b91a1742c081df78972bd41d00c4cecb7dac8f))
* **streamer:** replace byte-at-a-time ringBuffer loop with bulk copy ([2f5e906](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/2f5e9068e080a9ee4fee49e027e27386ee5a1fdd))
* **stream:** skip ResponseChunk alloc in broadcast when no subscribers ([17669b9](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/17669b9739fc11f82a3f669be948a03114d71ae1))
* **tmux:** atomic.Value+singleflight for DoesSessionExist; fix lock-held-across-I/O ([ef8d478](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/ef8d4789806b9af267bb60ae0d7afec8de786f4d))
* **tmux:** eliminate scanner.Text() allocation on %output hot path ([e093c9b](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e093c9bda5a5ce3090491675dcae0db70a8ae2b7))
* **tmux:** replace strconv.ParseUint with lookup table in decodeControlModeOutput ([88f9f6e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/88f9f6e7c397fe0193f096b7528ba2991a08cd39))
* **tmux:** use RLock in broadcastControlModeUpdate ([249dd63](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/249dd638c79b7e95fe1667d02390307e500f18f3))
* variable dirty-cache TTL, eliminate N+1 metadata query, O(1) queue empty check ([dd2f088](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/dd2f0882ab6a7fd07df0ddee0126b173751549fb))
* **vc:** cache GetBranch result 30s to eliminate per-RPC fork lock contention ([d3441f2](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/d3441f20012f5af464608031fe5a590cb604e346))
* **vcs:** cache VCSStatus per workdir for 15s to eliminate repeated git subprocesses ([33d3c8c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/33d3c8c9afc5aad6e4e7b31fe73e90ff262d10a4))
* **ws:** pool coalesce buffer to eliminate 1 more alloc/frame ([aea5933](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/aea59338802c9b1d9be9f497fe67ae5c3ff25013))
* **ws:** pool envelope buffer + marshal direct to avoid 2 allocs/frame ([2327d57](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/2327d57b849ca62ad7e07ca94b2f8e3920005bc3))
* **ws:** replace snapshotCache map+RWMutex with xsync.MapOf ([e9baedd](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e9baedde5c62955f8379917da69ab2b56f1e1b7c))

## [1.35.0](https://github.com/tstapler/stapler-squad/compare/v1.34.0...v1.35.0) (2026-07-04)


### Features

* **agy,opencode:** add comprehensive CLI parity for Antigravity and OpenCode ([#135](https://github.com/tstapler/stapler-squad/issues/135)) ([38d8a29](https://github.com/tstapler/stapler-squad/commit/38d8a297b67d1fdbb13811a12ce0d7ddb5273222))
* **alias:** add name_prefix field + fix session name oscillation ([9c730be](https://github.com/tstapler/stapler-squad/commit/9c730bec10bbb84e7a8e3ab4a48015b542057602))
* **analytics:** bulk rule creation + page density improvements ([7ae2910](https://github.com/tstapler/stapler-squad/commit/7ae2910e41afd07b0ec1fa3495426a3f8a62d055))
* **analytics:** program detail panel + copilot review fixes ([2774602](https://github.com/tstapler/stapler-squad/commit/2774602a7b4f4cd89baf5d3f8abcabfa21e6a052))
* **analytics:** program detail panel with subcommand drill-down ([29c7af8](https://github.com/tstapler/stapler-squad/commit/29c7af8c25f81b935b048e8a23e27eab06e11a48))
* **analytics:** unify activity tables into single filterable view ([36de4b8](https://github.com/tstapler/stapler-squad/commit/36de4b80f50681cf33e070348eca34f40a457dd5))
* **approvals:** dismiss notifications when user sends terminal input ([#101](https://github.com/tstapler/stapler-squad/issues/101)) ([8a15753](https://github.com/tstapler/stapler-squad/commit/8a15753be0790197a5ffdcd6298fad3b32b15613))
* **artifacts:** extract PR URLs, commits & external URLs from JSONL history ([#129](https://github.com/tstapler/stapler-squad/issues/129)) ([bfe06a5](https://github.com/tstapler/stapler-squad/commit/bfe06a543ce070f5e87b7a501ccd0dda1a2221c2))
* **autonomous:** P0 foundation — AutonomousDriver + StatusChangeListener fan-out ([#105](https://github.com/tstapler/stapler-squad/issues/105)) ([95b7c69](https://github.com/tstapler/stapler-squad/commit/95b7c696df5ca3c0eea6f0e81d6c56ac664ba978))
* **autonomous:** triage migration, review queue UX, backlog MCP tools, session detail polish ([633e88d](https://github.com/tstapler/stapler-squad/commit/633e88d7b56d9bf8d9077c3f2109aadaf46b383a))
* **backlog:** finish GitHub sync — TriggerSync/GetSyncHistory RPCs, tests, settings UI ([#138](https://github.com/tstapler/stapler-squad/issues/138)) ([9c5927b](https://github.com/tstapler/stapler-squad/commit/9c5927b2551c8fced04723f010aba5424cec97b2))
* **backlog:** gate backlog behind feature flag on all layers ([66b1d83](https://github.com/tstapler/stapler-squad/commit/66b1d831c9d8bcc0df3d9ee654d2fd8822165283))
* **backlog:** gate backlog behind feature flag on all layers ([1186494](https://github.com/tstapler/stapler-squad/commit/1186494baa7d7f9429030f7703ad1e6e4b7e7132))
* **detection:** add StatusWaitingForAgent for background agent state ([#115](https://github.com/tstapler/stapler-squad/issues/115)) ([dddb62d](https://github.com/tstapler/stapler-squad/commit/dddb62d555e2752abfca5d25ce79c946580bf6aa))
* **detection:** detect monitors-still-running as WaitingForAgent ([#121](https://github.com/tstapler/stapler-squad/issues/121)) ([995d065](https://github.com/tstapler/stapler-squad/commit/995d065c81d059fbc7de93304efe56ca407af351))
* **detection:** fix session status indicators + observability ring buffer ([#110](https://github.com/tstapler/stapler-squad/issues/110)) ([f9f3079](https://github.com/tstapler/stapler-squad/commit/f9f30798eb9bb44a0da3a46f3593234061d347b0))
* **detection:** surface WAITING_FOR_AGENT as distinct SubStatus chip ([#126](https://github.com/tstapler/stapler-squad/issues/126)) ([e5f80e8](https://github.com/tstapler/stapler-squad/commit/e5f80e8bf4b691212b9524cfcab216caf5e3a43a))
* **events:** fix event pipeline gaps for cross-surface state consistency ([#120](https://github.com/tstapler/stapler-squad/issues/120)) ([016b558](https://github.com/tstapler/stapler-squad/commit/016b5584b5005363c7160e95181f307224264421))
* **files:** local file browser with iframe/SVG rendering ([#113](https://github.com/tstapler/stapler-squad/issues/113)) ([e55ada1](https://github.com/tstapler/stapler-squad/commit/e55ada1df4ed8a157b21949b74c9852823cf7e05))
* **files:** wire up the premium LocalFileBrowser component to the files page ([3743b94](https://github.com/tstapler/stapler-squad/commit/3743b945cb6085d160ed5734361b99442a66d9dc))
* gap-finder workflow + SESSION_STATUS_RESTORING ProtoToStatus fix ([#123](https://github.com/tstapler/stapler-squad/issues/123)) ([45a5a91](https://github.com/tstapler/stapler-squad/commit/45a5a91d53480f500e00fa584e4db7b115edf309))
* **harness:** headless triage test harness + alias kebab-case fix ([7ad3340](https://github.com/tstapler/stapler-squad/commit/7ad33400c273dcc3dc1ec6a210e3cdc4509fa2cf))
* **history:** Stories 3–5 — rich cards, virtual scroll, fork modal ([b61cfac](https://github.com/tstapler/stapler-squad/commit/b61cfacd68b2d07308c5ed38ce0ee5edffdb1a98))
* **history:** Story 1 — proto fields, git enrichment, fork dispatch ([711d5fe](https://github.com/tstapler/stapler-squad/commit/711d5fe0a84045407d877d0d60b4c4ad8ca92399))
* **insights:** time range filter, session detail, cost projections, perf ([#98](https://github.com/tstapler/stapler-squad/issues/98)) ([25e0653](https://github.com/tstapler/stapler-squad/commit/25e06533f12a0bf5df1096456f08bc384172c4ca))
* local file browser + detection readline fixes ([#116](https://github.com/tstapler/stapler-squad/issues/116)) ([5ce6c1c](https://github.com/tstapler/stapler-squad/commit/5ce6c1c0914c1e774b851f2ac8025a21fb7208f1))
* **nav:** group navigation into 4 sections, restore mobile access ([a2f78a3](https://github.com/tstapler/stapler-squad/commit/a2f78a38698a4a8414d1640a6b0c16795c527418))
* **omnibar:** add [@alias](https://github.com/alias) session presets ([#122](https://github.com/tstapler/stapler-squad/issues/122)) ([a65f7d2](https://github.com/tstapler/stapler-squad/commit/a65f7d2ebfd49239c5436f01e2978984dfa4d3bb))
* **omnibar:** alias name_prefix field and trust-dialog double-fire fix ([#128](https://github.com/tstapler/stapler-squad/issues/128)) ([7dbfb10](https://github.com/tstapler/stapler-squad/commit/7dbfb10c27524319ad63e918a3f4ea704b309818))
* **omnibar:** replace Create shortcut hint with clickable Create Session button ([670caef](https://github.com/tstapler/stapler-squad/commit/670caeffd64e6e89aaf13df26c692580aa4effe0))
* **omnibar:** replace Create shortcut hint with clickable Create Session button ([250e640](https://github.com/tstapler/stapler-squad/commit/250e64071b9ddb72d44ca85cd6f620988f6bfb33))
* **omnibar:** replace Create shortcut hint with clickable Create Session button ([bc794b7](https://github.com/tstapler/stapler-squad/commit/bc794b7fc4e88b39dbc86ece70a5c086e48d47b6))
* **pane:** add session peek modal triggered from pane picker ([9bf226a](https://github.com/tstapler/stapler-squad/commit/9bf226a7564e54b36b433cc52a359c573887cd14))
* **reconnect:** jittered backoff reconnect for session-watch and terminal streams ([#136](https://github.com/tstapler/stapler-squad/issues/136)) ([837ba8c](https://github.com/tstapler/stapler-squad/commit/837ba8cc70eb6f637c2b3bab2a4b27838e1d1113))
* **registry:** typed feature catalog replacing comment-based annotations ([#112](https://github.com/tstapler/stapler-squad/issues/112)) ([6232826](https://github.com/tstapler/stapler-squad/commit/6232826397e21f803d4af4bc01af481b7ac39545))
* **rules:** structured rule builder, template library, analytics→rule workflow ([#103](https://github.com/tstapler/stapler-squad/issues/103)) ([48adec6](https://github.com/tstapler/stapler-squad/commit/48adec6b2e47301106ea1b9192828fea445e83b2))
* **rules:** YAML import/export and UX improvements for ApprovalRulesPanel ([#123](https://github.com/tstapler/stapler-squad/issues/123)) ([ea92de7](https://github.com/tstapler/stapler-squad/commit/ea92de7fc83f8b060eabb2d5425c9f13233bc1cd))
* **server:** startup fast restore, terminal snapshot fix, build warnings ([#128](https://github.com/tstapler/stapler-squad/issues/128)) ([e158b30](https://github.com/tstapler/stapler-squad/commit/e158b305f3bb7b19e9a81e772f082140043df82a))
* **services:** extract CheckpointSvc, TerminalSvc, FeatureFlagSvc; delegate ListBranches+workflow (CDD Epic 1) ([8936b3a](https://github.com/tstapler/stapler-squad/commit/8936b3afc3ad039de23ee952e80979efdd45ca5a))
* **session-list:** bulk selection for row mode with undo-on-delete ([#137](https://github.com/tstapler/stapler-squad/issues/137)) ([3571d03](https://github.com/tstapler/stapler-squad/commit/3571d037fa81e3f3b1a804da21dbb6adbf7376ba))
* **session:** actor goroutine + mailbox + sendSync + goleak verification (IAC Epic 3) ([8adc0c9](https://github.com/tstapler/stapler-squad/commit/8adc0c9be7c2699fc506b365ba4f0bdd45e18790))
* **session:** add 30-min background reaper for paused-session tmux processes ([66e33e2](https://github.com/tstapler/stapler-squad/commit/66e33e24b88bf91153f1d4b935ce9cfdd63ff224))
* **session:** bidirectional session history transfer between Claude and Antigravity ([#130](https://github.com/tstapler/stapler-squad/issues/130)) ([08d3f87](https://github.com/tstapler/stapler-squad/commit/08d3f87b06a954acff5ab0a567defe97db407bed))
* **session:** enable/disable autonomous mode on existing sessions ([4f2967c](https://github.com/tstapler/stapler-squad/commit/4f2967cfb604880a4ede96e7e7c2cf0db90a10c3))
* **session:** IAC Epic 4 — actor-path state-machine core migration ([7bcc479](https://github.com/tstapler/stapler-squad/commit/7bcc479642a682671acd26d80cb618779614e418))
* **session:** InstanceSnapshot + atomic.Pointer read path, snapshot publish in all mutators (IAC Epic 1) ([e8cfafc](https://github.com/tstapler/stapler-squad/commit/e8cfafc44a56c217b4bfdb03a69b418ea8124ecd))
* **session:** migrate all unguarded readers to snapshot.Load() (IAC Epic 2) ([f491483](https://github.com/tstapler/stapler-squad/commit/f491483a76b7b5ff1fef2d6dc2131ff882ebe5ba))
* **session:** Registry + LiveInstance type-split lifecycle layer (IAC Epic 2.5) ([4232806](https://github.com/tstapler/stapler-squad/commit/42328063146596b88000b022ce0022f9e6341653))
* **sessions:** fix InitialPrompt injection, add session goal tracking MCP + UI ([#99](https://github.com/tstapler/stapler-squad/issues/99)) ([5132c3f](https://github.com/tstapler/stapler-squad/commit/5132c3fb4f7c1ae08bcb1b32cb4b510a9c7b948e))
* **settings:** add UpsertAlias and DeleteAlias RPCs with AliasesManager UI ([b695764](https://github.com/tstapler/stapler-squad/commit/b695764e9a5d12827da7db0815d81db262288dd9))
* **settings:** add UpsertAlias and DeleteAlias RPCs with AliasesManager UI ([f5f7f36](https://github.com/tstapler/stapler-squad/commit/f5f7f3618271b62783ca906274a5d4cac8eae13c))
* **settings:** add UpsertAlias and DeleteAlias RPCs with AliasesManager UI ([#124](https://github.com/tstapler/stapler-squad/issues/124)) ([e54f41b](https://github.com/tstapler/stapler-squad/commit/e54f41b012370f4f3620e2fe64cad122230fc66e))
* **status:** unify session status vocabulary across UI ([c42514d](https://github.com/tstapler/stapler-squad/commit/c42514d4020c41c6ad16ec2f546846e257a81563))
* support Antigravity CLI hooks.json format in ssq-hooks ([55df54d](https://github.com/tstapler/stapler-squad/commit/55df54d4f60be8cddf6082c8ed64621f60db26de))
* workflow run history, session archiving, slash commands, and pause memory optimization ([9c23e61](https://github.com/tstapler/stapler-squad/commit/9c23e6126664bc7faf458babbefc1fc7069e5c99))
* **workflows:** Quick Workflows — [@slug](https://github.com/slug) omnibar, management UI, cron scheduling ([#106](https://github.com/tstapler/stapler-squad/issues/106)) ([883deca](https://github.com/tstapler/stapler-squad/commit/883deca379d7529f921d654b6671c559c7766ab9))
* **workflows:** session affordances, retention enforcer, bulk-session RPCs ([ac4efa1](https://github.com/tstapler/stapler-squad/commit/ac4efa121abdb34649470cc16133e0a04872e20e))


### Bug Fixes

* address copilot review comments on analytics drill-down ([077f53f](https://github.com/tstapler/stapler-squad/commit/077f53f6e075ef467f61022a3be28321f56cc387))
* **alias:** default session type + name oscillation ([4d33c7d](https://github.com/tstapler/stapler-squad/commit/4d33c7d50c4cd66ed4cbbd585d9556329259f050))
* **approval:** inject PermissionRequest hook on CreateSession and RestartSession ([8238a64](https://github.com/tstapler/stapler-squad/commit/8238a64c57033833615cfa7dc83c26f2db57bd0b))
* **backlog:** address architecture-review follow-ups from post-merge audit ([#142](https://github.com/tstapler/stapler-squad/issues/142)) ([7791548](https://github.com/tstapler/stapler-squad/commit/7791548c1f3b633033975cdc4b2d6b44f0a7fc17))
* **backlog:** harden claude binary lookup against a stale Linux PATH ([#136](https://github.com/tstapler/stapler-squad/issues/136)) ([6839082](https://github.com/tstapler/stapler-squad/commit/68390826f0a22d380c04a1163c65017a113e8583))
* **backlog:** harden triage JSON parser against stray braces in preamble ([#134](https://github.com/tstapler/stapler-squad/issues/134)) ([fd56d6a](https://github.com/tstapler/stapler-squad/commit/fd56d6ae1e5fa73a86c42b2ef245c0ca7d10fba3))
* **backlog:** harden triage parser and add repoPath UI gate ([06f9857](https://github.com/tstapler/stapler-squad/commit/06f98573b53af59afab38dfb0684edcc59210531))
* **backlog:** replace idle triage sessions with headless pool calls ([#127](https://github.com/tstapler/stapler-squad/issues/127)) ([2d7e116](https://github.com/tstapler/stapler-squad/commit/2d7e116ca3f624a891babb2e27aa447e904c50be))
* **backlog:** TriggerTriage's cleanupCtx expired before it was ever used ([#137](https://github.com/tstapler/stapler-squad/issues/137)) ([6552ec9](https://github.com/tstapler/stapler-squad/commit/6552ec9039b1a9f364e874e552ecb9cea7f04530))
* **bench+lint:** gofmt PR[#101](https://github.com/tstapler/stapler-squad/issues/101) files; replace rebase with reset+recommit for baselines ([bf39276](https://github.com/tstapler/stapler-squad/commit/bf3927633606ae12218811e6a9d1c745a76f9682))
* **bench:** benchmark gate under 10 minutes — fix 3 root causes ([d7157f5](https://github.com/tstapler/stapler-squad/commit/d7157f50601c0a50ed86ce40068eff4c92e88ce4))
* **bench:** force-add gitignored baseline file; add retry + rebase on push ([f940c0a](https://github.com/tstapler/stapler-squad/commit/f940c0a12d19a69ee01da32cdd9c1bdf905d77a8))
* **bench:** make benchmark flows robust — 10 fragility fixes ([e69c0bd](https://github.com/tstapler/stapler-squad/commit/e69c0bd52580f61126edb779855ece3f05fd88b6))
* **ci:** add push retry loop to demo GIFs workflow ([e6a6f54](https://github.com/tstapler/stapler-squad/commit/e6a6f54a87b7925b725aff0bf3d524ee263795a5))
* **ci:** force-add bench-baseline.txt to bypass .gitignore in benchmark gate ([ebd4278](https://github.com/tstapler/stapler-squad/commit/ebd4278098639893694f192f457fb214ed481257))
* **ci:** resolve Benchmarks race, Demo GIFs 403, and Release Please body parse ([d30a2db](https://github.com/tstapler/stapler-squad/commit/d30a2db48a8790248239711c3e59015214242c26))
* **ci:** resolve pre-existing lint-css-tokens and lint-custom failures ([b959669](https://github.com/tstapler/stapler-squad/commit/b95966947df405db4525c270b8edd94b2a4d009a))
* **codesign:** auto-run setup-codesign and fix OpenSSL 3 PKCS12 compatibility ([de6c7a6](https://github.com/tstapler/stapler-squad/commit/de6c7a62ca8ddb61ce728d2094e59808bac8a3d6))
* **codesign:** install binary to ~/.stapler-squad/bin/ before signing to prevent sealed-resource invalidation ([6c539c3](https://github.com/tstapler/stapler-squad/commit/6c539c31202e181c93b5905d929d5a49067c6591))
* **db:** make approval_rule JSON fields Optional to fix SQLite migration ([3f06c42](https://github.com/tstapler/stapler-squad/commit/3f06c420517312b4d7bfed3ae5c4201a9c3c9c90))
* **deps:** upgrade gopsutil v3 to v4 to drop crashing go-m1cpu cgo init ([#129](https://github.com/tstapler/stapler-squad/issues/129)) ([69bc09f](https://github.com/tstapler/stapler-squad/commit/69bc09fa3564ecd7d965fc51386311c5b49bf79d))
* **detection:** detect dynamic workflows + expand turn-marker to ✦ ([2fad2c0](https://github.com/tstapler/stapler-squad/commit/2fad2c0eacc453b5a729b05d185774007622095f))
* **detection:** detect indented spinners and CR-overwritten esc-to-interrupt ([#108](https://github.com/tstapler/stapler-squad/issues/108)) ([54a5f63](https://github.com/tstapler/stapler-squad/commit/54a5f637a3859dc901d521bb3f9861032616ab63))
* **detection:** detect WaitingForAgent when esc-to-interrupt appears below spinner ([44b455a](https://github.com/tstapler/stapler-squad/commit/44b455a751cc3907a9ce3fdb3b2c945929ba6a25))
* **detection:** detect workflow approval dialog and idle-while-typing states ([63c8ca9](https://github.com/tstapler/stapler-squad/commit/63c8ca9cff55e40879a08954dcfd1c1a528c5dc1))
* **detection:** fix ⌛ Thinking chip missing on most active sessions ([375f7b0](https://github.com/tstapler/stapler-squad/commit/375f7b0419a0d2011aedc9576aeaab27a90e4710))
* **detection:** use bottom-up scan in review queue for no-controller sessions ([5d2ba8f](https://github.com/tstapler/stapler-squad/commit/5d2ba8f85acaa209f96ae3d6ab70d9d3ef49688a))
* **github:** prevent data race in UserPRCache.Start() via sync.Once ([9ec03fb](https://github.com/tstapler/stapler-squad/commit/9ec03fb5ce53102cc7243e8dfd946063f175e2bb))
* **headless:** update argsCapturingRunner.Run to match ClaudeRunner interface ([4678065](https://github.com/tstapler/stapler-squad/commit/4678065a591a625a39f3239e071c12e53b9e4b0a))
* **headless:** use Setsid instead of Noctty for headless runner subprocess ([095e09e](https://github.com/tstapler/stapler-squad/commit/095e09e33e2d01b9164cc5e0da707ed9fa83f35f))
* **history-linker:** preserve paused/hibernated session UUID on rescan ([#118](https://github.com/tstapler/stapler-squad/issues/118)) ([fb0e49f](https://github.com/tstapler/stapler-squad/commit/fb0e49f723385a12a77f47fa67157c02cd3790e3))
* **history:** Story 2 — fix broken resume (path validation + session type) ([5626e19](https://github.com/tstapler/stapler-squad/commit/5626e19cd9741881be63f432135ce6b8adf7ad37))
* **history:** virtual scroll layout + mark epic complete ([23f7ba0](https://github.com/tstapler/stapler-squad/commit/23f7ba00ed7214dabaf8e22d3c80dd5d7ea5a607))
* **install:** fix macOS FDA flow and health-check timeout on first install ([38c98b5](https://github.com/tstapler/stapler-squad/commit/38c98b518a383d4aee9076420d87382e5701f843))
* **install:** increase health-check timeout to 120s for session-restore latency ([f64eea0](https://github.com/tstapler/stapler-squad/commit/f64eea0bd4d55fd8b6cfee1def6bb0b2db253710))
* **install:** require launchctl bootstrap; remove launchctl load fallback ([9d3c503](https://github.com/tstapler/stapler-squad/commit/9d3c503ec531b78a5f5808623bdd1aecec1f7c49))
* **lint,status:** fix ESLint errors on main and complete status descriptions ([5635c56](https://github.com/tstapler/stapler-squad/commit/5635c567e7c2b5ce9606e15b42b5fbe166cda2ba))
* **lint:** add concurrency:1 to avoid golangci-lint v2.11.4 race on go1.26 deps ([43110eb](https://github.com/tstapler/stapler-squad/commit/43110ebdf64d99b3ebe3bd6f1fc5adefeee190b9))
* **lint:** analytics-exempt line order; chore(ci): make demo GIFs manual-only ([1255f16](https://github.com/tstapler/stapler-squad/commit/1255f168a5ecbebc7c1d3ad88c58fdd1e0401711))
* **lint:** eslint-disable-next-line for forwardRef inside useMemo object ([5a956bb](https://github.com/tstapler/stapler-squad/commit/5a956bb5cea4eeaa84569e4b0e90adc184ef35c0))
* **lint:** gofmt rules_service_test.go ([cd3c4b1](https://github.com/tstapler/stapler-squad/commit/cd3c4b1628e9b8ffa6daf487f31695573b7bf8ec))
* **lint:** move useMemo above early returns in insights charts; add displayName ([902cab9](https://github.com/tstapler/stapler-squad/commit/902cab979f2b8ff9db584581fd36894d2d9e4452))
* **lint:** replace inline layout style with existing entryList class ([1a74ee5](https://github.com/tstapler/stapler-squad/commit/1a74ee534295c870bd73e8de670de205f952d6e7))
* **lint:** return empty map instead of nil in GetAllInstanceArtifacts ([c8b9780](https://github.com/tstapler/stapler-squad/commit/c8b97803aa46a02fa3b801ee073f1f45a2232a0e))
* **nav:** gate Backlog nav item behind feature flag ([3c2f739](https://github.com/tstapler/stapler-squad/commit/3c2f739a1e10790827c99d04d5080ae343a9b029))
* **notifications:** auto-resolve stale toasts and Chrome notifications ([#109](https://github.com/tstapler/stapler-squad/issues/109)) ([31fd160](https://github.com/tstapler/stapler-squad/commit/31fd160c667b018a817e60b2b8cb0853d831084d))
* **pane:** restore session peek modal integration in pane picker ([6aef840](https://github.com/tstapler/stapler-squad/commit/6aef84015c5dba709b17f812b8b1810abb601f5e))
* **registry:** add alias RPCs to scanner methodToID map ([a1ac791](https://github.com/tstapler/stapler-squad/commit/a1ac791b11dfa3d38dfa81ee56106221286b9987))
* **registry:** add workflow/detection RPCs to scanner methodToID map ([24388a0](https://github.com/tstapler/stapler-squad/commit/24388a079da33430e2d880e0b0647c8124b27388))
* repair main — duplicate actor declarations + orphaned config-file-rules stubs ([#140](https://github.com/tstapler/stapler-squad/issues/140)) ([9fa5059](https://github.com/tstapler/stapler-squad/commit/9fa5059d1da8090680499d35113a9cb912bcf049))
* **review-queue:** resolve UUID→Title before Remove so approved/deleted sessions leave the queue ([ea94659](https://github.com/tstapler/stapler-squad/commit/ea94659ff329737bc7a15fab2bfb9c927a2ed943))
* **review-queue:** show INPUT_REQUIRED items + UX improvements ([757666a](https://github.com/tstapler/stapler-squad/commit/757666aff79b654bcb8a52468ce7a26778ebeb11))
* **review-queue:** suppress auto-advance on session status transitions ([c3fa5e3](https://github.com/tstapler/stapler-squad/commit/c3fa5e3f523d070ccbada952a157a36b67206335))
* **review-queue:** suppress auto-advance on session status transitions ([#135](https://github.com/tstapler/stapler-squad/issues/135)) ([8ec3e9d](https://github.com/tstapler/stapler-squad/commit/8ec3e9d4d170c86ce751858f4b62e6f6caafc2d9))
* **rules:** correct coverage false-positives and add three-state UX ([#104](https://github.com/tstapler/stapler-squad/issues/104)) ([0d3d3af](https://github.com/tstapler/stapler-squad/commit/0d3d3af82156d45b4bec22d1321b7272c548275f))
* **server:** wire SessionHealthChecker into server startup ([bec3c4d](https://github.com/tstapler/stapler-squad/commit/bec3c4d65a13e9d4d7984dacc3b3a1264a86e2aa))
* **session:** hydrate SquadSessionID from legacy conversation_id key ([ac7e051](https://github.com/tstapler/stapler-squad/commit/ac7e051974558538de00e1f12a7dda8d1338196a))
* **session:** preserve initial prompt on restart, defer controller startup, add StartWithSize ([b4c78a1](https://github.com/tstapler/stapler-squad/commit/b4c78a15b056f1b22e6bf1ada07d32778f9ec488))
* **session:** program switching now saves correctly for all cases ([914138e](https://github.com/tstapler/stapler-squad/commit/914138ec162e494f9d90818182c93d3bb0a2ae53))
* **session:** release stateMutex before calling Start() in SwitchWorkspace ([f6f89d8](https://github.com/tstapler/stapler-squad/commit/f6f89d84868fc89e9242f6d3c68541548295dfbc))
* **session:** replace nil,nil return with ErrInstanceDataNotFound sentinel (nilnil lint) ([e2248ba](https://github.com/tstapler/stapler-squad/commit/e2248bac6bf0e8d8efc9a2ad7269dfad2a268525))
* **sessions:** prevent Claude process orphaning after server restart ([da222c2](https://github.com/tstapler/stapler-squad/commit/da222c259e1303a9b084489d550138fbb4539074))
* **session:** wire InitialPrompt to proto adapter and skip driver send when empty ([b8d9ed2](https://github.com/tstapler/stapler-squad/commit/b8d9ed297e9623b13a492dd23dafccd14555167f))
* **session:** wire status manager on new sessions before starting driver ([729968c](https://github.com/tstapler/stapler-squad/commit/729968c7b980f0132fa34c18db53e8459750ca72))
* **session:** wire status manager on new sessions before starting driver ([#111](https://github.com/tstapler/stapler-squad/issues/111)) ([715fcd5](https://github.com/tstapler/stapler-squad/commit/715fcd5ca4d6eda94f56aa016da8e45f88ee2e4a))
* **startup:** resume session drivers for sessions with undelivered InitialPrompt ([f62b772](https://github.com/tstapler/stapler-squad/commit/f62b77252ce8d3ff472ce95c4819a7fa6edfcc95))
* **status:** address second-pass UX review findings ([b03dc73](https://github.com/tstapler/stapler-squad/commit/b03dc7344430c8651c86cc34c6e07f9b23544ec4))
* **terminal:** prevent multi-tab disconnect from killing shared control-mode process ([#107](https://github.com/tstapler/stapler-squad/issues/107)) ([4314926](https://github.com/tstapler/stapler-squad/commit/43149267e596c515d481c1e7ac583eea37daf5fe))
* **terminal:** trailing-edge resize debounce + test isolation fixes ([#125](https://github.com/tstapler/stapler-squad/issues/125)) ([e5a42e7](https://github.com/tstapler/stapler-squad/commit/e5a42e730124cd557528e43a8f8b0c839377c162))
* **triage:** address code review findings from post-commit review ([6030616](https://github.com/tstapler/stapler-squad/commit/60306163562e4bf694580ad8b199c343db9fc0f1))
* **triage:** surface storage errors, add timeout, harden claude detection, link notifications to backlog ([59d41da](https://github.com/tstapler/stapler-squad/commit/59d41da13308eadabf3800e1279c4da11c011e28))
* **ui:** prevent N×5 dispatch storm freezing home page on load ([6d0859d](https://github.com/tstapler/stapler-squad/commit/6d0859d26265c6f4c11cf12f9e1a3371f3635090))
* **ux:** accessibility, status correctness, and detection bug fixes ([5dd16d5](https://github.com/tstapler/stapler-squad/commit/5dd16d57a98a6fd8bcf27ce5da0ee8ce96e178d2))
* **ux:** address 8 UX review findings from 2026-06-30 ([4780b94](https://github.com/tstapler/stapler-squad/commit/4780b94df04df4fc3334bd0d238a269601a95574))
* **ux:** session list accessibility and UX polish ([dee2af4](https://github.com/tstapler/stapler-squad/commit/dee2af4dd361d35bb1daa84b218e1b58da487513))
* **vcs:** periodically clear go-git repo cache to bound memory usage ([6a3e5dd](https://github.com/tstapler/stapler-squad/commit/6a3e5dd13811bd4416468ba67b0f656c385ac0f8))


### Performance Improvements

* batch HistoryLinker PIDs, guard hot debug logs, cache AheadBehind/CommitMessages, pool blob buffer ([#130](https://github.com/tstapler/stapler-squad/issues/130)) ([e385af2](https://github.com/tstapler/stapler-squad/commit/e385af280c449e5f940387214cc563c6412e2d33))
* **memory:** replace wt.Status() with index-based diff + customizable session columns ([1a147e0](https://github.com/tstapler/stapler-squad/commit/1a147e0d146b0c00064df0ab619a59bda37739e5))
* optimize CircularBuffer and eliminate full-buffer copies in status detection ([08a4ef7](https://github.com/tstapler/stapler-squad/commit/08a4ef75c2a7cf193823fc187c4573adc4189771))
* **session:** reduce lock contention across session concurrency primitives ([5dc5d8a](https://github.com/tstapler/stapler-squad/commit/5dc5d8ac524a6c1ad9fec28ad0f561101c6e924b))


### Reverts

* remove incorrect per-session hook injection in session_service ([cfdf4ff](https://github.com/tstapler/stapler-squad/commit/cfdf4ffb2d2ded1fb4604742da83f20ab44378c7))
* remove unnecessary commit-search-body flag ([35e0cd7](https://github.com/tstapler/stapler-squad/commit/35e0cd7894ae738e39492ac0e0955a98abd17f47))

## [1.34.0](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.33.1...v1.34.0) (2026-07-03)


### Features

* **backlog:** add hard delete for backlog items ([56483ca](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/56483ca2ffa65f7b0b60c7a12d40f52df6481875))
* **backlog:** import backlog items from GitHub issues ([46cf6d4](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/46cf6d431f8604be9c645b7614278cf73f24bfdf))
* **perf:** add singleflight + hasUncommitted TTL cache to GoGitVCSReader ([6fc0fb2](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/6fc0fb20f187116698196946f82d707e3dc21f7a))
* **perf:** invalidate IsDirty cache on session Pause and Resume ([4cee38d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/4cee38dc0ffd2f164ce19dad01e4fab7fb543955))


### Bug Fixes

* autonomous sessions rejected with "path is required" via omnibar ([#157](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/157)) ([5ab6c4a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/5ab6c4a08a03dbb6b28e5ae98975a72b543878d6))
* **nav:** add Feature Flags to navigation menu ([3fa665c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3fa665cf20b250f51d09bb880fdcd9f1a7164c94))
* **perf:** release entry.mu before OS stat walk in HasUncommitted; typed nil returns in Do bodies ([71f52b3](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/71f52b39bc907b69b7c6103db641ed59c6e92db0))
* **perf:** rename misleading panic test, add scope comment, move InvalidateDirtyCache post-transition ([799a352](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/799a3521a5a040772cf9aa23a071b4a84361eaf0))
* **service:** fall back to launchctl load when bootstrap fails on macOS ([46bd0ea](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/46bd0ea9f5d92153f7bb279f56b2cbc0fcfdca56))
* **terminal:** correctly scan OSC/DCS escape sequences to stop render artifacts ([#156](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/156)) ([2151b4b](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/2151b4b2186627c64c1be1617e4e096918d5b491))

## [1.33.1](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.33.0...v1.33.1) (2026-07-02)


### Bug Fixes

* **analytics:** escape analytics session_id mismatch and dead mangle detection ([#149](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/149)) ([a121de8](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a121de83717185a5a42183288ffde1f8e0a298cf))
* backlog/triage sessions die on launch (shell injection + flag-parsing crash) ([#150](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/150)) ([8016921](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/8016921fa302c01ed9c16c5f568e410b9081b2b7))
* **backlog:** GitHub URL repo-path support, first-visit tour, and two related bugs ([#152](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/152)) ([6ef8164](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/6ef8164b215f0c08c4a497b00fd33da516e9a288))
* web-build target doesn't generate proto bindings on a clean clone ([#155](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/155)) ([1bb135e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/1bb135e8d93456c70db12ceb77b9f335369925f9))

## [1.33.0](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.32.0...v1.33.0) (2026-07-02)


### Features

* **pr-status:** show PR badge in row mode and use go-git for branch detection ([664fbfb](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/664fbfb118d036a7ef52e0519a05d9e8368f22ca))


### Bug Fixes

* **codesign:** correct otool byte-order in verify-codesign plist decode ([ca60c0a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/ca60c0ae893ba542a62cc46c5789af38fb57da4c))
* **css:** enable scroll on unfinished tab container ([fa5f37e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/fa5f37e25607ca094858655a57cbc0ca9202f368))
* **lint:** suppress norawexec on lookPathOnlyExecutor stub ([d054495](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/d054495cb49d5a4151475df6fa0fe2e8cb99edc2))
* **lint:** use correct nolint directives for lookPathOnlyExecutor stub ([8987673](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/898767374dad24c5c6ab8e30aecf4ec5c96c5c29))
* repair broken release pipeline and build-from-source path ([#147](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/147)) ([1fc2ff6](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/1fc2ff6c90fe88af32f14fa600bdfc03a63fcf54))
* review queue auto-advance respects preference after approve/deny ([c63886a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c63886aa90a2354e41140a51280ad86eadfc06df))
* **unfinished:** stack GitHub auth banner vertically so Connect button is always visible ([750d252](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/750d252092abf455d7c20ad8ad143486e28674d2))

## [1.32.0](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.31.1...v1.32.0) (2026-07-01)


### Features

* **artifacts:** extract PR URLs, commits & external URLs from JSONL history ([#129](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/129)) ([bfe06a5](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/bfe06a543ce070f5e87b7a501ccd0dda1a2221c2))
* **autonomous:** P0 foundation — AutonomousDriver + StatusChangeListener fan-out ([#105](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/105)) ([95b7c69](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/95b7c696df5ca3c0eea6f0e81d6c56ac664ba978))
* **autonomous:** triage migration, review queue UX, backlog MCP tools, session detail polish ([633e88d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/633e88d7b56d9bf8d9077c3f2109aadaf46b383a))
* **backlog:** implement CancelTriage RPC and session delete button ([a690c36](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a690c366d6704651b913a60dab6b8774303a7f45))
* **detection:** add StatusWaitingForAgent for background agent state ([#115](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/115)) ([dddb62d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/dddb62d555e2752abfca5d25ce79c946580bf6aa))
* **detection:** detect monitors-still-running as WaitingForAgent ([#121](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/121)) ([995d065](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/995d065c81d059fbc7de93304efe56ca407af351))
* **detection:** fix session status indicators + observability ring buffer ([#110](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/110)) ([f9f3079](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/f9f30798eb9bb44a0da3a46f3593234061d347b0))
* **detection:** surface WAITING_FOR_AGENT as distinct SubStatus chip ([#126](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/126)) ([e5f80e8](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e5f80e8bf4b691212b9524cfcab216caf5e3a43a))
* **events:** fix event pipeline gaps for cross-surface state consistency ([#120](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/120)) ([016b558](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/016b5584b5005363c7160e95181f307224264421))
* **files:** local file browser with iframe/SVG rendering ([#113](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/113)) ([e55ada1](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e55ada1df4ed8a157b21949b74c9852823cf7e05))
* gap-finder workflow + SESSION_STATUS_RESTORING ProtoToStatus fix ([#123](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/123)) ([45a5a91](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/45a5a91d53480f500e00fa584e4db7b115edf309))
* GitHub work continuity — persistence, annotation fallback, and type-safe RepoRef ([3be7e09](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3be7e0902f57295fb17953d9ff3a84cabcfd3b9f))
* GitHub work continuity — UserPRCache, GitHubUserService, and Unfinished Tab integration ([#141](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/141)) ([e322a7e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e322a7ebf798ba9e18543fd9d84e396ad065d501))
* local file browser + detection readline fixes ([#116](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/116)) ([5ce6c1c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/5ce6c1c0914c1e774b851f2ac8025a21fb7208f1))
* **omnibar:** add [@alias](https://github.com/alias) session presets ([#122](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/122)) ([a65f7d2](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a65f7d2ebfd49239c5436f01e2978984dfa4d3bb))
* **omnibar:** alias name_prefix field and trust-dialog double-fire fix ([#128](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/128)) ([7dbfb10](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/7dbfb10c27524319ad63e918a3f4ea704b309818))
* **onboarding:** offer to install Claude Code hooks during onboarding ([#138](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/138)) ([41e0206](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/41e0206f54acbf58203959fbc697e173cb7471fb))
* **pane:** add session peek modal triggered from pane picker ([9bf226a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/9bf226a7564e54b36b433cc52a359c573887cd14))
* **reconnect:** jittered backoff reconnect for session-watch and terminal streams ([#136](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/136)) ([837ba8c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/837ba8cc70eb6f637c2b3bab2a4b27838e1d1113))
* **registry:** typed feature catalog replacing comment-based annotations ([#112](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/112)) ([6232826](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/6232826397e21f803d4af4bc01af481b7ac39545))
* **rules:** auto-suggest rule name from criteria inputs ([#140](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/140)) ([d072abc](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/d072abc37fcb228dd052cd38cb8c324eb8c3bdcf))
* **rules:** structured rule builder, template library, analytics→rule workflow ([#103](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/103)) ([48adec6](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/48adec6b2e47301106ea1b9192828fea445e83b2))
* **server:** startup fast restore, terminal snapshot fix, build warnings ([#128](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/128)) ([e158b30](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e158b305f3bb7b19e9a81e772f082140043df82a))
* **session-list:** bulk selection for row mode with undo-on-delete ([#137](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/137)) ([3571d03](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3571d037fa81e3f3b1a804da21dbb6adbf7376ba))
* **session:** add 30-min background reaper for paused-session tmux processes ([66e33e2](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/66e33e24b88bf91153f1d4b935ce9cfdd63ff224))
* **session:** enable/disable autonomous mode on existing sessions ([4f2967c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/4f2967cfb604880a4ede96e7e7c2cf0db90a10c3))
* **settings:** add UpsertAlias and DeleteAlias RPCs with AliasesManager UI ([#124](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/124)) ([e54f41b](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e54f41b012370f4f3620e2fe64cad122230fc66e))
* **status:** unify session status vocabulary across UI ([c42514d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c42514d4020c41c6ad16ec2f546846e257a81563))
* workflow run history, session archiving, slash commands, and pause memory optimization ([9c23e61](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/9c23e6126664bc7faf458babbefc1fc7069e5c99))
* **workflows:** Quick Workflows — [@slug](https://github.com/slug) omnibar, management UI, cron scheduling ([#106](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/106)) ([883deca](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/883deca379d7529f921d654b6671c559c7766ab9))
* **workflows:** session affordances, retention enforcer, bulk-session RPCs ([ac4efa1](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/ac4efa121abdb34649470cc16133e0a04872e20e))


### Bug Fixes

* **backlog:** replace idle triage sessions with headless pool calls ([#127](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/127)) ([2d7e116](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/2d7e116ca3f624a891babb2e27aa447e904c50be))
* **ci:** force-add bench-baseline.txt to bypass .gitignore in benchmark gate ([ebd4278](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/ebd4278098639893694f192f457fb214ed481257))
* **codesign:** auto-run setup-codesign and fix OpenSSL 3 PKCS12 compatibility ([de6c7a6](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/de6c7a62ca8ddb61ce728d2094e59808bac8a3d6))
* **codesign:** install binary to ~/.stapler-squad/bin/ before signing to prevent sealed-resource invalidation ([6c539c3](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/6c539c31202e181c93b5905d929d5a49067c6591))
* **db:** make approval_rule JSON fields Optional to fix SQLite migration ([3f06c42](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3f06c420517312b4d7bfed3ae5c4201a9c3c9c90))
* **deps:** upgrade gopsutil v3 to v4 to drop crashing go-m1cpu cgo init ([#129](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/129)) ([69bc09f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/69bc09fa3564ecd7d965fc51386311c5b49bf79d))
* **detection:** detect indented spinners and CR-overwritten esc-to-interrupt ([#108](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/108)) ([54a5f63](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/54a5f637a3859dc901d521bb3f9861032616ab63))
* **detection:** detect WaitingForAgent when esc-to-interrupt appears below spinner ([44b455a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/44b455a751cc3907a9ce3fdb3b2c945929ba6a25))
* **detection:** detect workflow approval dialog and idle-while-typing states ([63c8ca9](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/63c8ca9cff55e40879a08954dcfd1c1a528c5dc1))
* **detection:** fix ⌛ Thinking chip missing on most active sessions ([375f7b0](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/375f7b0419a0d2011aedc9576aeaab27a90e4710))
* **detection:** use bottom-up scan in review queue for no-controller sessions ([5d2ba8f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/5d2ba8f85acaa209f96ae3d6ab70d9d3ef49688a))
* **history-linker:** preserve paused/hibernated session UUID on rescan ([#118](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/118)) ([fb0e49f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/fb0e49f723385a12a77f47fa67157c02cd3790e3))
* **install:** fix macOS FDA flow and health-check timeout on first install ([38c98b5](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/38c98b518a383d4aee9076420d87382e5701f843))
* **install:** increase health-check timeout to 120s for session-restore latency ([f64eea0](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/f64eea0bd4d55fd8b6cfee1def6bb0b2db253710))
* **install:** require launchctl bootstrap; remove launchctl load fallback ([9d3c503](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/9d3c503ec531b78a5f5808623bdd1aecec1f7c49))
* **install:** skip FDA prompt for non-admin users with cert-signed binary ([c24d088](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c24d088cd1bdb72225f0ac81cb16846b7d637c2a))
* **lint,status:** fix ESLint errors on main and complete status descriptions ([5635c56](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/5635c567e7c2b5ce9606e15b42b5fbe166cda2ba))
* **notifications:** auto-resolve stale toasts and Chrome notifications ([#109](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/109)) ([31fd160](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/31fd160c667b018a817e60b2b8cb0853d831084d))
* publish session update event on controller status change ([9241d3e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/9241d3e0bcb89c0f65971f64435f4afe4fab1064))
* **registry:** add workflow/detection RPCs to scanner methodToID map ([24388a0](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/24388a079da33430e2d880e0b0647c8124b27388))
* **review-queue:** suppress auto-advance on session status transitions ([#135](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/135)) ([8ec3e9d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/8ec3e9d4d170c86ce751858f4b62e6f6caafc2d9))
* **rules:** correct coverage false-positives and add three-state UX ([#104](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/104)) ([0d3d3af](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/0d3d3af82156d45b4bec22d1321b7272c548275f))
* **server:** wire SessionHealthChecker into server startup ([bec3c4d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/bec3c4d65a13e9d4d7984dacc3b3a1264a86e2aa))
* **session-driver:** add live output check before prompt injection ([aa9834c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/aa9834cdc11b87460eb2d706946cc1c4e07eac2f))
* **session:** preserve initial prompt on restart, defer controller startup, add StartWithSize ([b4c78a1](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b4c78a15b056f1b22e6bf1ada07d32778f9ec488))
* **session:** wire InitialPrompt to proto adapter and skip driver send when empty ([b8d9ed2](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b8d9ed297e9623b13a492dd23dafccd14555167f))
* **session:** wire status manager on new sessions before starting driver ([729968c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/729968c7b980f0132fa34c18db53e8459750ca72))
* **session:** wire status manager on new sessions before starting driver ([#111](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/111)) ([715fcd5](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/715fcd5ca4d6eda94f56aa016da8e45f88ee2e4a))
* skip shell sourcing in test mode to prevent service test timeout ([49eb0ba](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/49eb0ba5dab6438f9796f36fa6ff8da55b10875a))
* **startup:** resume session drivers for sessions with undelivered InitialPrompt ([f62b772](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/f62b77252ce8d3ff472ce95c4819a7fa6edfcc95))
* **status:** address second-pass UX review findings ([b03dc73](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b03dc7344430c8651c86cc34c6e07f9b23544ec4))
* **terminal:** prevent multi-tab disconnect from killing shared control-mode process ([#107](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/107)) ([4314926](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/43149267e596c515d481c1e7ac583eea37daf5fe))
* **terminal:** repair escape code pipeline for new Claude Code renderer ([#139](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/139)) ([dc71b82](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/dc71b828a6d6a61883cd12b7c666e836eda97c90))
* **terminal:** trailing-edge resize debounce + test isolation fixes ([#125](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/125)) ([e5a42e7](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e5a42e730124cd557528e43a8f8b0c839377c162))
* **tmux:** flush stale exists-cache in RestoreWithWorkDir and add --tmux-keep-server to plist ([12b992a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/12b992a32ca5e9997f6b042e719bc49ef99eec91))
* **triage:** address code review findings from post-commit review ([6030616](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/60306163562e4bf694580ad8b199c343db9fc0f1))
* **triage:** silent storage error, hung session timeout, and Claude detection false positives ([cc82510](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/cc8251090c0d6987e8f439fb1ba7b8cbce5d41e7))
* **triage:** surface storage errors, add timeout, harden claude detection, link notifications to backlog ([59d41da](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/59d41da13308eadabf3800e1279c4da11c011e28))
* **ux:** accessibility, status correctness, and detection bug fixes ([5dd16d5](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/5dd16d57a98a6fd8bcf27ce5da0ee8ce96e178d2))
* **ux:** session list accessibility and UX polish ([dee2af4](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/dee2af4dd361d35bb1daa84b218e1b58da487513))


### Performance Improvements

* batch HistoryLinker PIDs, guard hot debug logs, cache AheadBehind/CommitMessages, pool blob buffer ([#130](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/130)) ([e385af2](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e385af280c449e5f940387214cc563c6412e2d33))
* **memory:** replace wt.Status() with index-based diff + customizable session columns ([1a147e0](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/1a147e0d146b0c00064df0ab619a59bda37739e5))
* optimize CircularBuffer and eliminate full-buffer copies in status detection ([08a4ef7](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/08a4ef75c2a7cf193823fc187c4573adc4189771))
* **session:** reduce lock contention across session concurrency primitives ([5dc5d8a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/5dc5d8ac524a6c1ad9fec28ad0f561101c6e924b))
* **tmux:** add semaphore to cap concurrent capture-pane subprocesses ([fa54896](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/fa548964a70cc757ac46a5d49b810ca389b53f90))
* **vcs:** cache reachableSet results and batch-read blobs under single lock ([125f4ef](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/125f4ef7e3f32f0a1f05c213cd394e4ab2e5e3bd))

## [1.35.0](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.34.0...v1.35.0) (2026-07-07)


### Features

* **backlog:** enhance GitHub issue picker — PR support, timestamps, keyboard nav, history tier ([1e6e33e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/1e6e33eea3b6db1cdc25feab74b3464a880b69c6))
* **backlog:** GitHub issue picker — browse repos and issues to import ([4157558](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/4157558b1309879e570cb5a360288ca24fcaffde))
* build pinned tmux, wire TMUX_BIN into all test targets, add goroutine-dump TestMain and test-trace targets ([0fd79cd](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/0fd79cdfb798567017d624ac222fa8526cb36bb6))
* wire tmux.Binary() into all call sites so TMUX_BIN env var is respected ([d9b188d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/d9b188d1ecf382b8d37fda9c85e876a030853053))


### Bug Fixes

* **lint:** add concurrency:1 to avoid golangci-lint v2.11.4 race on go1.26 deps ([3407f0c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3407f0c161e3132362be9f175118be02a692480a))
* **lint:** analytics-exempt line order; chore(ci): make demo GIFs manual-only ([d275e54](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/d275e540c4935e6c06eba8257578eac8f3063c51))


### Performance Improvements

* drain responseCh non-blocking in waitForCommandOrDrain to reduce 6.6M block events ([6dc4552](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/6dc45527eeb7b0c3721397c02cb08547a08bafee))
* **frontend:** virtualize session list card mode with react-virtuoso to eliminate 1845ms scroll task ([bad2867](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/bad2867a448e08754e1ceb534604af86858b523b))
* singleflight coalescing for IsDirtyWithHint, go-git for IsBranchCheckedOut/getHeadCommitSHA; remove NOT STALE debug log ([f157fa8](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/f157fa8b09b329ced0ff41054b78fef9c5d3ed0a))

## [1.34.0](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.33.1...v1.34.0) (2026-07-03)


### Features

* **backlog:** add hard delete for backlog items ([56483ca](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/56483ca2ffa65f7b0b60c7a12d40f52df6481875))
* **backlog:** import backlog items from GitHub issues ([46cf6d4](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/46cf6d431f8604be9c645b7614278cf73f24bfdf))
* **perf:** add singleflight + hasUncommitted TTL cache to GoGitVCSReader ([6fc0fb2](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/6fc0fb20f187116698196946f82d707e3dc21f7a))
* **perf:** invalidate IsDirty cache on session Pause and Resume ([4cee38d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/4cee38dc0ffd2f164ce19dad01e4fab7fb543955))


### Bug Fixes

* autonomous sessions rejected with "path is required" via omnibar ([#157](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/157)) ([5ab6c4a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/5ab6c4a08a03dbb6b28e5ae98975a72b543878d6))
* **nav:** add Feature Flags to navigation menu ([3fa665c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3fa665cf20b250f51d09bb880fdcd9f1a7164c94))
* **perf:** release entry.mu before OS stat walk in HasUncommitted; typed nil returns in Do bodies ([71f52b3](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/71f52b39bc907b69b7c6103db641ed59c6e92db0))
* **perf:** rename misleading panic test, add scope comment, move InvalidateDirtyCache post-transition ([799a352](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/799a3521a5a040772cf9aa23a071b4a84361eaf0))
* **service:** fall back to launchctl load when bootstrap fails on macOS ([46bd0ea](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/46bd0ea9f5d92153f7bb279f56b2cbc0fcfdca56))
* **terminal:** correctly scan OSC/DCS escape sequences to stop render artifacts ([#156](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/156)) ([2151b4b](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/2151b4b2186627c64c1be1617e4e096918d5b491))

## [1.33.1](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.33.0...v1.33.1) (2026-07-02)


### Bug Fixes

* **analytics:** escape analytics session_id mismatch and dead mangle detection ([#149](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/149)) ([a121de8](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a121de83717185a5a42183288ffde1f8e0a298cf))
* backlog/triage sessions die on launch (shell injection + flag-parsing crash) ([#150](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/150)) ([8016921](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/8016921fa302c01ed9c16c5f568e410b9081b2b7))
* **backlog:** GitHub URL repo-path support, first-visit tour, and two related bugs ([#152](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/152)) ([6ef8164](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/6ef8164b215f0c08c4a497b00fd33da516e9a288))
* web-build target doesn't generate proto bindings on a clean clone ([#155](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/155)) ([1bb135e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/1bb135e8d93456c70db12ceb77b9f335369925f9))

## [1.33.0](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.32.0...v1.33.0) (2026-07-02)


### Features

* **pr-status:** show PR badge in row mode and use go-git for branch detection ([664fbfb](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/664fbfb118d036a7ef52e0519a05d9e8368f22ca))


### Bug Fixes

* **codesign:** correct otool byte-order in verify-codesign plist decode ([ca60c0a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/ca60c0ae893ba542a62cc46c5789af38fb57da4c))
* **css:** enable scroll on unfinished tab container ([fa5f37e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/fa5f37e25607ca094858655a57cbc0ca9202f368))
* **lint:** suppress norawexec on lookPathOnlyExecutor stub ([d054495](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/d054495cb49d5a4151475df6fa0fe2e8cb99edc2))
* **lint:** use correct nolint directives for lookPathOnlyExecutor stub ([8987673](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/898767374dad24c5c6ab8e30aecf4ec5c96c5c29))
* repair broken release pipeline and build-from-source path ([#147](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/147)) ([1fc2ff6](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/1fc2ff6c90fe88af32f14fa600bdfc03a63fcf54))
* review queue auto-advance respects preference after approve/deny ([c63886a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c63886aa90a2354e41140a51280ad86eadfc06df))
* **unfinished:** stack GitHub auth banner vertically so Connect button is always visible ([750d252](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/750d252092abf455d7c20ad8ad143486e28674d2))

## [1.32.0](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.31.1...v1.32.0) (2026-07-01)


### Features

* **artifacts:** extract PR URLs, commits & external URLs from JSONL history ([#129](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/129)) ([bfe06a5](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/bfe06a543ce070f5e87b7a501ccd0dda1a2221c2))
* **autonomous:** P0 foundation — AutonomousDriver + StatusChangeListener fan-out ([#105](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/105)) ([95b7c69](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/95b7c696df5ca3c0eea6f0e81d6c56ac664ba978))
* **autonomous:** triage migration, review queue UX, backlog MCP tools, session detail polish ([633e88d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/633e88d7b56d9bf8d9077c3f2109aadaf46b383a))
* **backlog:** implement CancelTriage RPC and session delete button ([a690c36](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a690c366d6704651b913a60dab6b8774303a7f45))
* **detection:** add StatusWaitingForAgent for background agent state ([#115](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/115)) ([dddb62d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/dddb62d555e2752abfca5d25ce79c946580bf6aa))
* **detection:** detect monitors-still-running as WaitingForAgent ([#121](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/121)) ([995d065](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/995d065c81d059fbc7de93304efe56ca407af351))
* **detection:** fix session status indicators + observability ring buffer ([#110](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/110)) ([f9f3079](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/f9f30798eb9bb44a0da3a46f3593234061d347b0))
* **detection:** surface WAITING_FOR_AGENT as distinct SubStatus chip ([#126](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/126)) ([e5f80e8](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e5f80e8bf4b691212b9524cfcab216caf5e3a43a))
* **events:** fix event pipeline gaps for cross-surface state consistency ([#120](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/120)) ([016b558](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/016b5584b5005363c7160e95181f307224264421))
* **files:** local file browser with iframe/SVG rendering ([#113](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/113)) ([e55ada1](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e55ada1df4ed8a157b21949b74c9852823cf7e05))
* gap-finder workflow + SESSION_STATUS_RESTORING ProtoToStatus fix ([#123](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/123)) ([45a5a91](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/45a5a91d53480f500e00fa584e4db7b115edf309))
* GitHub work continuity — persistence, annotation fallback, and type-safe RepoRef ([3be7e09](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3be7e0902f57295fb17953d9ff3a84cabcfd3b9f))
* GitHub work continuity — UserPRCache, GitHubUserService, and Unfinished Tab integration ([#141](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/141)) ([e322a7e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e322a7ebf798ba9e18543fd9d84e396ad065d501))
* local file browser + detection readline fixes ([#116](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/116)) ([5ce6c1c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/5ce6c1c0914c1e774b851f2ac8025a21fb7208f1))
* **omnibar:** add [@alias](https://github.com/alias) session presets ([#122](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/122)) ([a65f7d2](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a65f7d2ebfd49239c5436f01e2978984dfa4d3bb))
* **omnibar:** alias name_prefix field and trust-dialog double-fire fix ([#128](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/128)) ([7dbfb10](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/7dbfb10c27524319ad63e918a3f4ea704b309818))
* **onboarding:** offer to install Claude Code hooks during onboarding ([#138](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/138)) ([41e0206](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/41e0206f54acbf58203959fbc697e173cb7471fb))
* **pane:** add session peek modal triggered from pane picker ([9bf226a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/9bf226a7564e54b36b433cc52a359c573887cd14))
* **reconnect:** jittered backoff reconnect for session-watch and terminal streams ([#136](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/136)) ([837ba8c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/837ba8cc70eb6f637c2b3bab2a4b27838e1d1113))
* **registry:** typed feature catalog replacing comment-based annotations ([#112](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/112)) ([6232826](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/6232826397e21f803d4af4bc01af481b7ac39545))
* **rules:** auto-suggest rule name from criteria inputs ([#140](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/140)) ([d072abc](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/d072abc37fcb228dd052cd38cb8c324eb8c3bdcf))
* **rules:** structured rule builder, template library, analytics→rule workflow ([#103](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/103)) ([48adec6](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/48adec6b2e47301106ea1b9192828fea445e83b2))
* **server:** startup fast restore, terminal snapshot fix, build warnings ([#128](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/128)) ([e158b30](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e158b305f3bb7b19e9a81e772f082140043df82a))
* **session-list:** bulk selection for row mode with undo-on-delete ([#137](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/137)) ([3571d03](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3571d037fa81e3f3b1a804da21dbb6adbf7376ba))
* **session:** add 30-min background reaper for paused-session tmux processes ([66e33e2](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/66e33e24b88bf91153f1d4b935ce9cfdd63ff224))
* **session:** enable/disable autonomous mode on existing sessions ([4f2967c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/4f2967cfb604880a4ede96e7e7c2cf0db90a10c3))
* **settings:** add UpsertAlias and DeleteAlias RPCs with AliasesManager UI ([#124](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/124)) ([e54f41b](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e54f41b012370f4f3620e2fe64cad122230fc66e))
* **status:** unify session status vocabulary across UI ([c42514d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c42514d4020c41c6ad16ec2f546846e257a81563))
* workflow run history, session archiving, slash commands, and pause memory optimization ([9c23e61](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/9c23e6126664bc7faf458babbefc1fc7069e5c99))
* **workflows:** Quick Workflows — [@slug](https://github.com/slug) omnibar, management UI, cron scheduling ([#106](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/106)) ([883deca](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/883deca379d7529f921d654b6671c559c7766ab9))
* **workflows:** session affordances, retention enforcer, bulk-session RPCs ([ac4efa1](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/ac4efa121abdb34649470cc16133e0a04872e20e))


### Bug Fixes

* **backlog:** replace idle triage sessions with headless pool calls ([#127](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/127)) ([2d7e116](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/2d7e116ca3f624a891babb2e27aa447e904c50be))
* **ci:** force-add bench-baseline.txt to bypass .gitignore in benchmark gate ([ebd4278](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/ebd4278098639893694f192f457fb214ed481257))
* **codesign:** auto-run setup-codesign and fix OpenSSL 3 PKCS12 compatibility ([de6c7a6](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/de6c7a62ca8ddb61ce728d2094e59808bac8a3d6))
* **codesign:** install binary to ~/.stapler-squad/bin/ before signing to prevent sealed-resource invalidation ([6c539c3](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/6c539c31202e181c93b5905d929d5a49067c6591))
* **db:** make approval_rule JSON fields Optional to fix SQLite migration ([3f06c42](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3f06c420517312b4d7bfed3ae5c4201a9c3c9c90))
* **deps:** upgrade gopsutil v3 to v4 to drop crashing go-m1cpu cgo init ([#129](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/129)) ([69bc09f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/69bc09fa3564ecd7d965fc51386311c5b49bf79d))
* **detection:** detect indented spinners and CR-overwritten esc-to-interrupt ([#108](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/108)) ([54a5f63](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/54a5f637a3859dc901d521bb3f9861032616ab63))
* **detection:** detect WaitingForAgent when esc-to-interrupt appears below spinner ([44b455a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/44b455a751cc3907a9ce3fdb3b2c945929ba6a25))
* **detection:** detect workflow approval dialog and idle-while-typing states ([63c8ca9](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/63c8ca9cff55e40879a08954dcfd1c1a528c5dc1))
* **detection:** fix ⌛ Thinking chip missing on most active sessions ([375f7b0](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/375f7b0419a0d2011aedc9576aeaab27a90e4710))
* **detection:** use bottom-up scan in review queue for no-controller sessions ([5d2ba8f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/5d2ba8f85acaa209f96ae3d6ab70d9d3ef49688a))
* **history-linker:** preserve paused/hibernated session UUID on rescan ([#118](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/118)) ([fb0e49f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/fb0e49f723385a12a77f47fa67157c02cd3790e3))
* **install:** fix macOS FDA flow and health-check timeout on first install ([38c98b5](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/38c98b518a383d4aee9076420d87382e5701f843))
* **install:** increase health-check timeout to 120s for session-restore latency ([f64eea0](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/f64eea0bd4d55fd8b6cfee1def6bb0b2db253710))
* **install:** require launchctl bootstrap; remove launchctl load fallback ([9d3c503](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/9d3c503ec531b78a5f5808623bdd1aecec1f7c49))
* **install:** skip FDA prompt for non-admin users with cert-signed binary ([c24d088](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c24d088cd1bdb72225f0ac81cb16846b7d637c2a))
* **lint,status:** fix ESLint errors on main and complete status descriptions ([5635c56](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/5635c567e7c2b5ce9606e15b42b5fbe166cda2ba))
* **notifications:** auto-resolve stale toasts and Chrome notifications ([#109](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/109)) ([31fd160](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/31fd160c667b018a817e60b2b8cb0853d831084d))
* publish session update event on controller status change ([9241d3e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/9241d3e0bcb89c0f65971f64435f4afe4fab1064))
* **registry:** add workflow/detection RPCs to scanner methodToID map ([24388a0](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/24388a079da33430e2d880e0b0647c8124b27388))
* **review-queue:** suppress auto-advance on session status transitions ([#135](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/135)) ([8ec3e9d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/8ec3e9d4d170c86ce751858f4b62e6f6caafc2d9))
* **rules:** correct coverage false-positives and add three-state UX ([#104](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/104)) ([0d3d3af](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/0d3d3af82156d45b4bec22d1321b7272c548275f))
* **server:** wire SessionHealthChecker into server startup ([bec3c4d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/bec3c4d65a13e9d4d7984dacc3b3a1264a86e2aa))
* **session-driver:** add live output check before prompt injection ([aa9834c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/aa9834cdc11b87460eb2d706946cc1c4e07eac2f))
* **session:** preserve initial prompt on restart, defer controller startup, add StartWithSize ([b4c78a1](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b4c78a15b056f1b22e6bf1ada07d32778f9ec488))
* **session:** wire InitialPrompt to proto adapter and skip driver send when empty ([b8d9ed2](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b8d9ed297e9623b13a492dd23dafccd14555167f))
* **session:** wire status manager on new sessions before starting driver ([729968c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/729968c7b980f0132fa34c18db53e8459750ca72))
* **session:** wire status manager on new sessions before starting driver ([#111](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/111)) ([715fcd5](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/715fcd5ca4d6eda94f56aa016da8e45f88ee2e4a))
* skip shell sourcing in test mode to prevent service test timeout ([49eb0ba](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/49eb0ba5dab6438f9796f36fa6ff8da55b10875a))
* **startup:** resume session drivers for sessions with undelivered InitialPrompt ([f62b772](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/f62b77252ce8d3ff472ce95c4819a7fa6edfcc95))
* **status:** address second-pass UX review findings ([b03dc73](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b03dc7344430c8651c86cc34c6e07f9b23544ec4))
* **terminal:** prevent multi-tab disconnect from killing shared control-mode process ([#107](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/107)) ([4314926](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/43149267e596c515d481c1e7ac583eea37daf5fe))
* **terminal:** repair escape code pipeline for new Claude Code renderer ([#139](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/139)) ([dc71b82](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/dc71b828a6d6a61883cd12b7c666e836eda97c90))
* **terminal:** trailing-edge resize debounce + test isolation fixes ([#125](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/125)) ([e5a42e7](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e5a42e730124cd557528e43a8f8b0c839377c162))
* **tmux:** flush stale exists-cache in RestoreWithWorkDir and add --tmux-keep-server to plist ([12b992a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/12b992a32ca5e9997f6b042e719bc49ef99eec91))
* **triage:** address code review findings from post-commit review ([6030616](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/60306163562e4bf694580ad8b199c343db9fc0f1))
* **triage:** silent storage error, hung session timeout, and Claude detection false positives ([cc82510](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/cc8251090c0d6987e8f439fb1ba7b8cbce5d41e7))
* **triage:** surface storage errors, add timeout, harden claude detection, link notifications to backlog ([59d41da](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/59d41da13308eadabf3800e1279c4da11c011e28))
* **ux:** accessibility, status correctness, and detection bug fixes ([5dd16d5](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/5dd16d57a98a6fd8bcf27ce5da0ee8ce96e178d2))
* **ux:** session list accessibility and UX polish ([dee2af4](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/dee2af4dd361d35bb1daa84b218e1b58da487513))


### Performance Improvements

* batch HistoryLinker PIDs, guard hot debug logs, cache AheadBehind/CommitMessages, pool blob buffer ([#130](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/130)) ([e385af2](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e385af280c449e5f940387214cc563c6412e2d33))
* **memory:** replace wt.Status() with index-based diff + customizable session columns ([1a147e0](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/1a147e0d146b0c00064df0ab619a59bda37739e5))
* optimize CircularBuffer and eliminate full-buffer copies in status detection ([08a4ef7](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/08a4ef75c2a7cf193823fc187c4573adc4189771))
* **session:** reduce lock contention across session concurrency primitives ([5dc5d8a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/5dc5d8ac524a6c1ad9fec28ad0f561101c6e924b))
* **tmux:** add semaphore to cap concurrent capture-pane subprocesses ([fa54896](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/fa548964a70cc757ac46a5d49b810ca389b53f90))
* **vcs:** cache reachableSet results and batch-read blobs under single lock ([125f4ef](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/125f4ef7e3f32f0a1f05c213cd394e4ab2e5e3bd))

## [1.31.1](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.31.0...v1.31.1) (2026-06-02)


### Bug Fixes

* **lint:** gofmt rules_service_test.go ([cd3c4b1](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/cd3c4b1628e9b8ffa6daf487f31695573b7bf8ec))

## [1.31.0](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.30.0...v1.31.0) (2026-06-02)


### Features

* add support for Antigravity (agy) CLI ([a981bcb](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a981bcb16db6ee557c9a487b48703951c48d2cdd))
* **agy:** full Antigravity CLI support — hooks, install, UI, detection ([e66d058](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e66d05839789737cabad6d8b9401c3b431aff9e8))
* **analytics:** program detail panel with subcommand drill-down ([#85](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/85)) ([9d43582](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/9d4358272d7293457c6f6474480d66f4bd4b2341))
* **backlog:** automated triage pipeline with review panel ([fcafaed](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/fcafaedd9bdb2a01e8765d44d9d7324df0a80ec8))
* **backlog:** session monitor panel and backlog detail improvements ([80d3f3b](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/80d3f3bf60fbb949c549265055a9855e43a631b6))
* **backlog:** triage re-trigger fix, detail UI polish, backlog in mobile nav ([6a174c3](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/6a174c3a0e1298bec2cc387b31de51f5c0eb7ecd))
* **backlog:** workflow engine and status event audit log ([7458bcb](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/7458bcb33d42d98fa2602c8caaab44cd402b5106))
* **headless:** session/headless pool — cache-optimized background LLM calls via claude -p ([fba787e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/fba787e5c843848fceb76eb93654bf03ab8748a0))
* **headless:** session/headless pool — cache-optimized background LLM calls via claude -p ([0a4e10e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/0a4e10e7714c495375468a46c5da7bc44d712b87))
* **mcp:** tag MCP-created sessions with source:mcp ([e3191bc](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e3191bc271dbac302c944ee95e6c7f2ef5aaf36d))
* **memory:** surface memory pressure and fix hibernation sweeper ([f455f3b](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/f455f3bf655eea20690c3a5cdfdcb8ce5c132d5f))
* **memory:** surface memory pressure and fix hibernation sweeper ([5632d7e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/5632d7eacfcc47742b300b7b8ad097d7f0e0ed83))
* **memory:** surface memory pressure and fix hibernation sweeper ([2927de7](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/2927de74739889a092d796e11b19190d7516ba2f))
* **rules:** modal dialog, scrollable table, analytics deep-link pre-fill ([6f654e3](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/6f654e30e9b721c8ab1f36dc6522a38093bc56dc))
* **rules:** UX improvements — toast z-index, mobile layout, form sections, table clarity ([17b2a6f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/17b2a6f20d4ef2e110c11d2356bc60d42c46eb14))
* **rules:** YAML import/export and UX improvements for ApprovalRulesPanel ([#123](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/123)) ([ea92de7](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/ea92de7fc83f8b060eabb2d5425c9f13233bc1cd))
* **session:** immortal migration — ProcessManager interface + TmuxBackend + NativeProcessManager ([#113](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/113)) ([66b4c65](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/66b4c65179ce444bcedb14f97af87d1cb90020fb))
* **session:** session steering — supervised driver for all automated sessions ([874c1e6](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/874c1e63409953706378430326570fc2491112d4))
* **session:** WriteToSession RPC for sending raw input to a PTY ([5b528f1](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/5b528f1a015d202412b10084d0c41553f42d9c19))
* **shell-tabs:** complete UX discovery, error states, and full test coverage ([#93](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/93)) ([c380068](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c380068e34ff3e6772d9e1b9a4ee8bf5c092f9ca))
* **shells:** custom shell tabs — interactive PTY shells attached to sessions ([#109](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/109)) ([fb5a6d1](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/fb5a6d15d0e29b7e52cadf89412fac3f74ffc1c2))
* **upload:** multi-file + Android camera/gallery/file picker in terminal toolbar ([b4b43e4](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b4b43e4d04d3f9bc2281ae95765304873338e2ba))
* **upload:** multi-file + Android camera/gallery/file picker in terminal toolbar ([417ac0a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/417ac0a2c8821c18aa09f11cd7dcde0d021b5922))
* **ux:** paused session clarity — overlay, visual distinction, pause reason ([#90](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/90)) ([d07584c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/d07584cd95b6fb7a5f630a9db019de8d457b1ec3))


### Bug Fixes

* address code review findings from history-linker and workspace-service ([e80cb2a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e80cb2aea4bd9369b68ca52b83bd856b462002a9))
* **backlog:** repair triage pipeline — prompt injection, session exit, and oneshot flag ([cbc938b](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/cbc938bd4927ba6c6145148a85ad8cf948be08ab))
* **ci:** add ent ORM generation step before lint and build ([81e7ebf](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/81e7ebfb627186e5e3feaf89ec317594df2a351c))
* **ci:** allow ESLint warnings in full-scan path (push/workflow_dispatch) ([94b273c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/94b273ceb21252dd87ee451ebc747b4ac08fcf0e))
* **ci:** include session/ent/ in build artifact for test and cross-compile jobs ([3d823f1](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3d823f1169182cb82204649505610d67c77c668f))
* **detection:** detect ✻ asterism prefix as Claude active state ([#114](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/114)) ([a339b29](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a339b29c64117e3ec647f7a901a727562b79646a))
* **headless:** resolve all review findings — atomicity, security, concurrency, test coverage ([6f2cb76](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/6f2cb76fb287820f34f38b9a5113eb89326c523d))
* **lint:** remove embedded ReviewState selector in sweeper test (QF1008) ([3fbcac9](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3fbcac9f25cee49d421a9be8e2332acc501f94a8))
* **lint:** remove redundant embedded field selector in sweeper test ([7b437d8](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/7b437d8037d873a8b2fe411cda950df9a50efc9f))
* **lint:** resolve prealloc violations and remove unused shellWgWait ([29c52c5](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/29c52c5809efa20d0b830c3211850a61be95e161))
* **lint:** use LiveInstancesProvider and Active instead of deprecated LoadInstances/Running ([a99d967](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a99d967fdb023888e9d1fba4efb560a6fb82e597))
* **log:** prevent panic on service restart; fix ESLint violations ([38f666f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/38f666f0665ba7bc042deb6f9d9a66c97a02e735))
* **macos:** stable TCC permission grants via self-signed codesigning ([#112](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/112)) ([3cc037f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3cc037fb0eaa3f151d2acfdc6ca04b72e5d7e113))
* **memory:** address code review findings — cache I/O, RSS coverage, error UX ([8cc95ba](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/8cc95ba0f6b5e93296af2549d0e84126619397f8))
* **memory:** fix cache population, pause guard, and error UX for hibernate/pause ([27b5584](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/27b5584bd421acdc03cbf0de811aa333f149eff6))
* **notifications:** condition-change gating for health alerts + native notification lifecycle ([#92](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/92)) ([c9b08c5](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c9b08c5241bf6c48059df3f1fbd2beaa2db51228))
* **notifications:** fix type mapping, approval guard, and test enum values ([#110](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/110)) ([c4b2ee3](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c4b2ee346b76c74cf38db3bb52ae273b74b0ee48))
* post-merge build repairs for sync/upstream-20260528 ([dea6a86](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/dea6a869ca86668d147914fcd27b8c9a96899046))
* **session:** fix two data races and semaphore ordering from upstream merge ([5f3208a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/5f3208a82425aa0323794faae1c968b4e60039f4))
* **session:** re-detect conversation UUID after /clear ([3ec93c4](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3ec93c43ae0a307099b1f99c7592c02965d41bde))
* **session:** replace inst.tmuxManager.GetTmuxSessionName() with inst.GetTmuxSessionName() ([3651044](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3651044a4783502d1c17e664e57b0264653df4e7))
* **session:** replace time.Sleep with os.Chtimes in HistoryLinker tests to fix mtime race ([b731b6a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b731b6a560bb74580d7d5841ea95eea7010277e1))
* **session:** replace undefined NeedsApproval with detection layer check ([df56305](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/df563054c15be35f1983a7fc2b1baf969019e170))
* **sessions:** cascade session deletion to review queue, notifications, and modal auto-advance ([ce14e75](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/ce14e7586aa48a1e3789a42d3adfb194575f8e10))
* **test:** use Stopped status in seedInstance to avoid tmux spawn in LoadInstances ([6b2f9d9](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/6b2f9d92ba2d9a9b7204ab54e17e6abae38a909b))
* **tokens:** use UTC in IsStale() to avoid timezone boundary false-positives ([b0cb29d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b0cb29d294271e7cbe1bceb7db300111a7d66b0c))
* **ui:** rename Gallery button to Images in terminal upload toolbar ([a23a124](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a23a124cbce4507c13001f7ffdf2e9df23b889d4))
* **ui:** show pane header tab strip on mobile (remove display:none at ≤768px) ([0eae9e6](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/0eae9e61b392cc6b96bb533e5cf6e5c2382bdb64))
* **upload:** extract FileList to array before input reset to fix Android upload ([c2ba4aa](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c2ba4aa156036a38143a0a029ff3c5845a635466))
* **upload:** fix stale upload tests and add disconnected-state UX fallback ([ebb8a1b](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/ebb8a1b3080babb41ef995c861d9386690f1ba02))


### Performance Improvements

* debounce omnibar Fuse searches and pre-sort sessions selector ([3231d75](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3231d75a5942fe77cc3bdf7d8cef99c90b125d15))
* eliminate hot-path allocs and reduce JS bundle size ([#107](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/107)) ([7e14c40](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/7e14c407435b01f312038fac1b7b3a933e595a84))
* eliminate LoadInstances per-request in WorkspaceService and stagger git-status bursts ([dc99f6d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/dc99f6d79823bdc2c7c7ea56f52bcdd92b4c38dc))
* hot-path alloc elimination, go-git low-alloc index scan, JS bundle reduction ([#111](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/111)) ([14cc562](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/14cc562140030c42635d2071af0c61e3fd011dcf))
* reduce goroutine wakeups, lazy-load xterm.js, memoize SessionCard, direct SQL updates ([#122](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/122)) ([4104b01](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/4104b01dec64aeecc91d7a49e2b09437b32b3204))
* remaining enforcement tests + CI coverage ([e8c150f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e8c150f5dee4a3b1928a401dde48165998203a03))
* **session:** lock-free GetTimeSinceLastMeaningfulOutput via atomic shadow ([22d1de5](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/22d1de574786e04f038a38b0f11c103a4070b9fe))
* **session:** lock-free shell registry + allocation hot-path fixes ([8b883f3](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/8b883f37052af83299ef4f3752f2e487813a2f59))
* TTL cache for DiffShortstat + zero-alloc enforcement tests ([98d503c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/98d503c756cb2b71f0e5e374fc2af869ef1d1df6))

## [1.30.0](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.29.0...v1.30.0) (2026-05-18)


### Features

* **insights:** token & spend monitoring dashboard with model-over-time chart ([#104](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/104)) ([6b682cb](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/6b682cbc02f25dcda630cce13724b38f5d94b01a))

## [1.29.0](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.28.0...v1.29.0) (2026-05-18)


### Features

* **backlog:** add full backlog management layer ([#74](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/74)) ([765b904](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/765b9049729d80d14181a228d23205b1c622bdd1))
* **files:** resizable tree panel, mobile layout, recent files, quick-open palette ([#81](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/81)) ([78ecb19](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/78ecb19c9e547de968c2ed107964574aba0bcc68))
* **mobile:** mobile UX fixes, Go concurrency fixes, reflect-and-fix enforcement ([790d10c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/790d10c01ead2a5a9a3affd9bada79a10203fbed))
* **mobile:** pane header mobile fixes and session row layout improvements ([b4e841e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b4e841e61814d6d1d195839031bf4cf9f0ff48d5))
* **ui:** dark slate theme, compact rows, onboarding modal, /help hub ([#79](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/79)) ([cf5b838](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/cf5b8380a4a75cfc416aa8102271ca890c64c5c8))
* **upload:** generalize file upload to accept any file type with chip UI ([#80](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/80)) ([fb70cf3](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/fb70cf315f4dd04156f2b0a5f6984c52ac7d923e))


### Bug Fixes

* **analytics:** serialize events as snake_case integers to fix null duration_ms ([0c2b35e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/0c2b35ee534fc4cdfbd3331882983c193962b3d3))
* **mobile:** keyboard visible on foldable widths; restore overflow menu in row view ([13c7950](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/13c7950b6ae38024c261062ae0f6bd0a75bd7b4a))
* **sessions:** pass full action set to SessionRow in row view mode ([58d8aa3](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/58d8aa3f44ebba1be81bb4c29e57907955c73ef0))
* **tests:** use meaningful alt text on FileChipList thumbnail to fix role queries ([e67f63d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e67f63d7f6c323bd8d795d654e28f5460bf528b6))
* **theme:** add missing statusDot and transition tokens to contract ([9f045cf](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/9f045cfe2d8ba6813b1ce93a32896324384623b9))


### Performance Improvements

* eliminate forkExec lock contention from hot subprocess paths ([#102](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/102)) ([79582d4](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/79582d49563347917065c73ee61d51dba5c9ac17))

## [1.28.0](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.27.0...v1.28.0) (2026-05-15)


### Features

* **analytics:** pluggable analytics system with SQLite storage and ESLint enforcement ([#69](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/69)) ([74f6f28](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/74f6f2819e1df1b64a4e0b45950a60dc7a0bfee0))
* **create-session:** opt-in to create directory + git repo when path is missing ([#43](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/43)) ([6e0ebe7](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/6e0ebe7fd0f56abfeb469c89055aaa2d5474d0c8))
* **events:** add sequence numbers and 1-hour catch-up replay to EventBus ([03bbfc7](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/03bbfc7e0ac6158ee778bed206d021253c300ce9))
* **files:** PDF/video inline viewer and ranger-style keyboard navigation ([#71](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/71)) ([f753a86](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/f753a86da0624aae2e2dfe1020cf35da9e134c03))
* **mobile:** add "+" pane button to mobile tab strip for split creation ([178d893](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/178d8937b729e083d099b826fda2c445d441726d))
* **pane:** add action bar with V/H keyboard shortcuts to pane picker ([9153f7e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/9153f7ef74dd81c2758b184a08c3f7945eba36d8))
* **pane:** keyboard-driven pane picker and smart session routing ([f7b437e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/f7b437eba59bbc2661bdc675d1fbaa34bd99aa02))
* **pane:** open session in new pane via Alt+click, overflow menu, and omnibar button ([37cb863](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/37cb86374007afdff3b0f55f57ae711aa6ca1a33))
* **queue:** event-driven review queue — eliminate 2s polling lag for controller sessions ([#68](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/68)) ([c66db93](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c66db9383eda0f5ae5f8acdcc436429b68c99fd8))
* **terminal:** robust resize quiescence, scrollback, and mobile gestures ([#67](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/67)) ([57ae1c1](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/57ae1c16fa8a1c681e4db7b3a2c04b6529ee2176))
* **ui:** replace emoji and unicode icons with Lucide components ([f97ed72](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/f97ed72f5011ecebeed11953232c2f0103b7976e))
* **unfinished:** count untracked files in DiffShortstat; default to GoGitVCSReader ([d2fe92e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/d2fe92e90a947b26677a96dc4feff3d94d1a8528))
* **unfinished:** VCSReader interface with CLI-git, go-git, and jj implementations ([e2c396c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e2c396ca7900747e9e75643219ab85304e84cac8))
* **ux:** cyberpunk theme system, cockpit layout & keyboard shortcuts ([#51](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/51)) ([e538e4b](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e538e4b9e1a5e4121d5d6a448a8a0bc11d7b3dc6))
* **ux:** notifications page, nav badge, and smart pane targeting ([49bae61](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/49bae61ba9e349cb99b3cceaf968a478065f4f31))
* **ux:** tmux-style tiling pane engine with resizable splits ([8b45f92](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/8b45f92dbdb1b45999fa4fa02d7b24285be016ce))
* **ux:** unified tmux-style tiling — any pane can show session list or detail ([c598ff1](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c598ff16b193dfd59eedf27b6e1473455068c65e))
* **ux:** UX polish pass — session list split, toast, toolbar, card density ([123d24c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/123d24ce3f932b827bf4512cc7266b5a5b9e5a7c))


### Bug Fixes

* **a11y:** fix WCAG AA color-contrast violation in reset-layout button ([670fab2](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/670fab2e9164e165cfb34320385c10b35ca3aa51))
* **a11y:** suppress card fade animation under prefers-reduced-motion ([d0377bd](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/d0377bdd343f402e88d60266e7a848a99a05c91b))
* address is-it-ready review findings ([e038ef6](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e038ef6b4beaed0967644b06fc511c96f17c6353))
* **analytics:** replace analytics-exempt with real track() calls in page.tsx ([ee0eb16](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/ee0eb1661da746fd4e1859ed7e2be7116a7749d1))
* **build:** move vanilla-extract style to .css.ts file ([38a6806](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/38a6806e06c4acd7d30b72635540a31cc74396c1))
* **ci:** resolve pre-existing benchmark path and analytics lint failures ([77e2d40](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/77e2d4086177143d60200dbe2ce62018862d65e3))
* correct bugs found in second is-it-ready pass ([c83e653](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c83e6531e0f8dfa7c09d46783f75e1a27e6ac1c4))
* **deps:** address PR review comments ([64eafd5](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/64eafd5e47246e5822c8af9a92d25500255f0e91))
* **deps:** fix InstanceReader docstring and remove duplicate StateStore init ([a9b9b75](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a9b9b75366389b8d1952742fa05b9c425d1ac30b))
* **executor:** bound all blocking test reads/waits with 10s timeout helpers ([b309d96](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b309d96ef56d30218529e6f9101c0629a06e761b))
* **executor:** bound stderr test with context timeout to prevent hang ([45b7444](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/45b7444abd42e7c9da3002346f4c3277fbcdaee3))
* **frontend:** resolve TS type error in SessionDetailView + add planning docs ([43bbef3](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/43bbef364dba4e9c9666ff68e2ee0c7cdf68faa6))
* **lint:** resolve all pre-existing ESLint errors in full-scan mode ([b856ef8](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b856ef8f3e3a974c9f22651350b466be03a366bd))
* **lint:** resolve all pre-existing ESLint warnings (react-hooks, a11y, next) ([b912a58](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b912a58456df500effcbb4a472fb08e1e9c07bd6))
* **lint:** update norawexec analyzer and add nolint directives to test helpers ([468a470](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/468a4709ebae20c454d0060b3338316c4d651453))
* **mobile:** comprehensive mobile UX improvements — pane switcher, toolbar, keyboard ([#61](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/61)) ([ec75da8](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/ec75da8e660751fbc436ea160f4bd0d1435f8ea6))
* **mobile:** restore scroll on sessions page by constraining leafContainer height ([b1d23e8](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b1d23e8ec27e3dd4825678dcc4aa94def726d91b))
* **mobile:** session navigation, list scrolling, and bottom nav height ([#63](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/63)) ([c669e74](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c669e74482a28dc2daca31d755f74fe4dba0c04d))
* **mobile:** show session tab bar on mobile when embedded in pane ([20f92d1](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/20f92d15de6f1f2fb93b462fa0b512652f42e2e4))
* **nav:** show badge counts on icons when sidebar is collapsed ([#70](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/70)) ([e9582b8](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e9582b81e87d91d84f07546019640007bd7648ca))
* **nav:** surface Notifications and Settings in desktop header bar ([4fc2a86](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/4fc2a8697915d54da7957eee4f0fefdbc6d72fde))
* **nav:** unify DrawerNav with NAV_PAGES — add Notifications, Settings, Unfinished ([21be016](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/21be0165b8b8d0d99e6495e3f8f7333be4b30044))
* **notifications:** publish EventApprovalResponse to event bus for cross-device sync ([133067f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/133067f8db226d714e3b7e7f36c1051142c25055))
* **notifications:** resolve session title in approval and question notifications ([b6e2b57](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b6e2b5705a3fe210d20f4b4a42773d909d0f1989))
* **pane:** picker always shown with 2+ panes; sessions moveable between panes ([fd1e010](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/fd1e0105762694580207f07705864341a4515718))
* **pane:** prevent double picker on sessions stream update ([339bb07](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/339bb07c82802085681096bd8d7d8bb41af67646))
* resolve all non-blocking review findings ([27602fb](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/27602fb5829f97d4fd49d617fa83ef2d149f991d))
* **review-queue:** evaluate controller sessions on every poll cycle ([#72](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/72)) ([910cd19](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/910cd193bef6fbb511eb4917347c39faa3fa5183))
* **startup:** enforce tmux-before-sessions ordering with proof token ([94420fc](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/94420fc92cc1b3ad8863691063957ae313cecc16))
* **startup:** wire notification store before subscriber + tiling pane fixes ([1523b0d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/1523b0d3e2aed0152d72ce485d22feb65d89e452))
* **terminal:** correct snapshot rendering after resize ([3851540](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3851540dbe81cc839d260863df4bc79e04ac9b73))
* **terminal:** sync cursor position after snapshot replay and break resize oscillation ([347d991](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/347d991a581f6a059ffe9f584ae6dd2ae4ca7c19))
* **tests:** update type assertions, mock setup, and e2e fixtures ([c188efe](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c188efeaec144ade267ed0566552af5c9b5d7330))
* **test:** update makeStaleInstance to access cache via contentProvider ([ce627fb](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/ce627fb0631485a7aa8ea63e6828062ecec01f83))
* **types:** make isValidTab a proper type predicate for SessionDetailTab ([bb3f99a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/bb3f99aada248cab6a69d67386072b0ff58c4d7c))
* **unfinished:** add --no-optional-locks to all scanner git commands to prevent index.lock contention ([28c1241](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/28c12412f310dff24061b24e05b869af9e12890b))
* **ux:** stop review queue page from spawning a competing WebSocket stream ([b1fff3d](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b1fff3d65306c3c8ebd006e9274a72cfd7aaf717))


### Performance Improvements

* fix all hotpolllog violations from InfoLog extension (PerfFix-2/3/4) ([b81da4e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b81da4e07780b0686f81a58a0811cefd9eac4ec1))
* **log:** async writer eliminates log mutex contention in hot poll loop ([11f2d3c](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/11f2d3c8b9e524e71757edf6dc62c1cfe192deae))

## [1.27.0](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.26.0...v1.27.0) (2026-05-06)


### Features

* **classifier:** safely parse multiline python -c blocks with # comments ([#97](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/97)) ([be05345](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/be05345332c65b431a656002f0223917ee0f3c47))
* **executor:** safe subprocess framework with zombie prevention and process group management ([4d03970](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/4d03970402070b9bd841962fe25a0ac24df0e155))
* **lint:** add norawexec lint analyzer and safeexec framework plans ([cf96301](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/cf963014f6d95290cbf94eac9371e8aa48f7ee77))
* **omnibar:** auto-populate session name, first prompt injection, inline shorthand ([#95](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/95)) ([58d94a7](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/58d94a746d377fde1fb395bdca482747a1fc6bb7))


### Bug Fixes

* **control-mode:** eliminate 3s timeout race and blank terminal on dead session ([006b45a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/006b45a245ac6d5609166b946739ab13f856cb02))
* **executor:** resolve golangci-lint violations in new executor test files ([d6f154f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/d6f154f7789dbc89d2193d523161f3be79a34ace))
* **session:** add WaitDelay to all missing subprocess calls to prevent zombie accumulation ([3224302](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/32243022110659eda4dbcbeea94a0464392e8dfc))

## [1.26.0](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.25.0...v1.26.0) (2026-05-05)


### Features

* **adr:** add ADR-010 frontend modularity + enforce with eslint-plugin-boundaries ([685eaba](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/685eaba154332bacf854edb954d3ba3d6f7418e4))
* **classifier:** add approval rules, parser fixes, and CommandPattern linter ([#93](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/93)) ([a809681](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a809681d6a0fbe1672143cc942db780768a2fecf))
* **classifier:** auto-allow gh api PR review workflow commands ([#46](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/46)) ([e996dce](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e996dce6d66a28b245963e60dd22dbc9ed8d4cd7))
* **debug:** stream browser console logs to server via LogClientEvents RPC ([efac73a](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/efac73abcf28c00b66f1b1dcc838a290528ba452))
* **engineering-excellence:** DI framework, error observability, CI hardening ([b2f692f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b2f692ff6384c834d2b81c1da8ec45bd4174b2bc))
* **engineering-excellence:** DI framework, error observability, CI hardening ([13ec9f3](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/13ec9f3e5237fe26754ebab557a7d0d7edcb8a1e))
* **file-tree:** performance, themes, and file browser enhancements ([#86](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/86)) ([3f25b10](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3f25b10a2e2877bcc60d0cbfd522bc2d3be728bb))
* **lint:** add hotpolllog AST linter and remove stale debug logs ([e40e531](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e40e53165ee4eb0862436c006ade8572a78bd352))
* **log:** runtime log level control via REST API and debug menu ([34bcaf0](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/34bcaf0d8c7298da708471828ce06a39a788d479))
* **mobile:** collapse secondary toolbar actions into ··· overflow menu ([ef342b6](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/ef342b6312fb09a34d891420612c0215fcad0bd1))
* **ratelimit:** detect Claude rate limits and auto-resume sessions ([#53](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/53)) ([ff5119f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/ff5119f3d5bce43ac44779bf7daf6da4a54b609e))
* **ratelimit:** push-based output notification + repository improvements ([a0660b9](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a0660b9636c973d748d220e20b750556f32491b7))
* **rules:** close coverage gaps found in approval analytics ([68602a4](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/68602a4cab7b5f857d78e49fef5a3265f5adb03e))
* **session:** add ClearConversationState RPC + expand registry test coverage ([c7e9547](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/c7e9547409c8d12e34bda6f9d4b6482bed5ad969))
* **session:** add New Project creation mode with git init ([#52](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/52)) ([e2e8964](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e2e89640ae5fef699ce4486fd4bdeb73315a30d6))
* **session:** persist review queue interaction state through restarts ([e22a4ca](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/e22a4ca4b821d7ca51847312d3a38ae8cc922c68))
* **ssq-hooks:** add claude install target and proper hook output format ([#45](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/45)) ([01d77ac](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/01d77ac93fa6481bab7c9117b6dba7e7ca0b39ed))
* **streaming:** WebSocket bridge for Watch* RPCs + global session context ([a374322](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a374322b9c7a9c618e8d9623dbc6ecf6f9268f27))
* **tmux:** priority CM sender for low-latency input forwarding ([93cfa92](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/93cfa924bced4a9442499463ed6112f4c73c3c11))
* **unfinished:** view diff modal + extract DiffRenderer as shared component ([47aa99f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/47aa99f8e94212aa2947934922e47b6fb7cb8ab7))


### Bug Fixes

* address PR review comments from Copilot ([d8aded5](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/d8aded55a3a98e4afd8dfdb6b27461b7e865e5ef))
* **adr-003:** eliminate all time.Sleep from test files; enforce with lint gate ([6c18a96](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/6c18a965647c14796a74a5de10b8a96a48d79f50))
* **bench:** restore benchmark baselines from upstream-fanatics/main ([2aa57d7](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/2aa57d7d27398207519314c35c63e286ea70d296))
* **concurrency:** migrate mutexes to deadlock-detecting wrappers + zombie reaper refactor ([f8f012e](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/f8f012eb0f4f06a8bb722c7035c293b4b862bc31))
* **detection:** fix review queue misclassifying active sessions as idle ([#54](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/54)) ([d076dbe](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/d076dbed01373a2488ecc914783e4caf09f69e24))
* **install:** build ssq-hooks to ~/.local/bin during make install ([3321fc5](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3321fc5256673fa3805f2e36d81df2321638d881))
* **lint:** fix forbidigo violations in test watchdog helpers ([28645ac](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/28645aca7e0d6b18ef8ad01e14e9de933cd73932))
* **lint:** remove invalid _comment property from boundaries/dependencies rule ([3969fb4](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3969fb4ac60e6556521a7d15ce9d593849acbb8f))
* **lint:** suppress gochecknoglobals on runtimeLevel atomic ([0058fad](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/0058fad85a9498e230f64b76ecb9a63411afd3e5))
* **omnibar:** session name typing no longer resets one-off creation mode ([b1398cc](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/b1398cc0f0724a9d58efd4d52a45a10d47c76aff))
* **review:** address Copilot review comments ([6464477](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/64644771da87ea07f46e1afad16715654de0d38e))
* **review:** address remaining Copilot review comments ([9d25b4f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/9d25b4fa93f96f8c74564246eb8006766e22e0e3))
* **server:** use poller cache for WatchSessions; block on PTY pause ([18cd90f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/18cd90f2bbae9d310b4b9493258b79288b81154c))
* **session:** reduce zombie accumulation via WaitDelay and HistoryLinker backoff ([46756ef](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/46756ef2a412d024381f4ceb8bf4df26e14acb44))
* **streaming:** replace polling with push-based updates for VCS and notifications ([14960de](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/14960dec217262ae8378a3795662023e983eaa24))
* **test:** prevent tmux server socket leaks across test runs ([7485594](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/7485594cd1466a96b590b687a53e6db90f0a55e7))
* tmux session creation reliability and review queue force-advance ([a3d8655](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a3d865505fb239d522896d94a40ae230ea6b850e))
* **tmux:** initialize priority channels in CM dispatch test helper ([f9da30f](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/f9da30f765cf9bc202b9d6a233cb41cb2f5268de))
* **tmux:** initialize priority channels in CM dispatch test helper ([a7ae705](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a7ae705be731801ec561bc769b4bca08541e894f))
* **tmux:** non-blocking resize and fire-and-forget input to cut CM round-trips ([f0716d2](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/f0716d2133a3fe0a95a5518b051bcc8bc238e19a))
* **ui:** auto-reload once on ChunkLoadError to recover stale build cache ([3fd8ba2](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/3fd8ba29aa9106b773f04e37244a4eb9f6d503af))
* **ui:** pre-populate worktree dropdown when repo is pre-selected ([784eac4](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/784eac4caf254382caa6ce2f28334210e48cce91))
* **ui:** remove nav click handler that broke Next.js routing ([0cbeda8](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/0cbeda8f0b8b0a08e929ebd301ab2a83634bab09))
* **unfinished:** compare against remote tracking refs and add GetWorktreeDiff RPC ([dc605ad](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/dc605adcb1d208db902fd4baeba82ac62ce84205))


### Performance Improvements

* eliminate mutex contention and allocation hotspots ([#94](https://github.com/TylerStaplerAtFanatics/stapler-squad/issues/94)) ([6f3b278](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/6f3b2781f5420d425741cf390f97ad3e94d1ce65))

## [1.25.0](https://github.com/TylerStaplerAtFanatics/stapler-squad/compare/v1.24.0...v1.25.0) (2026-05-01)


### Features

* **zombie:** set PR_SET_CHILD_SUBREAPER on Linux so tmux's zombies reparent to us ([d597fd6](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/d597fd653dbbc7e24625a7e86fd2615125a3e3ef))


### Bug Fixes

* **ui:** show GitHub info in VCS tab; fix action sheet z-index ([9b95d93](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/9b95d93c8a185bcd2c058f54c7399d5dceb6efc8))
* **zombie:** filter to direct children only, add spawn registry for origin logging ([a7d8fe2](https://github.com/TylerStaplerAtFanatics/stapler-squad/commit/a7d8fe27d17d6caf1ca3c8e473fb4b106fbbb123))
