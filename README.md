<!-- markdownlint-disable -->
<div align="center">

# gpsu

  Fan control for Dell PowerEdge servers over IPMI.<br/><br/>

  [![Go 1.27+](https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat&logo=go)](https://go.dev/)
  [![License](https://img.shields.io/badge/License-AGPL--3.0--or--later-blue.svg)](LICENSE.md)
</div>
<!-- markdownlint-restore -->

gpsu keeps PowerEdge servers quiet by setting their fan speed from their own temperature sensors. It talks to each server's iDRAC over IPMI-over-LAN, so it runs anywhere that can reach the iDRAC, such as a container in a Kubernetes cluster. It replaces [PowerEdge-shutup](https://github.com/White-Raven/PowerEdge-shutup)'s `fancontrol.sh`.

> [!WARNING]
> gpsu is in early development and has not yet controlled real hardware. Run it with `--observe` beside your existing fan control until it has.

## What it does

- **Hands control back when in doubt.** When gpsu cannot read the sensors, a reading goes stale, or a temperature crosses a configured limit, the iDRAC takes over again. It also takes over when gpsu stops.
- **Learns a quieter curve.** Each server starts from a template curve that adapts over time to hold the CPUs under a target temperature with the least fan noise. You can pin a fixed curve instead. Learning never changes the hard limits.
- **Shows you what is happening.** A web UI, Prometheus metrics, and a CLI, all behind sign-in with your identity provider.
- **Covers several servers.** One instance controls any number of iDRACs, each with its own curve and credentials.

## Usage

`gpsu serve` controls every server in `/etc/gpsu/config.yaml`, or the file named by `--config` or `$GPSU_CONFIG`:

```yaml
metrics:
  listen: ":9465"
servers:
  - name: r730xd
    host: idrac.example
    username: gpsu
    passwordFile: /run/secrets/idrac/password
    template: balanced
```

Each server takes a `template` (`quiet`, `balanced`, `performance`, or `r730xd-legacy`) or its own `policy`. It may also set `interval` (default `10s`), `limits`, `sensors`, `cipherSuites`, `timeout`, and `observe`. The iDRAC user needs the Administrator privilege for IPMI over LAN.

gpsu keeps every tick's readings for two weeks, five-minute summaries of them for 400 days, and an audit log in a database. Readings cover each temperature sensor and fan, the power, the speeds the policy chose and gpsu set, and how long reading took. The `store` block sets `rawRetention` and `rollupRetention`, and the database:

- SQLite, the default, keeps a local file at `path` (default `/var/lib/gpsu/gpsu.db`). The file needs local block storage, such as a ReadWriteOnce volume, because SQLite's write-ahead log does not work on network file systems.
- PostgreSQL, with `driver: postgres`, reads its connection URI from `uriFile`, such as the `uri` key of a CloudNativePG application secret. gpsu then keeps no state on its own volume.

The `api` block turns on the JSON API and browser sign-in, which always require OpenID Connect:

```yaml
api:
  listen: ":8080"
  publicURL: https://gpsu.example.com
  oidc:
    issuer: https://auth.example.com/application/o/gpsu/
    clientID: gpsu-web
    clientSecretFile: /run/secrets/oidc/client-secret
    cli:
      - issuer: https://auth.example.com/application/o/gpsu-cli/
        clientID: gpsu-cli
  roles:
    admins: [gpsu-admins]
    operators: [gpsu-operators]
    viewers: [gpsu-viewers]
```

Browsers sign in at `/auth/login` through the confidential `oidc` client, whose redirect URI is `<publicURL>/auth/callback`. Behind a reverse proxy, `trustedProxies` lists the proxy addresses whose `X-Forwarded-For` header names the client.

gpsu records each user at their first browser sign-in. The `roles` block maps the identity provider's `groups` claim to the role a user starts with: viewers see status and history, operators may also override fans, and admins may also manage users and read the audit log. An admin can then set a different role for a user in gpsu, which wins over their groups, or disable them, and every change applies to the user's next request. gpsu refuses any change that would leave no enabled admin.

Beyond what a role fixes, each role has capabilities, such as building dashboards, charting connection health, or creating API tokens. Viewers and operators start locked down: viewers see shared dashboards and chart the last 24 hours, and operators also build their own dashboards and chart 30 days. Admins can turn capabilities on or off for viewers and operators with `GET`, `PUT`, and `DELETE /api/v1/access`, and admins always have every capability. gpsu checks capabilities on every request, so the API refuses whatever the web UI hides.

Command-line tools sign in with the device flow through the public `cli` clients and send their access tokens as bearer tokens, once the user has signed in with a browser at least once. Users whose role may create personal API tokens can make them for scripts. A token only reads unless an admin lets operators' tokens act with their role, and an admin's tokens act with the admin role. A token's secret is shown once, it expires within a year, and it cannot create tokens or change users. Users can see and end each of their logins, or sign out everywhere, which ends every login and token issued before it.

The web UI is at the API's public URL. Its Overview draws a dashboard of charts, values, fan control, and events, and every page works with plain links and forms. Signed-out browsers are sent to sign in and brought back.

The API serves `/api/v1/me`, `/api/v1/servers`, `/api/v1/servers/{name}`, `/api/v1/servers/{name}/history`, the live event stream `/api/v1/events`, each server's chartable series at `/api/v1/servers/{name}/series`, their readings at `/api/v1/readings?series=1,2&from=…&to=…&points=300`, the dashboards a user may see at `/api/v1/dashboards`, and, for admins, `/api/v1/audit` and `/api/v1/users`. `/api/v1/users/{subject}` and its `logins`, `sign-out`, `preferences`, and `tokens` routes serve each user, with `me` standing for the caller. Preferences hold each user's theme, temperature unit, clock, time zone, start dashboard, default chart range, and live updates, and only that user sees them.

An operator can override a server for up to a day with `PUT /api/v1/servers/{name}/override`, sending `{"kind": "fixed", "percent": 40, "duration": "2h"}` for a fixed speed or `{"kind": "auto", "duration": "30m"}` to hand control to the iDRAC, and end it early with `DELETE`. An admin can also let viewers hand a server to the iDRAC. A fixed speed still stays within the server's hard limits, and a temperature past a handoff limit still hands control to the iDRAC. Overrides survive a restart until they expire, and every change is recorded in the audit log.

The metrics listener serves Prometheus metrics at `/metrics`, liveness at `/healthz`, and readiness at `/readyz`. `$GPSU_LOG_LEVEL` (`debug`, `info`, `warn`) and `$GPSU_LOG_FORMAT` (`text`, `json`) set the log output.

`gpsu probe` lists a server's sensors with the numbers, names, and entities to select, and `gpsu handoff` gives fan control back to the iDRAC at once.

## Supported hardware

gpsu is developed against a PowerEdge R730xd with iDRAC8. It sends Dell's OEM fan commands, which iDRAC7 and iDRAC8 accept. iDRAC9 firmware from 3.30.30.30 onward is reported to reject them.

## License

gpsu is licensed under the [GNU Affero General Public License v3.0 or later](LICENSE.md).

## Contributing

Development commands and repo conventions live in [AGENTS.md](AGENTS.md).
