<!-- markdownlint-disable -->
<div align="center">

# gpsu

  Fan control for Dell PowerEdge servers over IPMI.<br/><br/>

  [![Go 1.27+](https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat&logo=go)](https://go.dev/)
  [![License](https://img.shields.io/badge/License-AGPL--3.0--or--later-blue.svg)](LICENSE.md)
</div>
<!-- markdownlint-restore -->

gpsu keeps PowerEdge servers quiet by setting their fan speed from their own temperature sensors. It talks to each server's iDRAC over IPMI-over-LAN. It runs anywhere that can reach the iDRAC, such as a container in a Kubernetes cluster. It replaces [PowerEdge-shutup](https://github.com/White-Raven/PowerEdge-shutup)'s `fancontrol.sh`.

> [!WARNING]
> gpsu is in early development and has not yet controlled real hardware. Run it with `--observe` beside your existing fan control until it has.

## What it does

- **Hands control back when in doubt.** The iDRAC takes over again whenever gpsu cannot read the sensors. A stale reading hands control back too. So does a temperature past a configured limit, and so does gpsu stopping. Handing control back needs gpsu to reach and log in to the iDRAC. When it cannot, the fans keep their last speed, and the metrics show the control loop as stale.
- **Learns a quieter curve.** Each server starts from a template curve that adapts over time to hold the CPUs under a target temperature with the least fan noise. You can pin a fixed curve instead. Learning never changes the hard limits.
- **Shows you what is happening.** It has a web UI, Prometheus metrics, and a CLI. Users sign in through your identity provider, or to local accounts with a password.
- **Covers several servers.** One instance controls any number of iDRACs. Each one has its own curve and credentials.

## Usage

`gpsu serve` controls every server in its config file. The file is `/etc/gpsu/config.yaml` unless `--config` or `$GPSU_CONFIG` names another:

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

`passwordFile` names a file that holds the server's iDRAC password, such as a mounted Docker or Kubernetes secret. `passwordVault` names a key in HashiCorp Vault or OpenBao instead, as the next section shows. Set exactly one of them. Each server names its own password, so servers with different credentials each get their own secret. gpsu reads the password at startup and again at every login. A password rotated in its file or in Vault therefore takes effect at the next login without a restart. After the iDRAC refuses a login, gpsu waits a minute before it tries again. The wait doubles after each refusal, up to 16 minutes. That keeps gpsu clear of the iDRAC's lockout after repeated failed logins. gpsu also keeps the last password the iDRAC accepted. It falls back to that password when the file cannot be read. It also tries it once when the iDRAC refuses a new password, since the file can change before the iDRAC does.

Each server takes either a `template` or its own `policy`. The templates are `quiet`, `balanced`, `performance`, and `r730xd-legacy`. A server's optional settings are:

| Setting | Purpose |
|---|---|
| `interval` | The time between control ticks, `10s` by default |
| `limits` | Overrides of the default hard limits, field by field |
| `sensors` | The temperature sensors to use in place of the defaults |
| `cipherSuites` | The IPMI cipher suites to propose, most preferred first |
| `timeout` | The longest one exchange with the iDRAC may take |
| `privilege` | The iDRAC privilege to log in with: `user`, `operator`, or `administrator`, the default |
| `observe` | Decide and record fan speeds without sending them |

The iDRAC user needs the Administrator privilege for IPMI over LAN, since fan commands require it. A server in observe mode only reads its sensors. The IPMI specification lets the User privilege read sensors, so its iDRAC account should need only that, with `privilege: user`. This has not been confirmed on iDRAC firmware yet. If sensor reads fail with an insufficient privilege, use `operator`. gpsu refuses a lower privilege for a server it controls.

gpsu keeps its readings and an audit log in a database. It keeps every tick's readings for two weeks. Five-minute summaries of them last 400 days. Readings cover each temperature sensor and fan, and the power draw. They also record the speed the policy chose and the speed gpsu set. Each tick notes how long reading took. The `store` block sets `rawRetention` and `rollupRetention`. It also picks the database:

- SQLite is the default. It keeps a local file at `path`, which defaults to `/var/lib/gpsu/gpsu.db`. The file needs local block storage, such as a ReadWriteOnce volume. SQLite's write-ahead log does not work on network file systems.
- PostgreSQL needs `driver: postgres`. It reads its connection URI from `uriFile`, such as the `uri` key of a CloudNativePG application secret, or from `uriVault`. gpsu then keeps no state on its own volume.

gpsu backs up what admins set up every day at 03:00 and keeps the newest 14.

| A backup holds | It leaves out |
|---|---|
| Users and their preferences | Readings |
| Settings | Sessions and logins |
| Dashboards | Overrides |
| API tokens | The audit log |
| Curve revisions | |

The `backups` block changes where they go and when:

```yaml
backups:
  dir: /var/lib/gpsu/backups
  at: "03:00"
  keep: 14
```

`at: "off"` turns the daily backup off. Admins manage backups on the Backups tab of Settings. A restore starts from a listed backup or an uploaded file. It shows what would change and lets the admin choose what to restore. A backup made before gpsu kept curves leaves them as they are. Every restore first backs up the state it replaces. So does every upgrade of gpsu that changes the database. When that backup cannot be written, gpsu does not start and leaves the database as it was.

The `api` block turns on the JSON API and browser sign-in. Users sign in through an OpenID Connect provider, to local accounts, or both. It needs at least one of `oidc` and `local`:

```yaml
api:
  listen: ":8080"
  publicURL: https://gpsu.example.com
  oidc:
    issuer: https://auth.example.com/application/o/gpsu/
    name: Authentik
    clientID: gpsu-web
    clientSecretFile: /run/secrets/oidc/client-secret
    cli:
      - issuer: https://auth.example.com/application/o/gpsu-cli/
        clientID: gpsu-cli
  roles:
    admins: [gpsu-admins]
    operators: [gpsu-operators]
    viewers: [gpsu-viewers]
  local:
    users:
      - username: breakglass
        role: admin
        passwordHashFile: /run/secrets/gpsu/breakglass-hash
```

Browsers sign in through the confidential `oidc` client. Its redirect URI is `<publicURL>/auth/callback`. `name` labels the provider's button on the sign-in page. Without local accounts, `/auth/login` goes straight to the provider.

A local account signs in with a username and password at `/auth/login`, with no identity provider. Its `role` is the role it starts with. `passwordHashFile` names a file that holds an Argon2id hash of its password, never the password itself. `passwordHashVault` names a key in Vault instead. `gpsu password hash` makes the hash. At a terminal it asks for the password twice without showing it. Otherwise it reads the first line of standard input. A password has at least 15 characters. A username has lowercase letters, digits, dots, dashes, and underscores. Its subject in gpsu is `local:<username>`, which no identity provider may claim. Local accounts suit a homelab without a provider, and they keep an admin able to sign in while the provider is down. gpsu reads the hashes when it starts, so a changed hash needs a restart.

After five failed sign-ins in a row, a username waits 30 seconds before its next attempt. The wait doubles after each failure after that, up to 15 minutes. Unknown usernames wait the same way, and they take as long to refuse as known ones. So neither the wait nor the timing reveals which usernames exist. The log names a refused username only when it names an account, since a mistyped username may be a password. Behind a reverse proxy, `trustedProxies` lists the proxy addresses whose `X-Forwarded-For` header gpsu trusts to name the client.

gpsu records each user at their first browser sign-in. The `roles` block maps the identity provider's `groups` claim to the role a user starts with:

| Role | What it may do |
|---|---|
| Viewer | See status and history |
| Operator | Everything a viewer may, and override fans |
| Admin | Everything an operator may, plus managing users and reading the audit log |

An admin can set a different role for a user in gpsu, which wins over their groups. An admin can also disable a user. Every change applies to the user's next request. gpsu refuses any change that would leave no enabled admin.

Each role also has capabilities, such as building dashboards or creating API tokens. Viewers and operators start locked down. Viewers see shared dashboards and chart the last 24 hours. Operators also build their own dashboards and chart 30 days. Admins turn capabilities on or off for viewers and operators at `/api/v1/access`. Admins always have every capability. gpsu checks capabilities on every request, so the API refuses whatever the web UI hides.

Command-line tools sign in with the device flow through the public `cli` clients. They send their access tokens as bearer tokens. A user must have signed in with a browser at least once first. A local account's command-line tools use a personal API token in `GPSU_TOKEN` instead.

Users whose role may create personal API tokens can make them for scripts. An operator's token only reads unless an admin lets it act with the operator role. An admin's tokens act with the admin role. A token's secret is shown once. A token expires within a year. It cannot create tokens or change users.

Users can see and end each of their logins. Signing out everywhere ends every login and token issued before it.

The web UI is at the API's public URL. Its Overview draws a dashboard of widgets. A widget charts readings or shows a value. Others show who controls the fans or list recent events. Every page works with plain links and forms. A signed-out browser is sent to sign in and then brought back.

The API serves these routes under `/api/v1`:

| Route | Serves |
|---|---|
| `/me` | The caller |
| `/servers` and `/servers/{name}` | Each server's state |
| `/servers/{name}/history` | A server's readings over a span, the last hour by default |
| `/servers/{name}/series` | The series a server can chart |
| `/readings?series=1,2&from=…&to=…&points=300` | Readings of chosen series |
| `/events` | The live event stream |
| `/dashboards` | The dashboards a user may see |
| `/access` | Each role's capabilities, for admins |
| `/notifications` | The notification targets, for admins, with the notifications block |
| `/audit` | The audit log, for admins |
| `/users` | Every user, for admins |
| `/users/{subject}` | One user, with `me` standing for the caller |

Each user also has `logins`, `sign-out`, `preferences`, and `tokens` routes under `/users/{subject}`. Preferences hold the user's display choices, such as the theme, the temperature unit, and the time zone. They also pick the start dashboard, the default chart range, and live updates. Only that user sees them.

An operator can override a server with `PUT /api/v1/servers/{name}/override`. A fixed speed sends `{"kind": "fixed", "percent": 40, "duration": "2h"}`. Handing control to the iDRAC sends `{"kind": "auto", "duration": "30m"}`. `DELETE` ends an override early. An admin can also let viewers hand a server to the iDRAC. The Overview can hand every server to the iDRAC at once. That lasts an hour unless an admin picks another duration.

An override lasts up to a day. The `overrides` block sets another limit, from `1h` to `168h`. Admins may lower it on the Defaults tab of Settings but never raise it. The same tab picks the durations override forms offer. It also picks the lifetimes offered for API tokens and how early a token's end stands out.

```yaml
overrides:
  longest: 24h
```

A fixed speed still stays within the server's hard limits. A temperature past a handoff limit still hands control to the iDRAC. Overrides survive a restart until they expire. The audit log records every change.

The metrics listener serves Prometheus metrics at `/metrics`. It also serves liveness at `/healthz` and readiness at `/readyz`. `$GPSU_LOG_LEVEL` sets the log level to `trace`, `debug`, `info`, or `warn`. `debug` adds each control tick, and `trace` also adds each IPMI exchange. `$GPSU_LOG_FORMAT` picks `text` or `json` output. Text is colored on a terminal.

Go's profiler, pprof, stays off unless the `profiling` block turns it on:

```yaml
profiling:
  listen: 127.0.0.1:6060
  api: true
```

`listen` serves pprof at `/debug/pprof/` on a listener of its own. It has no sign-in, so keep it on the loopback address. In a container, publish it only to the host's loopback, such as `127.0.0.1:6060:6060`. `api` serves pprof to admins at `/api/v1/debug/pprof/`, and needs the `api` block. pprof never shares the metrics listener.

`gpsu probe` lists a server's sensors with the numbers, names, and entities to select them by. `gpsu handoff` gives fan control back to the iDRAC at once.

`gpsu login` signs the command line in to a running gpsu. It prints a link and a code. Open the link on any device and approve the sign-in there. The identity provider needs a public client for the command line with the device code flow turned on. Its ID goes in the `cli` list of the `api` block. gpsu names that client and its issuer at `GET /auth/cli`, which needs no sign-in. A user signs in with a browser once before the command line works.

`gpsu status` then asks gpsu who controls each server's fans. It also shows the latest readings. `--server` or `$GPSU_SERVER` names another server. A personal API token from My account in `$GPSU_TOKEN` takes the place of a sign-in. `gpsu logout` forgets the sign-in.

`gpsu mode` changes who controls a server's fans. `idrac` hands them to the iDRAC. `fixed` holds a speed. Both last for `--for`, or for the admin's default. `curve` ends the override. `--all idrac` hands every server to the iDRAC at once.

```bash
gpsu login --server https://gpsu.example
gpsu status
gpsu mode r730xd fixed 40 --for 2h
gpsu mode r730xd curve
GPSU_TOKEN=gpsu_... gpsu status --server https://gpsu.example
```

The API serves the override choices at `GET /api/v1/overrides`. `POST /api/v1/servers/hand-all` hands every server to the iDRAC.

Each server's curve has a history of revisions. The configuration file's curve is where every server starts.

| Request | Who | What it does |
|---|---|---|
| `GET /api/v1/servers/{name}/curve` | Anyone signed in | The curve the server runs, its configured curve, and its revisions |
| `PUT /api/v1/servers/{name}/curve` | Admins | Saves `{"curve": [...], "reason": "..."}` as a new revision and runs it |
| `POST /api/v1/servers/{name}/curve/rollback` | Admins | Runs `{"revision": 12}`, or the configured curve for `0` |
| `PUT` and `DELETE /api/v1/servers/{name}/curve/pin` | Admins | Pins the curve so learning leaves it alone, or unpins it |
| `PUT` and `DELETE /api/v1/servers/{name}/curve/learning` | Admins | Turns learning on or off for the server |

A curve never moves the hard limits. They govern every speed it gives.

`gpsu curve` does the same from the command line. `show` and `history` read a server's curve. `export` writes it as YAML in the configuration file's form, and `import` saves such a file as a new revision. `rollback`, `pin`, and `unpin` change which revision runs and whether learning may change it. `learn` and `unlearn` turn learning on or off.

Learning is off for every server until an admin turns it on. It learns only from readings taken while gpsu drove the fans. Observe mode teaches it nothing, and neither does a server without power readings.

Once a day, learning looks for stretches where the fan speed held and the readings settled. From them it estimates how far each fan speed keeps the hottest CPU above the inlet. It then moves each curve point one step toward the slowest speed that keeps the hottest CPU under the target, less the margin. A point without enough evidence stays where it is. A learned curve never leaves the hard limits. Each proposal is a revision by gpsu that says what it changed. The `learning` block sets the target and how far a proposal may go:

```yaml
learning:
  target: 70      # the hottest a CPU should run, in °C
  margin: 3       # how far under the target a prediction must stay
  step: 2         # the most a point moves in one day, in percent
  window: 168h    # how far back the readings reach, at most the raw retention
  minWindows: 3   # the fewest steady stretches a point needs to move
  at: "04:00"     # when learning runs each day
```

### Notifications

gpsu sends notifications through [shoutrrr](https://github.com/nicholas-fedor/shoutrrr), so any service it supports works. Gotify is the main target:

```yaml
notifications:
  services: [gotify]
  targets:
    - name: phone
      urlFile: /run/secrets/gotify-url
      minSeverity: warning
```

| Event | Severity |
|---|---|
| A server hands fan control to the iDRAC for temperature | Critical |
| A server's control loop stops ticking for three intervals | Critical |
| A server's sensors and its handback to the iDRAC both fail | Critical |
| A server's fans were not handed back when gpsu stopped | Critical |
| A server's sensors fail to read twice in a row | Warning |
| A scheduled backup fails | Warning |
| A server recovers from any of the above | Info |
| An override expires | Info |
| gpsu starts or stops | Info |

In observe mode a handoff is a warning that says gpsu would have handed off. Each recovery names the alert and how long it lasted. A blip that clears before the second read is never sent.

A target's `url` is its shoutrrr URL, such as `gotify://gotify.example/<token>?useheader=yes`. `useheader=yes` keeps the token out of proxy logs. The URL holds the target's credentials, so it comes from a file or from Vault like every other secret. `minSeverity` is `info` by default. `services` limits the services targets may use. Every service is allowed when it is unset.

A target may reach private addresses, such as a Gotify server on the local network. `allowPrivateNetworks: false` refuses them. Loopback, link-local, multicast, and unspecified addresses are always refused, so a target cannot reach gpsu's host or a cloud metadata service. gpsu never follows a redirect for a target.

Admins can also add targets in the web UI, beside those from the configuration file. Those need a key to seal their URLs in the database, so a copy of the database holds no usable credential. `keyFile` names a file that holds it, such as `keyFile: /run/secrets/gpsu-notify-key`, and `keyVault` names a key in Vault instead. It needs at least 32 random characters, such as from `openssl rand -base64 48`. Without a key, the web UI shows the targets but cannot change them. To rotate the key, list the old one under `previousKeyFiles`, or under `previousKeyVault` for a key in Vault. gpsu seals each target again under the new key when it starts. A target whose key is gone stays listed but receives nothing until its URL is entered again. The web UI never shows a URL once saved, and the audit log records only each target's name and host.

Admins list targets with `GET /api/v1/notifications` and add one with `POST`, such as `{"name": "phone", "url": "gotify://...", "minSeverity": "warning", "enabled": true}`. `PATCH /api/v1/notifications/{id}` changes one, and an empty `url` keeps the URL it has. `DELETE` removes it. `POST /api/v1/notifications/{id}/test` sends it a test, at most once every 10 seconds. Changes need a browser sign-in. `GET /api/v1/notifications/history` lists the notifications gpsu sent, newest first, with what became of each at each target: sent, failed with the target's reason, held by the rate limit, or dropped. `?before=` pages back from a time, and `?limit=` sets the page size. The history is kept as long as the five-minute summaries and never holds a URL.

Each target has its own queue. A slow or broken target delays no other, and a notification never slows fan control. A target takes a burst of 5 notifications, then at most one every 3 minutes. The next one sent says how many were held back. A failed send is tried once more after 5 seconds.

### Secrets in Vault

gpsu can read its secrets from HashiCorp Vault or OpenBao, with no agent beside it. The `vault` block says how to reach Vault and log in. Each secret's `Vault` setting then names a key of a KV version 2 secret in place of its `File` setting:

```yaml
vault:
  address: https://vault.example:8200
  caFile: /etc/gpsu/vault-ca.pem
  auth:
    method: kubernetes
    role: gpsu
    tokenFile: /var/run/secrets/vault/token
servers:
  - name: r730xd
    host: idrac.example
    username: gpsu
    passwordVault: {mount: secret, path: gpsu/r730xd, key: password}
    template: balanced
```

| Auth `method` | Settings | Suits |
|---|---|---|
| `kubernetes` | `role`, and `tokenFile` with a projected service account token | A pod in Kubernetes |
| `jwt` | `role`, and `tokenFile` with a JWT Vault's JWT auth trusts | A pod, when Vault cannot reach the API server |
| `approle` | `roleID` and `secretIDFile` | A host outside Kubernetes |
| `token` | `tokenFile` with a Vault token, such as one Vault Agent keeps fresh | Development |

gpsu logs in again when two thirds of a token's lease have passed, and never renews a token. So an AppRole secret ID must stay usable for as long as gpsu runs. A secret ID limited to one use, or a response-wrapped one, works only for the first login. `mount` sets where the auth method is mounted when it is not at its default path. `caFile` pins the CA that Vault's certificate must chain to. gpsu then trusts no other CA. An `http://` address needs `allowHTTP: true`, such as for a Vault Agent listener on the loopback address. `namespace` and `timeout` are optional. gpsu never reads `VAULT_` or `BAO_` environment variables.

gpsu keeps its Vault token in memory only, and revokes it when it stops. It logs in again before the token's lease ends, and whenever Vault refuses it. It reads the PostgreSQL URI and the OIDC client secret once at startup, from `uriVault` and `clientSecretVault`. It reads each iDRAC password at every login, so a rotation in Vault reaches the next login. While Vault cannot be reached, gpsu logs in with the last password the iDRAC accepted. A secret that is missing at startup stops gpsu before it touches a fan.

## Supported hardware

gpsu is developed against a PowerEdge R730xd with iDRAC8. It sends Dell's OEM fan commands, which iDRAC7 and iDRAC8 accept. iDRAC9 firmware from 3.30.30.30 onward is reported to reject them.

## License

gpsu is licensed under the [GNU Affero General Public License v3.0 or later](LICENSE.md).

## Contributing

Development commands and repo conventions live in [AGENTS.md](AGENTS.md).

`task dev:up` runs gpsu in observe mode in Docker, beside a collection point for its logs and metrics. Alloy ships its JSON logs to Loki. Prometheus scrapes its metrics, and Grafana shows both at `http://127.0.0.1:3000`. Copy `build/docker/dev/gpsu.example.yaml` to `gpsu.yaml` beside it and set your iDRAC first. Put the iDRAC password in `build/docker/dev/secrets/idrac-password`. Hash a password for the web UI's local admin with `go run . password hash > build/docker/dev/secrets/admin-password-hash`. These all stay out of git. The web UI is at `http://127.0.0.1:8080`. Use that address exactly, since a form posted from `localhost` fails the CSRF check. Every port is published on the loopback address only.
