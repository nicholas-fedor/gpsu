<!-- markdownlint-disable MD024 -->
# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- **metrics:** Export anticipation's fan speed ramps by @nicholas-fedor in [#297](https://github.com/nicholas-fedor/gpsu/pull/297)
- **metrics:** Report how store maintenance goes by @nicholas-fedor in [#247](https://github.com/nicholas-fedor/gpsu/pull/247)

### Fixed

- **web:** Show missing readings as gaps in chart bands by @nicholas-fedor in [#293](https://github.com/nicholas-fedor/gpsu/pull/293)
- **web:** Keep charts readable at phone width by @nicholas-fedor in [#291](https://github.com/nicholas-fedor/gpsu/pull/291)
- **web:** Draw handoff temperatures and iDRAC time on charts by @nicholas-fedor in [#288](https://github.com/nicholas-fedor/gpsu/pull/288)
- **backup:** Name the entry that keeps a backup from being restored by @nicholas-fedor in [#285](https://github.com/nicholas-fedor/gpsu/pull/285)
- Use the same terms in the command line, web UI, and docs by @nicholas-fedor in [#283](https://github.com/nicholas-fedor/gpsu/pull/283)
- **control:** Keep asking for power readings after a failure by @nicholas-fedor in [#277](https://github.com/nicholas-fedor/gpsu/pull/277)
- **users:** Protect a new owner's account from earlier reset links by @nicholas-fedor in [#264](https://github.com/nicholas-fedor/gpsu/pull/264)
- Name the cause of failed handoffs and backups by @nicholas-fedor in [#257](https://github.com/nicholas-fedor/gpsu/pull/257)
- **inventory:** Name the cause of a failed server test by @nicholas-fedor in [#254](https://github.com/nicholas-fedor/gpsu/pull/254)
- **ipmi:** Wait before renewing a canceled sensor list reservation by @nicholas-fedor in [#245](https://github.com/nicholas-fedor/gpsu/pull/245)
- **control:** Hand off when any temperature keeps rising by @nicholas-fedor in [#243](https://github.com/nicholas-fedor/gpsu/pull/243)
- **backup:** Keep the owner when a backup is restored by @nicholas-fedor in [#241](https://github.com/nicholas-fedor/gpsu/pull/241)
- **web:** Show the real state of a page's live updates by @nicholas-fedor in [#238](https://github.com/nicholas-fedor/gpsu/pull/238)

### Performance

- **charts:** Read summaries for day charts by @nicholas-fedor in [#251](https://github.com/nicholas-fedor/gpsu/pull/251)
- **web:** Compress static files by @nicholas-fedor in [#249](https://github.com/nicholas-fedor/gpsu/pull/249)

### Changed

- **fleet:** Keep one record of the speeds left at each iDRAC by @nicholas-fedor in [#261](https://github.com/nicholas-fedor/gpsu/pull/261)

### Documentation

- **api:** Correct who can call each route and what it returns by @nicholas-fedor in [#279](https://github.com/nicholas-fedor/gpsu/pull/279)
- Correct when gpsu hands off after a missing reading by @nicholas-fedor in [#266](https://github.com/nicholas-fedor/gpsu/pull/266)

### Build

- **docs:** Pin the docs theme's checksum by @nicholas-fedor in [#273](https://github.com/nicholas-fedor/gpsu/pull/273)

### Continuous Integration

- **release:** Switch to install-cosign-action by @nicholas-fedor in [#295](https://github.com/nicholas-fedor/gpsu/pull/295)
- Detect generated files that were never committed by @nicholas-fedor in [#275](https://github.com/nicholas-fedor/gpsu/pull/275)

### Chores

- **deps:** Update peter-evans/create-pull-request action to v8.1.7 by @renovate[bot] in [#299](https://github.com/nicholas-fedor/gpsu/pull/299)
- **deps:** Update module github.com/rs/zerolog to v1.36.0 by @renovate[bot] in [#287](https://github.com/nicholas-fedor/gpsu/pull/287)
- **deps:** Update peter-evans/create-pull-request action to v8.1.6 by @renovate[bot] in [#281](https://github.com/nicholas-fedor/gpsu/pull/281)
- **deps:** Update module github.com/gofiber/schema to v1.11.6 by @renovate[bot] in [#268](https://github.com/nicholas-fedor/gpsu/pull/268)
- **deps:** Update dependency gohugoio/hugo to v0.174.0 by @renovate[bot] in [#269](https://github.com/nicholas-fedor/gpsu/pull/269)
- **deps:** Update module github.com/nicholas-fedor/mqtt-client/websocket to v0.2.0 by @renovate[bot] in [#259](https://github.com/nicholas-fedor/gpsu/pull/259)
- **deps:** Update module github.com/nicholas-fedor/mqtt-client to v0.3.0 by @renovate[bot] in [#258](https://github.com/nicholas-fedor/gpsu/pull/258)
- **deps:** Update module mellium.im/xmpp to v0.24.0 by @renovate[bot] in [#253](https://github.com/nicholas-fedor/gpsu/pull/253)
- **deps:** Update peter-evans/create-pull-request action to v8.1.5 by @renovate[bot] in [#236](https://github.com/nicholas-fedor/gpsu/pull/236)
- **deps:** Update module github.com/gofiber/schema to v1.11.5 by @renovate[bot] in [#235](https://github.com/nicholas-fedor/gpsu/pull/235)
- **deps:** Update module github.com/imfing/hextra to v0.13.1 in the docs site by @renovate[bot] in [#231](https://github.com/nicholas-fedor/gpsu/pull/231)
- **deps:** Update module github.com/valyala/fasthttp to v1.85.0 by @renovate[bot] in [#228](https://github.com/nicholas-fedor/gpsu/pull/228)
- **deps:** Update module github.com/gofiber/utils/v2 to v2.7.0 by @renovate[bot] in [#163](https://github.com/nicholas-fedor/gpsu/pull/163)
- **deps:** Update module github.com/nicholas-fedor/shoutrrr to v0.29.0 by @renovate[bot] in [#230](https://github.com/nicholas-fedor/gpsu/pull/230)
- **deps:** Update module github.com/ncruces/go-strftime to v1.3.0 by @renovate[bot] in [#225](https://github.com/nicholas-fedor/gpsu/pull/225)
- **deps:** Update nicholas-fedor/actionlint-action action to v1.0.21 by @renovate[bot] in [#227](https://github.com/nicholas-fedor/gpsu/pull/227)
- **deps:** Update module github.com/jackc/pgx/v5 to v5.14.1 by @renovate[bot] in [#220](https://github.com/nicholas-fedor/gpsu/pull/220)
- **deps:** Update module modernc.org/libc to v1.83.6 by @renovate[bot] in [#224](https://github.com/nicholas-fedor/gpsu/pull/224)
- **deps:** Update dependency gohugoio/hugo to v0.173.2 by @renovate[bot] in [#221](https://github.com/nicholas-fedor/gpsu/pull/221)
- **deps:** Update nicholas-fedor/govulncheck-action action to v1.1.4 by @renovate[bot] in [#218](https://github.com/nicholas-fedor/gpsu/pull/218)

## [0.1.4] - 2026-12-25

### Fixed

- **fleet:** Report a handoff lost to another iDRAC by @nicholas-fedor in [#216](https://github.com/nicholas-fedor/gpsu/pull/216)
- **fleet:** Retry a failed handoff until the iDRAC takes the fans by @nicholas-fedor in [#214](https://github.com/nicholas-fedor/gpsu/pull/214)
- **web:** Start live updates on every page load by @nicholas-fedor in [#211](https://github.com/nicholas-fedor/gpsu/pull/211)
- Keep the sidebar and Overview in step with the Servers page by @nicholas-fedor
- Stop flagging a server after someone's iDRAC override by @nicholas-fedor in [#203](https://github.com/nicholas-fedor/gpsu/pull/203)
- Stop showing an override that a safety limit overrules by @nicholas-fedor in [#200](https://github.com/nicholas-fedor/gpsu/pull/200)
- Show the last confirmed fan speed after a failed command by @nicholas-fedor in [#198](https://github.com/nicholas-fedor/gpsu/pull/198)
- **store:** Keep hourly maintenance from timing out on PostgreSQL by @nicholas-fedor in [#193](https://github.com/nicholas-fedor/gpsu/pull/193)
- **settings:** Say in plain words why a server setting is refused by @nicholas-fedor in [#189](https://github.com/nicholas-fedor/gpsu/pull/189)
- **control:** Refuse numbers that aren't finite by @nicholas-fedor in [#187](https://github.com/nicholas-fedor/gpsu/pull/187)
- **notify:** Say what the fans are doing in each notification by @nicholas-fedor in [#183](https://github.com/nicholas-fedor/gpsu/pull/183)

### Changed

- **password:** Give argon2 limits the type of their field by @nicholas-fedor in [#191](https://github.com/nicholas-fedor/gpsu/pull/191)

### Documentation

- Add a security policy and the OpenSSF badge by @nicholas-fedor in [#185](https://github.com/nicholas-fedor/gpsu/pull/185)
- Build the edit link without Hugo's internal metadata by @nicholas-fedor in [#174](https://github.com/nicholas-fedor/gpsu/pull/174)

### Tests

- **serve:** Wait for the fan speed before the BMC stops answering by @nicholas-fedor in [#209](https://github.com/nicholas-fedor/gpsu/pull/209)

### Chores

- **deps:** Update module github.com/jackc/pgx/v5 to v5.14.0 by @renovate[bot] in [#212](https://github.com/nicholas-fedor/gpsu/pull/212)
- **deps:** Update module modernc.org/libc to v1.83.5 by @renovate[bot] in [#202](https://github.com/nicholas-fedor/gpsu/pull/202)
- **deps:** Update dependency hugo to v0.173.1 by @renovate[bot] in [#195](https://github.com/nicholas-fedor/gpsu/pull/195)
- **deps:** Update dependency gohugoio/hugo to v0.173.1 by @renovate[bot] in [#194](https://github.com/nicholas-fedor/gpsu/pull/194)
- **deps:** Update module github.com/prometheus/common to v0.75.0 by @renovate[bot] in [#180](https://github.com/nicholas-fedor/gpsu/pull/180)
- **deps:** Update module github.com/nicholas-fedor/shoutrrr to v0.28.0 by @renovate[bot] in [#176](https://github.com/nicholas-fedor/gpsu/pull/176)
- **deps:** Update module modernc.org/libc to v1.83.4 by @renovate[bot] in [#171](https://github.com/nicholas-fedor/gpsu/pull/171)
- **deps:** Update module github.com/pandatix/go-abnf to v0.6.0 by @renovate[bot] in [#177](https://github.com/nicholas-fedor/gpsu/pull/177)
- **deps:** Update codecov/codecov-action action to v7.2.0 by @renovate[bot] in [#173](https://github.com/nicholas-fedor/gpsu/pull/173)
- **deps:** Update dependency gohugoio/hugo to v0.173.0 by @renovate[bot] in [#170](https://github.com/nicholas-fedor/gpsu/pull/170)
- **deps:** Update dependency hugo to v0.173.0 by @renovate[bot] in [#113](https://github.com/nicholas-fedor/gpsu/pull/113)
- **deps:** Update nicholas-fedor/go-proxy-pull-action action to v1.1.53 by @renovate[bot] in [#169](https://github.com/nicholas-fedor/gpsu/pull/169)
- **deps:** Update nicholas-fedor/actionlint-action action to v1.0.20 by @renovate[bot] in [#167](https://github.com/nicholas-fedor/gpsu/pull/167)
- **deps:** Update grafana/grafana docker tag to v13.4.1 by @renovate[bot] in [#165](https://github.com/nicholas-fedor/gpsu/pull/165)
- **deps:** Update module github.com/gofiber/schema to v1.11.4 by @renovate[bot] in [#166](https://github.com/nicholas-fedor/gpsu/pull/166)
- **deps:** Update securego/gosec action to v2.31.0 by @renovate[bot] in [#161](https://github.com/nicholas-fedor/gpsu/pull/161)
- **deps:** Update module github.com/valyala/fasthttp to v1.84.0 by @renovate[bot] in [#160](https://github.com/nicholas-fedor/gpsu/pull/160)
- **deps:** Update module github.com/go-viper/mapstructure/v2 to v2.6.0 by @renovate[bot] in [#158](https://github.com/nicholas-fedor/gpsu/pull/158)
- **deps:** Update golangci/golangci-lint-action action to v10 by @renovate[bot] in [#155](https://github.com/nicholas-fedor/gpsu/pull/155)
- **deps:** Update step-security/harden-runner action to v2.24.1 by @renovate[bot] in [#152](https://github.com/nicholas-fedor/gpsu/pull/152)
- **deps:** Update module modernc.org/libc to v1.83.3 by @renovate[bot] in [#151](https://github.com/nicholas-fedor/gpsu/pull/151)
- **deps:** Update module github.com/ncruces/go-strftime to v1.2.2 by @renovate[bot] in [#149](https://github.com/nicholas-fedor/gpsu/pull/149)
- **deps:** Update dependency gohugoio/hugo to v0.172.4 by @renovate[bot] in [#148](https://github.com/nicholas-fedor/gpsu/pull/148)

## [0.1.3] - 2026-12-17

### Fixed

- **client:** Refuse a path that joining to the server's URL would change by @nicholas-fedor in [#146](https://github.com/nicholas-fedor/gpsu/pull/146)

### Chores

- **lint:** Update golangci-lint to v2.16.0 by @nicholas-fedor in [#144](https://github.com/nicholas-fedor/gpsu/pull/144)
- **deps:** Update module github.com/boombuler/barcode to v1.2.0 by @renovate[bot] in [#138](https://github.com/nicholas-fedor/gpsu/pull/138)
- **deps:** Update module golang.org/x/crypto to v0.62.0 by @renovate[bot] in [#102](https://github.com/nicholas-fedor/gpsu/pull/102)
- **deps:** Update module github.com/stretchr/objx to v0.9.0 by @renovate[bot] in [#141](https://github.com/nicholas-fedor/gpsu/pull/141)
- **deps:** Update module github.com/nicholas-fedor/shoutrrr to v0.27.0 by @renovate[bot] in [#139](https://github.com/nicholas-fedor/gpsu/pull/139)
- **deps:** Update module github.com/gofiber/schema to v1.11.3 by @renovate[bot] in [#135](https://github.com/nicholas-fedor/gpsu/pull/135)
- **deps:** Update alpine docker tag to v3.25.1 by @renovate[bot] in [#134](https://github.com/nicholas-fedor/gpsu/pull/134)
- **deps:** Update module github.com/klauspost/compress to v1.21.0 by @renovate[bot] in [#133](https://github.com/nicholas-fedor/gpsu/pull/133)
- **deps:** Update module github.com/gofiber/fiber/v3 to v3.8.0 by @renovate[bot] in [#132](https://github.com/nicholas-fedor/gpsu/pull/132)
- **deps:** Update grafana/alloy docker tag to v1.23.0 by @renovate[bot] in [#130](https://github.com/nicholas-fedor/gpsu/pull/130)
- **deps:** Update peter-evans/create-pull-request action to v8.1.4 by @renovate[bot] in [#129](https://github.com/nicholas-fedor/gpsu/pull/129)
- **deps:** Update nicholas-fedor/govulncheck-action action to v1.1.3 by @renovate[bot] in [#127](https://github.com/nicholas-fedor/gpsu/pull/127)
- **deps:** Update module github.com/dkorunic/betteralign to v0.16.3 by @renovate[bot] in [#124](https://github.com/nicholas-fedor/gpsu/pull/124)
- **deps:** Update github/codeql-action action to v4.39.7 by @renovate[bot] in [#125](https://github.com/nicholas-fedor/gpsu/pull/125)
- **deps:** Update dependency gohugoio/hugo to v0.172.3 by @renovate[bot] in [#123](https://github.com/nicholas-fedor/gpsu/pull/123)
- **deps:** Update module modernc.org/libc to v1.83.2 by @renovate[bot] in [#120](https://github.com/nicholas-fedor/gpsu/pull/120)
- **deps:** Update dependency gohugoio/hugo to v0.172.2 by @renovate[bot] in [#119](https://github.com/nicholas-fedor/gpsu/pull/119)
- **deps:** Update prom/prometheus docker tag to v3.17.0 by @renovate[bot] in [#111](https://github.com/nicholas-fedor/gpsu/pull/111)
- **deps:** Update module golang.org/x/tools to v0.54.0 by @renovate[bot] in [#108](https://github.com/nicholas-fedor/gpsu/pull/108)
- **deps:** Update module modernc.org/memory to v1.13.2 by @renovate[bot] in [#110](https://github.com/nicholas-fedor/gpsu/pull/110)
- **deps:** Update dependency gohugoio/hugo to v0.172.1 by @renovate[bot] in [#112](https://github.com/nicholas-fedor/gpsu/pull/112)
- **deps:** Update module modernc.org/libc to v1.83.1 by @renovate[bot] in [#104](https://github.com/nicholas-fedor/gpsu/pull/104)
- **deps:** Update module github.com/ncruces/go-strftime to v1.2.1 by @renovate[bot] in [#107](https://github.com/nicholas-fedor/gpsu/pull/107)
- **deps:** Update grafana/alloy docker tag to v1.22.1 by @renovate[bot] in [#100](https://github.com/nicholas-fedor/gpsu/pull/100)
- **deps:** Update module golang.org/x/net to v0.65.0 by @renovate[bot] in [#96](https://github.com/nicholas-fedor/gpsu/pull/96)
- **deps:** Update dependency gohugoio/hugo to v0.172.0 by @renovate[bot] in [#94](https://github.com/nicholas-fedor/gpsu/pull/94)
- **deps:** Update module github.com/valyala/fasthttp to v1.82.0 by @renovate[bot] in [#88](https://github.com/nicholas-fedor/gpsu/pull/88)
- **deps:** Update module github.com/nicholas-fedor/shoutrrr to v0.26.0 by @renovate[bot] in [#85](https://github.com/nicholas-fedor/gpsu/pull/85)
- **deps:** Update dependency hugo to v0.172.0 by @renovate[bot] in [#80](https://github.com/nicholas-fedor/gpsu/pull/80)
- **deps:** Update github/codeql-action action to v4.39.6 by @renovate[bot] in [#97](https://github.com/nicholas-fedor/gpsu/pull/97)
- **deps:** Update module github.com/gofiber/schema to v1.11.2 by @renovate[bot] in [#93](https://github.com/nicholas-fedor/gpsu/pull/93)
- **deps:** Update go module directive to v1.27.5 in the docs site by @renovate[bot] in [#90](https://github.com/nicholas-fedor/gpsu/pull/90)
- **deps:** Update go module directive to v1.27.5 by @renovate[bot] in [#89](https://github.com/nicholas-fedor/gpsu/pull/89)
- **deps:** Update grafana/grafana docker tag to v13.4.0 by @renovate[bot] in [#87](https://github.com/nicholas-fedor/gpsu/pull/87)
- **deps:** Update module github.com/dkorunic/betteralign to v0.16.2 by @renovate[bot] in [#83](https://github.com/nicholas-fedor/gpsu/pull/83)
- **deps:** Update dependency gohugoio/hugo to v0.171.2 by @renovate[bot] in [#82](https://github.com/nicholas-fedor/gpsu/pull/82)
- **deps:** Update dependency gohugoio/hugo to v0.171.1 by @renovate[bot] in [#79](https://github.com/nicholas-fedor/gpsu/pull/79)
- **deps:** Update module golang.org/x/crypto to v0.60.0 by @renovate[bot] in [#36](https://github.com/nicholas-fedor/gpsu/pull/36)
- **deps:** Update module modernc.org/libc to v1.83.0 by @renovate[bot] in [#45](https://github.com/nicholas-fedor/gpsu/pull/45)
- **deps:** Update alpine:3.25.0 docker digest to 6944791 by @renovate[bot] in [#75](https://github.com/nicholas-fedor/gpsu/pull/75)
- **deps:** Update alpine docker tag to v3.25.0 by @renovate[bot] in [#72](https://github.com/nicholas-fedor/gpsu/pull/72)
- **deps:** Update module github.com/coreos/go-oidc/v3 to v3.22.0 by @renovate[bot] in [#71](https://github.com/nicholas-fedor/gpsu/pull/71)
- **deps:** Update step-security/harden-runner action to v2.24.0 by @renovate[bot] in [#69](https://github.com/nicholas-fedor/gpsu/pull/69)
- **deps:** Update module modernc.org/sqlite to v1.64.0 by @renovate[bot] in [#47](https://github.com/nicholas-fedor/gpsu/pull/47)
- **deps:** Update dependency hugo to v0.171.0 by @renovate[bot] in [#62](https://github.com/nicholas-fedor/gpsu/pull/62)
- **deps:** Update module github.com/ncruces/go-strftime to v1.2.0 by @renovate[bot] in [#66](https://github.com/nicholas-fedor/gpsu/pull/66)
- **deps:** Update module github.com/golang-jwt/jwt/v5 to v5.4.0 by @renovate[bot] in [#65](https://github.com/nicholas-fedor/gpsu/pull/65)
- **deps:** Update dependency gohugoio/hugo to v0.171.0 by @renovate[bot] in [#61](https://github.com/nicholas-fedor/gpsu/pull/61)
- **deps:** Update module github.com/gofiber/schema to v1.11.1 by @renovate[bot] in [#29](https://github.com/nicholas-fedor/gpsu/pull/29)
- **deps:** Update module github.com/gofiber/utils/v2 to v2.6.6 by @renovate[bot] in [#15](https://github.com/nicholas-fedor/gpsu/pull/15)
- **deps:** Update module github.com/valyala/fasthttp to v1.81.0 by @renovate[bot] in [#35](https://github.com/nicholas-fedor/gpsu/pull/35)

## [0.1.2] - 2026-11-29

### Fixed

- **store:** Cast the passkey sign-in time to bigint on postgres by @nicholas-fedor in [#59](https://github.com/nicholas-fedor/gpsu/pull/59)

## [0.1.1] - 2026-11-28

### Fixed

- **web:** Answer browser errors with a page that says how to go on by @nicholas-fedor in [#56](https://github.com/nicholas-fedor/gpsu/pull/56)
- **web:** Send Referrer-Policy same-origin so HTTPS forms pass CSRF by @nicholas-fedor in [#52](https://github.com/nicholas-fedor/gpsu/pull/52)

### Changed

- **web:** Move browser request helpers into one package by @nicholas-fedor in [#55](https://github.com/nicholas-fedor/gpsu/pull/55)

### Build

- **lint:** Validate the golangci-lint config and lint e2e files in one run by @nicholas-fedor in [#54](https://github.com/nicholas-fedor/gpsu/pull/54)

## [0.1.0] - 2026-11-28

### Added

- **web:** Restyle the web UI as an instrument panel by @nicholas-fedor
- **web:** Shade anticipated load on charts by @nicholas-fedor
- **control:** Keep the last fan speed through a short gap in CPU readings by @nicholas-fedor
- **control:** Steady the fans with 2 °C of hysteresis in the general templates by @nicholas-fedor
- **control:** Ramp the fans ahead of expected load and hold the inlet as trials by @nicholas-fedor
- **forecast:** Find load that starts at the same time each day by @nicholas-fedor
- **web:** Summarize a large fleet's fan control on the Overview by @nicholas-fedor
- **web:** Add a Servers page and keep the sidebar usable with many servers by @nicholas-fedor
- **web:** Search and filter the server list by @nicholas-fedor
- **notify:** Test a notification URL before saving it by @nicholas-fedor
- **config:** Read startup settings from the environment and flags by @nicholas-fedor
- **config:** Manage sign-in only in gpsu by @nicholas-fedor
- **learn:** Set how curves learn on a Settings › Learning page by @nicholas-fedor
- **notify:** Keep notification targets and delivery rules in the database by @nicholas-fedor
- **retention:** Set how long history stays on Settings › Backups by @nicholas-fedor
- **backup:** Set the backup schedule on Settings › Backups by @nicholas-fedor
- **defaults:** Set the longest override only on Settings › Defaults by @nicholas-fedor
- **users:** Remove every second factor of a user by @nicholas-fedor
- **authn:** Sign in with passkeys by @nicholas-fedor
- **account:** Manage passkeys on My account by @nicholas-fedor
- **factors:** Keep passkeys for local accounts by @nicholas-fedor
- **users:** Let admins remove a user's authenticator app by @nicholas-fedor
- **account:** Manage the authenticator app on My account by @nicholas-fedor
- **authn:** Ask local accounts for a second factor at sign-in by @nicholas-fedor
- **factors:** Keep authenticator apps and recovery codes for local accounts by @nicholas-fedor
- **signin:** Let admins set session and sign-in limits by @nicholas-fedor
- **web:** Manage the identity provider under Settings › Sign-in by @nicholas-fedor
- **provider:** Manage the identity provider from the API and gpsu provider by @nicholas-fedor
- **provider:** Keep the identity provider in the database by @nicholas-fedor
- **owner:** Add gpsu owner reset to restore the owner's access by @nicholas-fedor
- **accounts:** Import the configuration file's accounts into the database by @nicholas-fedor
- **owner:** Set up the first owner with a one-time setup code by @nicholas-fedor
- **users:** Add a protected owner who keeps gpsu reachable by @nicholas-fedor
- **web:** Show the iDRAC's PCIe cooling response beside its setting by @nicholas-fedor
- **api:** Report the PCIe cooling response in server tests by @nicholas-fedor
- **control:** Manage the iDRAC's cooling response to third-party PCIe cards by @nicholas-fedor
- **web:** Edit a server's curve in the web UI by @nicholas-fedor
- **web:** Show markers and a legend of values when hovering a chart by @nicholas-fedor
- **dashboards:** Let admins choose the built-in dashboards everyone sees by @nicholas-fedor
- **dashboards:** Add a built-in dashboard for each starter range by @nicholas-fedor
- **web:** Manage servers under Settings › Servers by @nicholas-fedor
- **Breaking:** **cli:** Set every server setting with a flag by @nicholas-fedor
- **backup:** Carry servers in backups by @nicholas-fedor
- **cli:** Manage servers with gpsu server by @nicholas-fedor
- **api:** Manage servers through the API by @nicholas-fedor
- **Breaking:** **serve:** Run the servers kept in the database by @nicholas-fedor
- **store:** Keep servers with sealed passwords in the database by @nicholas-fedor
- **Breaking:** **config:** Seal database secrets with a top-level seal key by @nicholas-fedor
- **control:** Let the curve wait for the temperature to move past a hysteresis by @nicholas-fedor
- **config:** Tick every 5 seconds by default by @nicholas-fedor
- **control:** Run the fans at maximum before a temperature handoff by @nicholas-fedor
- **linalg:** Add small dense linear algebra for model fitting by @nicholas-fedor
- **theme:** Keep a theme's own fill colors and raise only text by @nicholas-fedor
- **theme:** Import themes from other apps by @nicholas-fedor
- **web:** Manage themes in Settings by @nicholas-fedor
- **web:** Let each user pick a light and a dark theme by @nicholas-fedor
- **store:** Keep themes added in the web UI by @nicholas-fedor
- **theme:** Bundle 25 popular themes by @nicholas-fedor
- **theme:** Derive color themes from a palette by @nicholas-fedor
- **web:** Polish the default themes by @nicholas-fedor
- **accounts:** Add local accounts in the web UI by @nicholas-fedor
- **auth:** Sign in to local accounts with a password by @nicholas-fedor
- **config:** Name each secret with a File or Vault setting by @nicholas-fedor
- **web:** Add the Notifications settings page by @nicholas-fedor
- **notify:** Keep a history of notifications and their delivery by @nicholas-fedor
- **rest:** Manage notification targets through the API by @nicholas-fedor
- **notify:** Keep targets set in the web UI, sealed under a key by @nicholas-fedor
- **notify:** Change targets while notifications run by @nicholas-fedor
- **store:** Keep notification targets set in the web UI by @nicholas-fedor
- **seal:** Encrypt secrets kept in the database by @nicholas-fedor
- **notify:** Report stopped control loops, expiries, and failures by @nicholas-fedor
- **notify:** Send notifications through shoutrrr by @nicholas-fedor
- Read secrets from Vault or OpenBao by @nicholas-fedor
- **vault:** Add a client that reads secrets from Vault or OpenBao by @nicholas-fedor
- **config:** Log in below administrator for observe mode by @nicholas-fedor
- **serve:** Serve pprof on request, never beside the metrics by @nicholas-fedor
- Log each control tick and BMC session for debugging by @nicholas-fedor
- **app:** Log through zerolog with a non-blocking buffer by @nicholas-fedor
- **lanplus:** Read the BMC password at every login by @nicholas-fedor
- **learn:** Learn each server's curve once a day by @nicholas-fedor
- **learn:** Propose curves from steady-state readings by @nicholas-fedor
- **curves:** Turn learning on and off for each server by @nicholas-fedor
- **web:** Show each server's curve revisions on its page by @nicholas-fedor
- **cmd:** Add the curve command by @nicholas-fedor
- **rest:** Serve and change each server's curve over the API by @nicholas-fedor
- **curves:** Run each server's chosen curve revision by @nicholas-fedor
- **backup:** Back up and restore the curve revisions by @nicholas-fedor
- **store:** Keep each server's curve revisions by @nicholas-fedor
- **store:** Back up the database before upgrading its schema by @nicholas-fedor
- **cmd:** Add the mode command by @nicholas-fedor
- **cmd:** Sign the command line in with the device flow by @nicholas-fedor
- **cmd:** Add the status command by @nicholas-fedor
- **overrides:** Hand every server to the iDRAC at once by @nicholas-fedor
- **web:** Add the Defaults settings page by @nicholas-fedor
- **defaults:** Keep the choices forms offer and start with by @nicholas-fedor
- **web:** Add the Backups settings page by @nicholas-fedor
- **backup:** Make a backup every day and keep the newest by @nicholas-fedor
- **backup:** Back up and restore what an admin set up by @nicholas-fedor
- **web:** Build and edit dashboards on the Overview by @nicholas-fedor
- **web:** Add the Access settings page by @nicholas-fedor
- **web:** Add the Status page by @nicholas-fedor
- **status:** Track each server's last hour of reads in a status package by @nicholas-fedor
- **web:** Add the Audit log page by @nicholas-fedor
- **web:** Add the admin's Users pages by @nicholas-fedor
- **ui:** Give phones a top bar, a menu, and a tab bar by @nicholas-fedor
- **web:** Add the My account page by @nicholas-fedor
- **web:** Update pages live as readings arrive by @nicholas-fedor
- **web:** Set, review, and end overrides from a server's page by @nicholas-fedor
- **web:** Show each server's page with its readings, curve, and limits by @nicholas-fedor
- **web:** Draw the Overview dashboard in the browser by @nicholas-fedor
- **ui:** Draw charts as SVG on the server by @nicholas-fedor
- **users:** Keep each user's display preferences by @nicholas-fedor
- **dashboards:** Let users build and share dashboards of widgets by @nicholas-fedor
- **charts:** Serve every stored series and its readings to charts by @nicholas-fedor
- **access:** Decide what each role may do, with locked-down defaults by @nicholas-fedor
- **store:** Keep admin settings, user preferences, and dashboards by @nicholas-fedor
- **store:** Keep every sensor and fan as its own chartable series by @nicholas-fedor
- **users:** Manage users, roles, logins, and personal API tokens in gpsu by @nicholas-fedor
- **store:** Keep users, their logins, and personal API tokens by @nicholas-fedor
- **web:** Let admins override a server's fan speed until it expires by @nicholas-fedor
- **web:** Serve a JSON API, live events, and browser sign-in behind OpenID Connect by @nicholas-fedor
- **auth:** Sign users in with OpenID Connect and verify bearer tokens by @nicholas-fedor
- **store:** Add web session storage and history reads by @nicholas-fedor
- **store:** Support PostgreSQL as an alternative to the default SQLite database by @nicholas-fedor
- **store:** Keep sample history and an audit log in SQLite by @nicholas-fedor
- **metrics:** Measure IPMI requests and skip ticks cut short by shutdown by @nicholas-fedor
- **serve:** Run a controller per configured server with metrics and health checks by @nicholas-fedor
- **control:** Add the safety governor and the per-server control loop by @nicholas-fedor
- **control:** Add fan curves, the control policy, and built-in templates by @nicholas-fedor
- **handoff:** Add a command that gives fan control back to the iDRAC by @nicholas-fedor
- **dell:** Add the iDRAC fan control and PCIe cooling commands by @nicholas-fedor
- **probe:** List sensors and the DCMI power reading by @nicholas-fedor
- **ipmi:** Read the SDR repository, sensor readings, and DCMI power by @nicholas-fedor
- **probe:** Add a command that logs in to a BMC and reports what it is by @nicholas-fedor
- **ipmi:** Add the lanplus client and a fake BMC by @nicholas-fedor
- **ipmi:** Add the RMCP+ wire format and session cryptography by @nicholas-fedor
- **ipmi:** Add the IPMI message layer and session commands by @nicholas-fedor
- Init gpsu by @nicholas-fedor

### Fixed

- **docs:** Show the homepage's Get Started label in dark mode by @nicholas-fedor
- **deps:** Update go-jose to v4.1.9 and x/net to v0.62.0 by @nicholas-fedor
- **docs:** Keep section redirects on the host that served them by @nicholas-fedor
- **forecast:** Sort with cmp.Compare so 32-bit builds order load correctly by @nicholas-fedor
- **web:** Show only the time under the live bar's As of label by @nicholas-fedor
- **backup:** Never prune the newest backup from before an upgrade or a restore by @nicholas-fedor
- **lanplus:** Log in at the last address that answered when the BMC's name does not resolve by @nicholas-fedor
- **notify:** Keep retrying a failed notification for an hour by @nicholas-fedor
- **notify:** Stop the silence alert alternating with its recovery by @nicholas-fedor
- **store:** Read a backup at one moment on PostgreSQL by @nicholas-fedor
- **store:** Stop joining ErrTxDone to a failed transaction's error by @nicholas-fedor
- **deps:** Require the gorilla/websocket commit that fixes GO-2026-6278 by @nicholas-fedor
- **control:** Stop a ramp only when load hasn't come by its check by @nicholas-fedor
- **web:** Answer a request for another host with 421 Misdirected Request by @nicholas-fedor
- **web:** Read only bearer tokens as tokens by @nicholas-fedor
- Answer refused notification and theme changes with a readable reason by @nicholas-fedor
- Answer refused backup and dashboard changes with a readable reason by @nicholas-fedor
- Answer refused account and settings changes with a readable reason by @nicholas-fedor
- **client:** Use the web UI's words for a server's mode and password by @nicholas-fedor
- Answer refused server changes with a readable reason by @nicholas-fedor
- **inventory:** Say in plain words why a server didn't start by @nicholas-fedor
- **web:** Tidy the list toolbar and the server table by @nicholas-fedor
- **web:** Stop serving when shutdown comes before the server starts by @nicholas-fedor
- **inventory:** Refuse stored server settings with unknown keys by @nicholas-fedor
- **web:** Stop later requests from changing kept request values by @nicholas-fedor
- **notify:** Show target URLs as typed and drop the redundant top bar by @nicholas-fedor
- **notify:** Explain failed notifications in plain words by @nicholas-fedor
- **web:** Read each live stream's request before the stream starts by @nicholas-fedor
- **web:** Rewrite UI text to standard interface patterns by @nicholas-fedor
- **web:** Open info tips beside their button by @nicholas-fedor
- **web:** Keep a new dashboard a draft until it is saved by @nicholas-fedor
- **web:** Show the server page's eyebrow as a label by @nicholas-fedor
- **web:** Keep a signed-out tab from locking out sign-in by @nicholas-fedor
- **inventory:** Validate stored servers without the observe flag by @nicholas-fedor
- **cmd:** Say in help that a temperature limit runs the fans at maximum by @nicholas-fedor
- **store:** Keep SQLite's temporary sorts in memory by @nicholas-fedor
- **control:** Never hand off for temperature with the fans at 100 percent by @nicholas-fedor
- **Breaking:** **control:** Limit how fast the fans fall per minute instead of per tick by @nicholas-fedor
- **web:** Show temperature limits as where the fans run at maximum by @nicholas-fedor
- **web:** Fit the Settings tabs on a phone and serve /favicon.ico by @nicholas-fedor
- **web:** Fit the Backups page and style file pickers by @nicholas-fedor
- **web:** Tidy the Status page and the audit log by @nicholas-fedor
- **store:** Record no control temperature without a CPU reading by @nicholas-fedor
- **web:** Keep temperatures whole and the curve's label off its line by @nicholas-fedor
- **control:** Read again a temperature the BMC flags unavailable by @nicholas-fedor
- **web:** Never date a value card later than now by @nicholas-fedor
- **web:** Keep dashboard widgets and history charts live by @nicholas-fedor
- Report outages truthfully and keep the handback within its budget by @nicholas-fedor
- **test:** Give cleanups a context that has not ended by @nicholas-fedor
- **lanplus:** Keep the last password the BMC accepted by @nicholas-fedor
- Flush files and their directory before trusting a rename by @nicholas-fedor
- **serve:** Upgrade a database too old to back up without a backup by @nicholas-fedor
- **cmd:** Match a stored sign-in whatever the server's trailing slash by @nicholas-fedor
- **web:** Say why an override was refused in plain words by @nicholas-fedor
- **config:** Name the api settings block correctly in errors by @nicholas-fedor
- **lanplus:** Close a session on the BMC when its exchange fails by @nicholas-fedor
- **serve:** Record the daemon's stop only after its start by @nicholas-fedor

### Performance

- **store:** Seek each series and server in hourly maintenance by @nicholas-fedor
- **web:** Send the Overview's fleet summary only when it changes by @nicholas-fedor
- **inventory:** List servers from memory instead of the database by @nicholas-fedor
- **web:** Redraw live charts only when they gain a point by @nicholas-fedor
- **learn:** Keep a steady window's range as it grows by @nicholas-fedor

### Changed

- **web:** Count and choose list tabs in one place by @nicholas-fedor
- **Breaking:** Rename observe mode to passive mode by @nicholas-fedor
- **web:** Share the list search and filter tabs by @nicholas-fedor
- **notify:** Present every Shoutrrr service equally by @nicholas-fedor
- Separate the session and control fields of fleet and server targets by @nicholas-fedor
- **serve:** Run every server's controller in a runtime fleet by @nicholas-fedor
- Rename the curves package to revisions by @nicholas-fedor
- **config:** Name each secret's source in its own block by @nicholas-fedor
- **store:** Flatten the migrations into one schema by @nicholas-fedor
- **web:** Share the logins and tokens tables between pages by @nicholas-fedor
- **pages:** Give each page its own package by @nicholas-fedor
- **ui:** Give each page its own package by @nicholas-fedor
- **web:** Split authentication and assets out of the web root by @nicholas-fedor
- **overrides:** Decide and audit overrides in one use case by @nicholas-fedor
- **ui:** Move SVG charts into their own package by @nicholas-fedor
- **web:** Move the pages into their own package by @nicholas-fedor
- **web:** Move the JSON API into its own package by @nicholas-fedor
- **web:** Split request authorization and live state into packages by @nicholas-fedor
- **lanplus:** Order the session's unexported methods by @nicholas-fedor
- **metrics:** Keep the request histogram options within the line limit by @nicholas-fedor
- **cmd:** Alias command packages as <name>Cmd where names collide by @nicholas-fedor
- **cmd:** Keep only command definitions in the cmd packages by @nicholas-fedor
- **probe:** Move the prober interface into the probe package by @nicholas-fedor
- **probe:** Move the probe use case out of the cmd and app packages by @nicholas-fedor

### Documentation

- Explain why the generated templ files stay committed by @nicholas-fedor
- Publish the documentation as versions with a version selector by @nicholas-fedor
- Retake the server page screenshot with only the time under As of by @nicholas-fedor
- Replace the server page screenshot with the current web UI by @nicholas-fedor
- Drop the claim that a stale reading hands off by @nicholas-fedor
- Add the gpsu logo as svg and png assets by @nicholas-fedor
- Describe the forecast package in the contributor guide by @nicholas-fedor
- Redesign the README and documentation site and add a contributing guide by @nicholas-fedor
- **owner:** Name the binary path for owner reset in a container by @nicholas-fedor
- Document servers kept in the database by @nicholas-fedor
- Organize the site into navbar sections by @nicholas-fedor
- Add a Hugo documentation site with a generated CLI reference by @nicholas-fedor
- Describe themes by @nicholas-fedor
- Split clauses attached with commas into sentences by @nicholas-fedor
- **store:** Split the upgrade hook's description into sentences by @nicholas-fedor
- Replace comma-chained sentences with short ones by @nicholas-fedor
- Describe behavior in comments without naming other projects by @nicholas-fedor

### Tests

- Pass the suite on macOS and Windows by @nicholas-fedor
- **app:** Wait for the log writer at the gate before dropping records by @nicholas-fedor
- **cmd:** Name the mode command's test helper apart from NewCommand by @nicholas-fedor
- **backup:** Fuzz decoding uploaded backups by @nicholas-fedor
- **web:** Unit-test the API and the pages against mocks by @nicholas-fedor

### Build

- **deps:** Update docs/go.mod on branches of its own by @nicholas-fedor
- **deps:** Keep the Hextra pin when Renovate updates docs/go.mod by @nicholas-fedor
- **deps:** Add the Renovate config by @nicholas-fedor
- **release:** Publish gpsu as a signed multi-platform service image by @nicholas-fedor
- **docker:** Expose the web UI's port in the image by @nicholas-fedor
- **dev:** Move the development stack to testing/dev by @nicholas-fedor
- **lint:** Satisfy the revive rules of golangci-lint 2.15 by @nicholas-fedor
- **dev:** Split the development stack into networks by @nicholas-fedor
- **docker:** Add a development stack that collects logs and metrics by @nicholas-fedor
- **ui:** Render pages with templ, Tailwind, and vendored htmx by @nicholas-fedor
- Publish a multi-platform container image that runs gpsu serve by @nicholas-fedor

### Continuous Integration

- Upload only the full coverage profile to Codecov by @nicholas-fedor
- Upload test coverage to Codecov by @nicholas-fedor
- Add GitHub Actions workflows for tests, linting, security, and releases by @nicholas-fedor

### Chores

- **deps:** Update Go modules, Go, the dev stack images, and the Hugo action by @nicholas-fedor
- **deps:** Update alpine docker tag to v3.24.4 by @renovate[bot] in [#5](https://github.com/nicholas-fedor/gpsu/pull/5)
- **task:** Add tasks that tag the next release by @nicholas-fedor
- Ignore Playwright MCP page snapshots by @nicholas-fedor
- Scaffold the gpsu project by @nicholas-fedor
- **go:** Init go.mod by @nicholas-fedor

### New Contributors

- @github-actions[bot] made their first contribution in [#51](https://github.com/nicholas-fedor/gpsu/pull/51)
- @nicholas-fedor made their first contribution
- @renovate[bot] made their first contribution in [#5](https://github.com/nicholas-fedor/gpsu/pull/5)

## Compare Releases

- [unreleased](https://github.com/nicholas-fedor/gpsu/compare/v0.1.4...HEAD)
- [0.1.4](https://github.com/nicholas-fedor/gpsu/compare/v0.1.3...v0.1.4)
- [0.1.3](https://github.com/nicholas-fedor/gpsu/compare/v0.1.2...v0.1.3)
- [0.1.2](https://github.com/nicholas-fedor/gpsu/compare/v0.1.1...v0.1.2)
- [0.1.1](https://github.com/nicholas-fedor/gpsu/compare/v0.1.0...v0.1.1)

<!-- generated by git-cliff -->
