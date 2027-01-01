# Contributing to gpsu

Thank you for helping with gpsu. This guide explains how to report a problem. It also covers setting up a development environment and preparing a change for review.

gpsu controls the fans of running servers. A bug can let a server overheat. The [safety rules](#safety-rules) apply to every change, including small ones.

## Reporting a problem

Open an issue on [GitHub](https://github.com/nicholas-fedor/gpsu/issues). A useful report includes:

- The output of `gpsu version`.
- The server model with its iDRAC generation and firmware version.
- What you expected and what happened instead.
- A debug log from around the time of the problem. Set `GPSU_LOG_LEVEL=debug` to get one.

gpsu never logs passwords or keys. Its logs do name your hosts and users. Review a log before you share it.

Reports from untested hardware are welcome too. Include the output of `gpsu probe` for that server.

### Security issues

Don't report a vulnerability in a public issue. The [security policy](SECURITY.md) explains how to report one privately.

## Before you start a change

Open an issue before a large change, a new dependency, or a change to how gpsu talks to an iDRAC. Agreeing on the approach first saves rework on both sides. A typo fix or a small bug fix can go straight to a pull request.

## Setting up

### Prerequisites

| Tool | Needed for |
| --- | --- |
| [Go](https://go.dev/dl/) 1.27.3 or later | Building and testing |
| [Task](https://taskfile.dev/installation/) 3.x | Running the tasks |
| [golangci-lint](https://golangci-lint.run/welcome/install/) v2 | Linting and formatting |
| [betteralign](https://github.com/dkorunic/betteralign) | Struct alignment |
| [govulncheck](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck) | Vulnerability checks |
| [mockery](https://vektra.github.io/mockery/) v3 | Regenerating mocks after an interface changes |
| [Docker](https://docs.docker.com/get-started/get-docker/) | End-to-end tests and the development stack |
| [Hugo](https://gohugo.io/installation/) extended 0.146.0 or later | Previewing the documentation site and updating its theme |
| OpenSSL | Creating the development stack's seal key |

You don't need Node. `task generate` downloads the pinned Tailwind CSS binary and checks its SHA-256. templ runs as a Go tool from `go.mod`.

### First build

```bash
git clone https://github.com/nicholas-fedor/gpsu.git
cd gpsu
task check
```

`task check` runs the checks that every change must pass. A fresh clone passes it. If yours fails, compare your tool versions with the table above.

## Making a change

### Workflow

1. Make your change.
2. Run `task check` before every commit. It also regenerates the templ components and the stylesheet.
3. Commit the generated files along with your change.

`task check` runs these tasks in order:

| Task | What it does |
| --- | --- |
| `task generate` | Generates the templ components and builds the stylesheet |
| `task fmt` | Formats the code and aligns struct fields |
| `task vet` | Runs `go vet` |
| `task modernize` | Fails when `go fix` would change the code |
| `task test` | Runs every test with the race detector and requires at least 80 % coverage |
| `task test:386` | Runs every test as a 32-bit build on an amd64 host |
| `task lint` | Runs golangci-lint and the struct alignment check |
| `task vuln` | Reports known vulnerabilities in the dependency graph |

`task modernize FIX=true` applies the `go fix` changes. Run `task` alone to list every task.

### Where code goes

`main.go` is the entry point. All other application code lives under `internal/`.

| Path | Holds |
| --- | --- |
| `internal/cmd` | Command definitions only |
| `internal/app` | The composition root that wires dependencies together |
| `internal/ipmi` | The IPMI 2.0 client, written here from the specifications |
| `internal/web` | The HTTP server with the JSON API, the pages, and their components |
| `internal/settings` | Settings with their defaults, environment variables, and validation |
| Other `internal/` packages | One domain each, such as `fleet` or `notify` |
| `docs/` | The documentation site |
| `testing/` | The end-to-end tests and the development stack |

A command binds its flags, calls one use case, and writes the result. Domain logic and the interfaces it depends on live in a domain package.

[The layout section of AGENTS.md](AGENTS.md#layout) describes every package and its naming rules.

### Safety rules

gpsu must never leave a server's fans without safe control. These rules take priority over every other goal:

- **When in doubt, gpsu hands off to the iDRAC.** A failed reading hands off the fans. So does shutdown.
- **Hard limits come from a server's settings only.** Learning, curves, and overrides never move them.
- **A nonzero IPMI completion code is always an error.**
- **Tests never touch real hardware.** They use the in-process fake BMC in `internal/ipmi/fakebmc`.
- **A failed login closes what it opened.** An iDRAC allows only a few open sessions.
- **Logs never carry secrets.** For an IPMI exchange, log only its command, completion code, length, and timing. Never log a password, a key, or a raw packet.
- **gpsu waits after a refused login.** An iDRAC can block an address after a few failed logins.

### Dependencies

gpsu prefers the standard library and a little code of its own over a new module. It has no IPMI library dependency.

Propose a new module in an issue first. Say who maintains it and which modules it pulls in. `go mod graph` and `go mod why -m` show them.

The web UI's only third-party scripts are htmx and the SimpleWebAuthn browser bundle. Its only font is IBM Plex Mono. `task vendor:htmx`, `task vendor:webauthn`, and `task vendor:fonts` fetch them from pinned releases and check their SHA-256. Every page except the passkey forms works without script.

## Tests

Put each test in the lowest tier that can prove the behavior.

| Tier | Where | Run by |
| --- | --- | --- |
| Unit | `<file>_test.go` beside the code, in the same package | `task test` |
| Integration | `<package>_integration_test.go`, in the `<package>_test` package | `task test` |
| Fuzz | `<package>_fuzz_test.go`, with regression seeds under `testdata/fuzz/` | `task fuzz` |
| End-to-end | `testing/e2e/<area>/`, behind the `e2e` build tag | `task test:e2e` |

- Use [testify](https://github.com/stretchr/testify). Call `t.Parallel()` unless the test touches package globals or uses `t.Setenv`.
- Test time-driven code with `testing/synctest`.
- Give every decoder of bytes from the network a fuzz target. `task fuzz` runs each one for 30 seconds. `task fuzz FUZZTIME=5m` runs them longer.
- The end-to-end tests run ipmitool against the fake BMC. ipmitool is an independent IPMI implementation. It catches mistakes the client and the fake BMC would share.
- The end-to-end tests also test the database against PostgreSQL and the Vault client against Vault and OpenBao. They need Docker.

`go test ./internal/cmd` runs one package's tests. Add `-run TestNewRoot` to run a single test.

## Generated files

Never edit a generated file by hand. Change its source and run the task the table names. Then commit what it writes.

| Generated file | Source | Task |
| --- | --- | --- |
| `internal/web/ui/**/*_templ.go` | The `.templ` files beside them | `task generate` |
| `internal/web/assets/static/app.css` | `internal/web/ui/styles/app.css` | `task generate` |
| `**/mocks/*.go` | The interfaces they mock | `task mocks` |
| `docs/content/usage/cli-reference/` | The command tree and its help text | `task docs` |

Generated code is committed. A release builds the tagged module from the Go module proxy, which serves only committed files. A fresh clone also builds with plain `go build`. CI regenerates the templ components and the stylesheet and fails when the result differs from the committed files. `TestReferenceIsCurrent` fails when a command's help text changes and `task docs` hasn't run.

Tailwind scans every `.templ` and `.go` file under `internal/web/ui`. It reads comments too. A utility class name such as "block" in a comment adds a rule to the stylesheet.

## Code style

`task fmt` handles formatting. This section covers comments and prose.

### Doc comments

- Every package has a `doc.go`.
- Every declaration has a doc comment. It opens with one short sentence that starts with the name and a verb.
- A function's comment then lists `Parameters:` and `Returns:`. It omits an empty section.
- A test's comment reads `TestFoo covers <the scenario>.`
- Protocol code cites the specification by name, version, section, and table.
- Every `//nolint` names the linter and gives the reason.

```go
// Value converts a reading of this sensor to its units.
//
// Parameters:
//   - reading: the sensor's reading.
//
// Returns:
//   - float64: the value in [FullSensor.Unit].
//   - bool: false when the reading is not valid or cannot be converted.
func (s FullSensor) Value(reading Reading) (float64, bool) {
```

Comments describe what the code does now and why. History belongs in commit messages.

### Writing

These rules apply to comments, documentation, help text, and the web UI:

- Write short sentences that each say one thing.
- Don't chain three or more clauses with commas. Split them or use a list.
- Don't use em dashes. Don't join clauses with semicolons.

Text in the web UI also follows common interface patterns. For example, labels are short noun phrases in sentence case. [The UI text section of AGENTS.md](AGENTS.md#ui-text) lists every pattern and the one word the UI uses for each concept.

## Documentation

The documentation site lives in `docs/`. It's a [Hugo](https://gohugo.io/) site with the [Hextra](https://imfing.github.io/hextra/) theme. Preview it with live reload at `http://localhost:1313`:

```bash
task docs:serve
```

The published site keeps one copy of the docs for each release, beside `nightly` for `main`. A version selector beside the title switches between them. The local preview has no selector. To see it, assemble the published site with your checkout as `nightly` and open `http://localhost:1314`:

```bash
task docs:preview:build
task docs:preview:serve
```

When you update the theme, run `task docs:tidy` and commit the result. The docs workflow fails when `docs/go.sum` doesn't match the theme's version. Never run `go mod tidy` in `docs/`. It removes the theme.

When you change behavior or settings, update the matching page in the same pull request. Tests fail when a server setting's key or a `GPSU_` environment variable isn't documented on any page.

Follow these rules for documentation:

- Keep the README to an introduction and links. Details belong on the site.
- Never hard-wrap Markdown. Each paragraph and each list item is one line.
- Use title case for navbar entries and page titles.
- Build pages to scan. Use tables, steps, alerts, and short lists instead of long paragraphs.
- Give a shortcode's `link` a relative path such as `link="installation/"`. Each version is served under its own path, such as `/v1.2.3/`. A Markdown link may start with `/`, because the theme resolves it to the page.

## Running gpsu locally

The development stack runs gpsu in Docker in passive mode. Grafana, Prometheus, Loki, and Alloy run beside it.

Alloy ships gpsu's logs to Loki. Prometheus scrapes its metrics. Grafana shows both.

Set it up once:

```bash
mkdir -p testing/dev/secrets
openssl rand -base64 48 > testing/dev/secrets/seal-key
```

Git ignores the secrets and the stack's data. `testing/dev/compose.yaml` sets gpsu's startup settings. On the first start, gpsu logs a setup code. Open the web UI and enter it to set up the owner's account.

Then start it:

```bash
task dev:up
```

The stack publishes every port on the loopback address only:

| Service | Address |
| --- | --- |
| gpsu's web UI and API | `http://127.0.0.1:8080` |
| gpsu's metrics | `http://127.0.0.1:9465/metrics` |
| gpsu's profiler | `http://127.0.0.1:6060/debug/pprof/` |
| Grafana | `http://127.0.0.1:3000` |
| Prometheus | `http://127.0.0.1:9090` |

Open the web UI at `127.0.0.1`, not `localhost`. A form sent from `localhost` fails the CSRF check.

`task dev:logs` follows gpsu's logs. `task dev:down` stops the stack and keeps its data.

The stack starts with no servers. To watch a real server in passive mode, sign in as the owner and create an API token on **My account**. Then add the server from a terminal:

```bash
export GPSU_SERVER=http://127.0.0.1:8080 GPSU_TOKEN=gpsu_...
go run . server add r730xd \
  --host idrac.example --username gpsu \
  --template balanced --privilege user --passive
```

The stack sends no fan commands. `--passive` also saves passive mode in the server's own settings. The iDRAC keeps running the server's fans.

## Commits and pull requests

### Commit messages

gpsu uses [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/). [git-cliff](https://git-cliff.org/) builds the changelog from commit messages. A clear message therefore becomes a clear release note.

```text
fix(lanplus): close the session when RAKP Message 4 fails to verify

- Send Close Session on every error after RAKP Message 4
- Cover the failed verification against the fake BMC
```

- The type is one of `feat`, `fix`, `perf`, `refactor`, `style`, `docs`, `test`, `build`, `ci`, `chore`, or `revert`.
- The optional scope names the area of the change. `lanplus` and `web` are examples.
- The subject is imperative and lowercase with no trailing period.
- The body is a short list of the changes. It leaves out what the diff already shows.

### Pull requests

Keep each pull request to one change. Before you open it, check that:

- `task check` passes.
- New behavior has tests in the lowest tier that proves it.
- Generated files are regenerated and committed.
- The documentation site describes any change to behavior or settings.

In the description, say what problem the change solves and how. Link the issue it closes.

### Continuous integration

GitHub Actions runs these workflows on each pull request that touches their files, and again on `main`:

| Workflow | What it checks |
| --- | --- |
| Run Tests | Generated files, every test tier, and the 80 % coverage gate. The tests also run as a 32-bit build and on macOS and Windows. Coverage goes to [Codecov](https://codecov.io/gh/nicholas-fedor/gpsu). |
| Lint Go | golangci-lint, the struct alignment check, `go vet`, and `go fix` |
| Run Security Checks | gosec and govulncheck, reported to code scanning |
| Lint GitHub Actions Workflows | actionlint |
| Build and Publish Docs | The theme's checksums in `docs/go.sum` and the site's build |

The workflows run the same commands as `task check`, without Task. `task check` leaves out the end-to-end tests, the workflow lint, and the documentation site. [Renovate](https://docs.renovatebot.com/) opens a pull request for each dependency update.

## Releases

gpsu follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html). A maintainer tags each release on `main` with one of these tasks:

```bash
task tag:bump-patch # v1.2.3 to v1.2.4
task tag:bump-minor # v1.2.3 to v1.3.0
task tag:bump-major # v1.2.3 to v2.0.0
```

The task fetches origin first. It refuses unless HEAD is a clean `main` that matches `origin/main` and has no release tag. It asks for confirmation. Then it pushes a signed annotated `vX.Y.Z` tag. The first release counts up from `v0.0.0`, so `task tag:bump-minor` tags `v0.1.0`.

The tag starts the Release Production workflow:

1. It runs the tests.
2. GoReleaser publishes the archives, checksums, SBOMs, and images. The images and the checksums are signed with cosign, and the archives get a build provenance attestation.
3. The tag's documentation is published as its own version and becomes `latest`.

The Release Nightly workflow publishes the `nightly` image of `main` each day that the code changed. It makes no GitHub release.

`task release:snapshot` builds every target locally without publishing or signing anything. `task release:check` validates the GoReleaser configs. `task release` and `task release:nightly` publish the same way from a workstation. Use them only when the workflows can't run.

## License

gpsu is licensed under the [GNU Affero General Public License v3.0 or later](LICENSE.md). Contributions are accepted under the same license.
