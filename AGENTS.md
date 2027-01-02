# gpsu

Fan control for Dell PowerEdge servers over IPMI. It uses Go 1.27 and Cobra with its own IPMI 2.0 client. App code lives under `internal/` (no `pkg/`). Composition root: `internal/app`. CLI: `internal/cmd`. Entrypoint: `main.go`.

## Commands

Tasks run through Taskfile rather than Make. golangci config: `build/golangci-lint/golangci-lint.yaml`.

```bash
task check          # generate, fmt, vet, modernize, test, test:386, lint, vuln: run before every commit
task generate       # templ components, then the Tailwind stylesheet
task build          # static binary in bin/gpsu
task test           # -race over every package, then the 80% coverage gate
task test:386       # every package as a 32-bit build, on amd64 hosts only
task test:e2e       # in Docker: ipmitool against the fake BMC, PostgreSQL, Vault, and OpenBao
task lint           # golangci-lint run, then the betteralign check
task fmt            # golangci-lint fmt, then betteralign -apply
task modernize      # fails when go fix would change code, and FIX=true applies it
task fuzz           # every Fuzz target for 30s, or FUZZTIME
task mocks          # regenerate mockery mocks
task vendor:htmx    # vendor htmx and its SSE extension from the pinned release
task vendor:webauthn # vendor the SimpleWebAuthn browser bundle from the pinned npm release
task vendor:fonts   # vendor IBM Plex Mono from the pinned npm release
task docs           # regenerate the CLI reference under docs/content/usage/cli-reference
task docs:serve     # preview the documentation site with live reload
task docs:build     # build the documentation site into docs/public
task docs:tidy      # update docs/go.sum to the theme version in docs/go.mod
task docs:preview:build # assemble the published versions with this checkout as nightly into docs/public
task docs:preview:serve # serve that preview on http://localhost:1314/
task changelog      # regenerate CHANGELOG.md with git-cliff
task tag:bump-minor # sign and push the next vX.Y.0 tag on main (also tag:bump-patch and tag:bump-major)
task release        # publish the release for the current tag with build/goreleaser/stable.yaml
task release:nightly # publish the nightly image of HEAD with build/goreleaser/nightly.yaml
task release:check  # validate both GoReleaser configs
task dev:up         # gpsu in passive mode beside Alloy, Loki, Prometheus, and Grafana
task dev:down       # stop that stack and keep its data
```

Single package: `go test ./internal/cmd -run TestNewRoot`.

## Generated code

Never edit mockery output. Regenerate it with `task mocks` and commit everything it writes.

Never edit `docs/content/usage/cli-reference`. `tools/docgen` writes it from the command tree with `task docs`. Commit what it writes. `TestReferenceIsCurrent` fails when a command's help changed without it.

The web UI lives in `internal/web/ui`. Never edit the `*_templ.go` files or `internal/web/assets/static/app.css`. Edit the `.templ` files and `internal/web/ui/styles/app.css` instead. Then run `task generate` and commit what it writes. Never ignore or untrack the generated files. A release builds the tag's module from proxy.golang.org, which holds only committed files. A clean clone then also builds with plain `go build`. The test workflow regenerates both and fails when the result differs from the committed files. Each `*_templ.go` file records the templ version that wrote it. A templ update therefore commits regenerated output. Renovate can't run commands on its branch, so its templ pull request fails that check until someone runs `task generate` on the branch and commits the result. Tailwind runs as its standalone binary. The Taskfile pins it by version and SHA-256. There is no Node toolchain. `task vendor:htmx` vendors htmx the same way. `task vendor:webauthn` vendors the SimpleWebAuthn browser bundle the same way. `task vendor:fonts` vendors IBM Plex Mono the same way. The stylesheet names each font by its file name. htmx and SimpleWebAuthn are the only third-party JavaScript. The first-party scripts are `passkeys.js` and `feed.js` in `internal/web/assets/static`. `passkeys.js` runs the browser's part of each passkey form. `feed.js` shows the state of the page's live stream in the live bar and connects a lost stream again. Neither holds text the user reads. Every page except the passkey forms works without script. Generated templ code is left out of the coverage gate. Render tests cover the components instead. Tailwind scans every `.templ` and `.go` file under `internal/web/ui`. It reads comments too. A utility name such as "block" in a comment adds a rule to the stylesheet.

