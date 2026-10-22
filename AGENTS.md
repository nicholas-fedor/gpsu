# gpsu

Fan control for Dell PowerEdge servers over IPMI. Go 1.27, Cobra, its own IPMI 2.0 client. App code lives under `internal/` (no `pkg/`). Composition root: `internal/app`. CLI: `internal/cmd`. Entrypoint: `main.go`.

## Commands

Taskfile, not Make. golangci config: `build/golangci-lint/golangci-lint.yaml`.

```bash
task check          # generate, fmt, vet, modernize, test, lint, vuln: run before every commit
task generate       # templ components, then the Tailwind stylesheet
task build          # static binary in bin/gpsu
task test           # -race over every package, then the 80% coverage gate
task test:e2e       # ipmitool in Docker against the fake BMC
task lint           # golangci-lint run, then the betteralign check
task fmt            # golangci-lint fmt, then betteralign -apply
task modernize      # fails when go fix would change code, and FIX=true applies it
task fuzz           # every Fuzz target for 30s, or FUZZTIME
task mocks          # regenerate mockery mocks
task vendor:htmx    # vendor htmx and its SSE extension from the pinned release
task changelog      # regenerate CHANGELOG.md with git-cliff
```

Single package: `go test ./internal/cmd -run TestNewRoot`.

## Generated code

Never edit mockery output. Regenerate it with `task mocks` and commit everything it writes.

The web UI lives in `internal/web/ui`. Never edit the `*_templ.go` files or `internal/web/assets/static/app.css`: edit the `.templ` files and `internal/web/ui/styles/app.css`, run `task generate`, and commit what it writes, so `go build` works from a clean clone. Tailwind runs as its standalone binary, pinned by version and SHA-256 in the Taskfile, so there is no Node toolchain. htmx is vendored the same way by `task vendor:htmx` and is the only JavaScript. Generated templ code is left out of the coverage gate, and render tests cover the components.

## Test tiers

Keep a test in the lowest tier that can prove the thing.

- **Unit (white-box):** `package foo`, `<file>_test.go`, beside the code. testify, `t.Parallel()` unless the test touches package globals or uses `t.Setenv`. Most tests live here.
- **Integration (black-box):** `package foo_test`, `<package>_integration_test.go`. No build tag, so it runs in `go test ./...`. Exercises a package's exported surface against real collaborators, and never contacts real hardware or an external service.
- **Fuzz:** `<package>_fuzz_test.go`, with regression seeds under `testdata/fuzz/`. Every decoder of bytes from the network gets one.
- **E2E:** `//go:build e2e` under `testing/e2e/<area>/`. Not in `go test ./...`. Needs Docker. It runs ipmitool, an independent IPMI implementation, against the fake BMC in `internal/ipmi/fakebmc`, because the lanplus client and the fake BMC share `internal/ipmi/rmcpplus` and cannot catch a mistake they share.

Anything driven by time uses `testing/synctest`.

## Doc comments

Every package has a `doc.go`. Every declaration has a doc comment that opens with one short sentence starting with its name and a verb. A test's reads `TestFoo covers <the scenario>.` Functions then list `Parameters:` and `Returns:` sections, omitting a section with nothing in it. Comments describe what the code does now and why, never its history. They cite specifications by name, version, section, and table, and never mention other projects or their files. A test that runs another tool may name the tool it runs. Every `//nolint` names the linter and gives a reason.

## Docs

No Markdown file is hard-wrapped. Every paragraph and list item is one line. Code blocks, tables, and the centered HTML header keep their own lines.

`docs/` is reserved for the documentation site. Do not put research notes or ad-hoc documents there. Local reference material goes in the gitignored `References/`.

## Dependencies

Prefer the standard library and small code written here over a dependency that does not fit. Before adding a module, review its whole module graph (`go mod graph`, `go mod why -m`) for who maintains each module. gpsu has no IPMI library dependency. The IPMI client is written here from the specifications.

## Layout

- `internal/cmd/<name>` holds only a command definition: its cobra command, its flags bound through `internal/settings/flags`, one call to an injected use case, and the call that writes the result. No domain logic, interfaces, settings resolution, or output formatting lives in `internal/cmd`.
- `internal/settings/config` holds settings, their environment variables and defaults, and their validation. `internal/settings/flags` binds flags and applies them over `config`. Every invalid value wraps `config.ErrInvalidSetting`.
- Domain packages, such as `internal/probe` and `internal/ipmi/...`, hold the use cases, the interfaces they are injected through (such as `probe.Prober`), their types, and how their results render and write. They never import `internal/cmd`.
- A command package shares its name with the domain package it calls, such as `internal/cmd/version` and `internal/version`. A file that needs both aliases the command package as `<name>Cmd`, such as `versionCmd`. The golangci-lint importas rule enforces the alias.
- `internal/web` composes the HTTP server: its middleware, error handling, and the packages it mounts. It holds no route handlers of its own.
  - `internal/web/authn` keeps browser sessions and CSRF tokens, signs users in and out through the identity provider, and authenticates each request by session or bearer token.
  - `internal/web/authz` carries the request's caller and the role, capability, and token guards. It imports nothing else from `internal/web`.
  - `internal/web/live` keeps each server's latest sample for the API, the event stream, and the pages, and derives who controls each server's fans.
  - `internal/web/rest` serves the JSON API under `/api/v1`, with the interfaces it consumes.
  - `internal/web/pages` builds each page's views from the domain services and renders them with `ui`, with the interfaces it consumes.
  - `internal/web/assets` embeds the static files and serves them under content-hashed names.
  - `internal/web/ui` holds the components several pages share. Each page has its own subpackage. `layout` draws the frame around every page. `overview` draws the Overview. `server` draws a server's page. `chart` draws SVG charts. `uitest` renders components in tests. None of them reads a service. A file whose locals share a page package's name aliases it as `<name>UI`, such as `serverUI`.
- `internal/util` holds small generic helpers that belong to no domain, such as `ParsePositiveDuration`.
- `internal/app` only wires dependencies, maps errors to exit codes, and adapts `log/slog` to the domain packages' `Logger` interfaces. It holds no use-case logic, and no other package touches `log/slog`.

## Domain

- **Safety first.** Any failure to read sensors, a stale reading, or a temperature past a configured limit hands fan control back to the iDRAC (Dell auto mode). Shutdown stops the control loop, then restores auto mode, then closes the session.
- **Hard limits come from configuration only.** Minimum and maximum speed, the slew limit, and the handoff temperatures are never changed by learning.
- **A completion code other than 0x00 is an error,** never a silent success.
- **Tests never send fan commands to real hardware.** They use the in-process fake BMC.
- **A failed login closes what it opened.** Once RAKP Message 4 is verified the BMC holds a session, and an iDRAC has only a few, so every error path after that sends Close Session.