## Test tiers

Keep a test in the lowest tier that can prove the thing.

- **Unit (white-box):** `package foo` in `<file>_test.go` beside the code. Tests use testify. They call `t.Parallel()` unless they touch package globals or use `t.Setenv`. Most tests live here.
- **Integration (black-box):** `package foo_test` in `<package>_integration_test.go`. It has no build tag. It therefore runs in `go test ./...`. It exercises a package's exported surface against real collaborators. It never contacts real hardware or an external service.
- **Fuzz:** `<package>_fuzz_test.go` with regression seeds under `testdata/fuzz/`. Every decoder of bytes from the network gets one.
- **E2E:** `//go:build e2e` under `testing/e2e/<area>/`. Not in `go test ./...`. Needs Docker. It runs ipmitool against the fake BMC in `internal/ipmi/fakebmc`. ipmitool is an independent IPMI implementation. The lanplus client and the fake BMC share `internal/ipmi/rmcpplus`. They therefore cannot catch a mistake they share.

`testing/dev` holds the development stack `task dev:up` runs. That is gpsu beside Alloy, Loki, Prometheus, and Grafana in Docker. It holds no tests.

Anything driven by time uses `testing/synctest`. A cleanup that needs a context uses `context.WithoutCancel(t.Context())`. `t.Context()` ends before cleanups run.

## Doc comments

Every package has a `doc.go`. Every declaration has a doc comment that opens with one short sentence starting with its name and a verb. A test's reads `TestFoo covers <the scenario>.` Functions then list `Parameters:` and `Returns:` sections. They omit a section with nothing in it. Comments describe what the code does now and why. They never describe its history. They cite specifications by name, version, section, and table. They never mention other projects or their files. A test that runs another tool may name the tool it runs. Every `//nolint` names the linter and gives a reason.

Write short sentences that each say one thing. Never chain three or more items or clauses with commas. Split them into separate sentences or use a list or table. Use no em dashes. Use no semicolons joining clauses. This applies to comments, Markdown, help text, and page text. Page text also follows [UI text](#ui-text).

## Visual style

The web UI looks like an instrument. Keep it that way rather than drifting toward a generic dashboard.

- The frame is monochrome. Color marks only data series, status that needs attention, and the iDRAC handoff.
- Every corner is square. Nothing has a shadow. The stylesheet clears both namespaces, so `rounded-*` and `shadow-*` build nothing.
- IBM Plex Mono is the only typeface. Labels, buttons, tabs, and table headings read in capitals through CSS. The source text stays in sentence case. Sentences, hostnames, and usernames keep their case.
- Build with the shared utilities in `internal/web/ui/styles/app.css`. `frame` is a panel with its corner mark. `panel-title` numbers a panel's title. `page-title` is a page's title. The buttons are `btn`, `btn-primary`, `btn-critical`, and `btn-danger`. Only a dialog's confirmation uses `btn-danger`.
- Badges come from `ui.BadgeClass`. A badge is an outline. A dialog's title is a sentence and takes no number.
- Charts hatch a ramp in the fan color and the iDRAC's time in the warning color, leaning opposite ways. A handoff temperature is a dashed line in the critical color. Fan speed is always dashed. Each line is named at its right end, or below the plot where a narrow chart has too little room. Chart text keeps its size at every width. Only the lines stretch.

## UI text

Text in the web UI follows common interface patterns. The sentence rules above still hold. They never call for clipped fragments.

- A label is a short noun phrase in sentence case with no period, such as "Minimum fan speed".
- Helper text is one plain sentence under its field. It says what the setting does or what happens. It stays visible.
- A placeholder holds an example value or nothing. It never holds an instruction, a default, or a status.
- A tooltip holds optional background. Anything needed to finish the task is on the page. A tooltip never repeats its label or explains how gpsu works inside.
- Status is a label and a value or a badge such as "Current: Disabled". It uses the same words as the control that sets it. Status is never a sentence about a device.
- An error says what did not happen and how to fix it. It never shows a package prefix, a Go value, or a raw error chain.
- A notification's message names its server and makes sense without its title. Some services show no title. It says what happened, what the fans do now, and what to check. It never says a command worked before the iDRAC took it.
- A success notice reads "<Thing> <past participle>." such as "Server saved." A second sentence names a consequence the user must know.
- Edit forms save with "Save changes". Create forms use "Add <thing>". The curve editor uses "Save revision".
- Page text may use contractions such as "doesn't". A middle dot separates metadata such as "3 servers · 2 running". It never joins clauses.

Use one word for each concept:

| Concept | Write | Never write |
|---|---|---|
| A setting's state | Enabled, Disabled | On, Off, offered |
| A choice that leaves the iDRAC as it is | Don't change | Leave alone, unchanged |
| The iDRAC running the fans | iDRAC auto | the iDRAC has the fans |
| Giving the fans to the iDRAC | Hand off to iDRAC, handoff | hand-off, handback, hand to iDRAC |
| What runs a server's fans in gpsu | fan control | controller, control loop |
| Fan control that sends fan commands | active mode, Active | Controls, controlling |
| Fan control that reads and records but sends no fan command | passive mode, Passive | observe, Observes, observe only |
| One read of a server | reading | tick |
| A password gpsu stores | encrypted with the seal key | sealed |
| The template's curve | template curve | configured curve |

## Docs

No Markdown file is hard-wrapped. Every paragraph and list item is one line. Code blocks, tables, and the centered HTML header keep their own lines.

`docs/` holds the documentation site. It is a Hugo site on the Hextra theme. It has its own `go.mod` that pins Hextra as a Hugo module. Never run `go mod tidy` there. It removes the theme. `task docs:tidy` updates `docs/go.sum` instead. Its stylesheet maps gpsu Light and gpsu Dark onto Hextra. Its logo is the web UI's `favicon.svg` mounted in place. Each top-level section is a navbar entry with its own sidebar. A section without a page of its own sets `layout: redirect` to send readers to its first page. Navbar entries and page titles use title case. Do not put research notes or ad-hoc documents there. Local reference material goes in the gitignored `References/`.

The site describes all of gpsu's behavior and settings. The README is a short landing page that links to it. Never add behavior or settings detail to the README. A change to behavior or settings updates the matching page.

Pages are built to scan, never to read as prose. `docs/content/configuration/servers.md` is the model.

- Open with one or two sentences. Then use headings.
- Put settings, values, commands, and comparisons in tables.
- Put procedures in Hextra's `{{% steps %}}` shortcode.
- Put caveats in GitHub-style alerts such as `> [!WARNING]`.
- Put rules and edge cases in short bullet lists.
- Keep a paragraph to three sentences at most.

The site is versioned in mike's layout on the `cf-pages` branch. Cloudflare Pages serves that branch as it is. Each version has its own directory, such as `nightly/` or `v1.2.3/`, beside a `versions.json` of `{version, title, aliases}` entries. The newest release holds the `latest` alias and is built a second time into `latest/`. Never merge `cf-pages` into `main` or commit source files to it.

- `.github/actions/build-versioned-docs` builds a checkout as one version into a worktree of `cf-pages`. `.github/actions/publish-versioned-docs` commits it and pushes it. Keep both free of gpsu specifics. Pass those as inputs.
- A push to `main` publishes `nightly`. A release publishes its tag as its own version once the release builds. Each version is built once, from its own tag. Later layout changes never reach a published version.
- `params.versioning.version` names the version a build is published as. It is empty by default, which hides the navbar's version selector. The build sets it through `HUGO_PARAMS_VERSIONING_VERSION`.
- `layouts/_partials/navbar-title.html` copies Hextra's partial and adds the selector. The selector reuses Hextra's language-switcher classes, so the theme's `lang.js` drives the menu. Recheck both after a Hextra upgrade.
- `layouts/_partials/toc.html` sets each page's edit link and renders Hextra's own partial. `hugo.yaml` mounts that one as `hextra/toc.html`. Hextra builds the link from metadata that Hugo 0.173.0 and later keep from templates. Delete the partial and its mount once a Hextra release stops reading it.
- Each version is served under its own path, so no URL may point at the host root. Hextra's link hook resolves a Markdown link that starts with `/`. A shortcode's `link`, raw HTML, and templates are not resolved. Give them relative paths, and use `relURL` without a leading slash.
- The `index.html` and `404.html` at the root of `cf-pages` live only on that branch. They read `versions.json` and open the newest release, or `nightly` before the first release. Each version serves its own 404 page for its missing pages.

`CONTRIBUTING.md` is the contributor guide for people. A change to the workflow it describes updates it too. That covers the tasks, the tools, the test tiers, and the development stack. `TestDocsNameEveryKey` and `TestDocsNameEveryVariable` in `internal/settings/config` fail when a server setting's key or a `GPSU_` variable appears on no page.

## CI and releases

The workflows in `.github/workflows` run the commands themselves. They never call Task, which is for local use. A change to a task's commands updates the workflow that runs them too.

- `test.yaml` repeats the Tailwind pin and the 80 % coverage threshold from `Taskfile.yml`. Change both together.
- `lint-go.yaml` pins golangci-lint and betteralign. The lint config enables every linter, so an unpinned release could add findings. Renovate raises both pins, the Hugo version in `docs.yaml`, and every action's commit SHA. Its config is `.github/renovate.json`.
- `docs.yaml` fails a pull request when `hugo mod tidy` changes `docs/go.mod` or `docs/go.sum`. Renovate runs `go get`, which leaves out the theme's own checksum. Its Hextra pull request therefore fails until someone runs `task docs:tidy` on the branch and commits the result.
- `release-stable.yaml` runs on a `vX.Y.Z` tag. It runs `test.yaml`, then `build.yaml` with `build/goreleaser/stable.yaml`, then `docs.yaml` for the tag. `release-nightly.yaml` publishes the `nightly` image each day the code changed.
- `build.yaml` reads the Docker Hub credentials from the `Release` environment. It signs keylessly with cosign through the workflow's OIDC token.

## Dependencies

Prefer the standard library and small code written here over a dependency that does not fit. Before adding a module, review its whole module graph (`go mod graph`, `go mod why -m`) for who maintains each module. gpsu has no IPMI library dependency. The IPMI client is written here from the specifications.

## Layout

- `internal/cmd/<name>` holds only a command definition. That is its cobra command and its flags. The flags are bound through `internal/settings/flags`. It makes one call to an injected use case and one call that writes the result. Domain logic, interfaces, settings resolution, and output formatting all live elsewhere.
- `internal/settings/config` holds settings with their environment variables and defaults. It also validates them. `internal/settings/flags` binds flags and applies them over `config`. Every invalid value wraps `config.ErrInvalidSetting`.
- Domain packages such as `internal/probe` and `internal/ipmi/...` hold the use cases and their types. They also hold the interfaces the use cases are injected through such as `probe.Prober`. How a result renders and writes lives with its use case. Domain packages never import `internal/cmd`.
- Two packages never share a name that differs only by a plural or a suffix such as `curve` and `curves`. Name each for what it holds. `internal/curve` holds the curve type. `internal/revisions` keeps which curve each server runs and its history.
- A command package shares its name with the domain package it calls. `internal/cmd/version` and `internal/version` are one such pair. A file that needs both aliases the command package as `<name>Cmd` such as `versionCmd`. The golangci-lint importas rule enforces the alias.
- `internal/web` composes the HTTP server. It sets up the middleware and error handling and mounts the packages below. It holds no route handlers of its own.
  - `internal/web/authn` keeps browser sessions and CSRF tokens. It signs users in and out through the identity provider. It authenticates each request by session or bearer token.
  - `internal/web/authz` carries the request's caller. It also holds the guards that check roles, capabilities, and tokens. It imports nothing else from `internal/web`.
  - `internal/web/browser` tells what a browser expects from a request. It says whether htmx made the request and whether the answer becomes a page. It finds the page a request came from and keeps a path on this site. It owns htmx's request and response headers. `browser.ShowNotice` draws every notice page, such as an error's or the signed-out page. A `browser.Error` carries a refused request's words twice: a message for scripts and a page for browsers. The server's error handler shows that page, or one chosen by the status code. It imports nothing else from `internal/web` except `ui/layout`.
  - `internal/web/ceremony` keeps a passkey ceremony's session between its start and the browser's answer. `authn` and the My account page use it.
  - `internal/web/live` keeps each server's latest sample for the API and the pages. It feeds the event stream and derives who controls each server's fans.
  - `internal/web/rest` serves the JSON API under `/api/v1`. It holds the interfaces it consumes.
  - `internal/web/pages` wires the pages together and mounts their routes. Each page has its own subpackage that mirrors its `ui` package. A page package holds its handlers and the interfaces it consumes. `frame` builds the shell every page shares and says who controls each server's fans. It lists every server, running or stopped, and decides how urgently each needs attention. The Servers page's **Needs attention** tab and the tab's icon both use that decision. So do the sidebar's marks. `widgets` turns dashboard widgets into views for the Overview and a server's history. `credentials` turns logins and API tokens into table rows for My account and the user pages. `fleet` serves the Servers page. `stream` serves the live updates. `pagetest` serves a page in tests.
  - `internal/web/assets` embeds the static files and serves them under content-hashed names. It gzips each file once and serves that form to a request that accepts it. It points each url() in a stylesheet at the hashed name of the file it names. It also serves each theme's stylesheet under a link that names its version.
  - `internal/web/ui` holds the components several pages share. Each page has its own subpackage. `layout` draws the frame around every page. The request's context carries the theme stylesheets it links. `overview` draws the Overview. `fleet` draws the Servers page. `server` draws a server's page. `account` draws My account. `users` draws the admin's Users pages. `audit` draws the Audit log. `status` draws the Status page. `settings` draws the Settings pages. `chart` draws SVG charts. `uitest` renders components in tests. None of them reads a service. A file whose locals share a page package's name aliases it as `<name>UI` such as `serverUI`. A test that needs another package's mocks beside its own aliases them as `<name>Mocks`.
- `internal/client` calls a running gpsu's JSON API for the command-line commands. Each command's use case lives in `internal/client/<name>` such as `internal/client/status`. How its result renders lives there too. A file that also needs a server-side package of the same name aliases the client package as `<name>Client`. `internal/client/credentials` keeps the command line's sign-in and refreshes its tokens.
- `tools/docgen` writes the CLI reference from `cmd.DocRoot`. It is part of the main module. Its templates are embedded.
- `internal/diagnosis` says in plain words why a request to an iDRAC or a backup failed and what to check. Notifications, the server test, and an edited or removed server use the same sentences for an iDRAC. Notifications and the Backups page do for a backup.
- `internal/refusal` carries why a request was refused in words its user can act on. A domain package refuses with `refusal.Newf` and its own sentinel. Several refusals are joined with `errors.Join`. Each then reads as its own sentence. A package that passes a refusal on wraps it with `%w`. The pages and the API read the reason with `refusal.Reason` or `refusal.Sentence`. They never take apart an error's text.
- `internal/util` holds small generic helpers that belong to no domain such as `ParsePositiveDuration`.
- `internal/notify` turns control ticks into events and sends them through shoutrrr. `notify.Watch` is a `control.Recorder`. It only queues. It therefore never slows a tick.
- `internal/fleet` runs a controller for each server while gpsu runs. Servers join, change, and leave without a restart. A server that leaves hands its fans back first. The fleet retries a handoff that failed until the iDRAC takes the fans, another iDRAC answers at its address, or a command of a server in active mode reaches it. What holds per-server state observes the fleet. Everything else looks servers up through it when it needs them.
- `internal/inventory` keeps the servers in the database. It is the only source of servers. Admins add, change, and remove them. Each change reaches the fleet at once. Its list reads the servers it kept since the last change, not the database. A server's password is sealed in the database or named in Vault. One in Vault is read again at each login. One in the database stays with the login it was made for. A change restarts the server with a new login.
- `internal/owner` makes sure one admin owns gpsu. It makes the only eligible admin the owner at startup. Otherwise it logs a one-time setup code that sets up the owner's account.
- `internal/provider` keeps the identity provider in the database. That covers its OpenID Connect clients and the groups mapped to each role. Each change reaches sign-in at once through `auth.Live`. A new issuer or a removed provider signs out the provider's users.
- `internal/signin` keeps the limits on signing in. It decides when a browser login ends and how long a username waits after failed sign-ins. `users` and `accounts` apply them. The web server's session timeouts are only the highest values an admin may set.
- `internal/totp` makes and checks TOTP codes to RFC 6238 on the standard library.
- `internal/factors` keeps the second factors of local accounts. That is an authenticator app, passkeys, and one-time recovery codes. The app's secret and each passkey's credential are encrypted with the seal key. It runs the passkeys' WebAuthn ceremonies through go-webauthn.
- `internal/password` hashes and verifies passwords with Argon2id. It also reads a secret typed at a terminal or piped in.
- `internal/accounts` signs users in to local accounts with a password. It needs no identity provider. It decides when a sign-in needs a second factor and checks its code. It slows usernames that keep failing passwords or codes.
- `internal/color` holds sRGB colors. It measures WCAG 2.2 contrast. It mixes colors and changes their lightness in OKLab.
- `internal/linalg` holds the small dense linear algebra the thermal model fits with. Its vector kernels are plain loops. A vector backend can replace them without changing their callers.
- `internal/forecast` finds load that starts at the same time each day in a week of a server's power readings. Its service refreshes each anticipating server's forecast every hour and hands it to the controller. It imports neither `control` nor `store`. `internal/serve` adapts the store to its power history.
- `internal/theme` derives each theme's tokens from its palette and raises colors that fall short of contrast. It holds the bundled themes under `bundled/` and reads theme files from other apps. Its service keeps the themes admins add and the site's defaults. `app.css` holds gpsu Light and gpsu Dark as fallbacks in a cascade layer. A test keeps them equal to `bundled/gpsu-light.json` and `bundled/gpsu-dark.json`. A new bundled theme also needs its credit in `THIRD_PARTY_NOTICES.md`.
- `internal/seal` encrypts secrets gpsu keeps in its database such as server passwords. It uses the key `GPSU_SEAL_KEY_FILE` or `GPSU_SEAL_KEY_VAULT` names.
- `internal/vault` reads secrets from HashiCorp Vault or OpenBao. It is a small client written here on the standard library. It uses no Vault module.
- `internal/app` only wires dependencies and maps errors to exit codes. It also adapts zerolog to the domain packages' `Logger` interfaces. It holds no use-case logic. No other package imports zerolog. A secret reaches a log only as a `secret.Secret`. That type redacts itself in every format.

## Domain

- **Safety first.** A failure to read sensors hands fan control back to the iDRAC (Dell auto mode). One exception covers an iDRAC that reports its CPU temperatures unavailable for a moment. For up to 15 s without CPU readings the last speed holds. That needs the last control temperature at least 10 °C below its limit, and the inlet and exhaust within theirs. A temperature past a configured limit runs the fans at the configured maximum first. It goes to the iDRAC only when it keeps rising there and that maximum is below 100 %. The iDRAC's own algorithm can run the fans slower than that maximum. Shutdown stops the control loop first. It then restores auto mode and closes the session last.
- **A failed handoff is never forgotten.** gpsu retries it after one reading interval. Each later wait is twice as long, up to a minute. With a reading interval over a minute, every wait is one interval. The handoff stays due until the iDRAC takes the fans or a command of a server in active mode reaches it. It is lost when an iDRAC with another system GUID answers at the address. gpsu then sends a critical notification. It sends the same one when another iDRAC takes over the address of a server in active mode while the first one still holds gpsu's speed. The handoff is the only fan command it sends for a server in passive mode. The database keeps it over a restart. One for a removed server or an earlier iDRAC address ends when gpsu stops, because gpsu then has no login for it.
- **Hard limits come from each server's settings only.** Admins set them. Learning never changes them. Neither does a curve or an override. They are the minimum and maximum speed, the slew limit, and the handoff temperatures.
- **A completion code other than 0x00 is an error.** It is never a silent success.
- **Tests never send fan commands to real hardware.** They use the in-process fake BMC.
- **A failed login closes what it opened.** Once RAKP Message 4 is verified, the BMC holds a session. An iDRAC has only a few sessions. Every error path after that point sends Close Session.
- **Logs never carry handshake material.** Log IPMI exchanges by network function, command, completion code, length, and timing only. Never log a password, a key, a RAKP code, a random, or a raw packet. A RAKP Message 2 code lets anyone who reads the log guess the password offline (CVE-2013-4786).
- **The setup code is the one secret gpsu logs.** It sets up the first owner from the sign-in page. It works only until setup is done. Each start replaces it. gpsu keeps only its hash.
- **A refused login waits before the next.** An iDRAC can block an address after a few failed logins. The lanplus client backs off after each refusal and never retries a refused login on every tick. It resolves the password again at each login. One rotated in Vault therefore needs no restart. It keeps the last password the BMC accepted and falls back to it. It also keeps the address where it last logged in and falls back to it when the BMC's name does not resolve. Manual fan mode outlives a session. gpsu must therefore always be able to log in again to hand control back.
