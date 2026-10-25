<!-- markdownlint-disable -->
<div align="center">

# gpsu

  Fan control for Dell PowerEdge servers over IPMI.<br/><br/>

  [![Go 1.27+](https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat&logo=go)](https://go.dev/)
  [![License](https://img.shields.io/badge/License-AGPL--3.0--or--later-blue.svg)](LICENSE.md)
</div>
<!-- markdownlint-restore -->

gpsu keeps PowerEdge servers quiet by setting their fan speed from their own temperature sensors. It talks to each server's iDRAC over IPMI-over-LAN. It runs anywhere that can reach the iDRAC such as a container in a Kubernetes cluster. It replaces [PowerEdge-shutup](https://github.com/White-Raven/PowerEdge-shutup)'s `fancontrol.sh`.

> [!WARNING]
> gpsu is in early development and has not yet controlled real hardware. Run it with `--observe` beside your existing fan control until it has.

## What it does

- **Hands control back when in doubt.** The iDRAC takes over again whenever gpsu cannot read the sensors. An iDRAC now and then flags a reading unavailable for a moment. gpsu reads such a sensor once more half a second later before it hands off. A stale reading hands control back too. So does gpsu stopping. A temperature past a configured limit runs the fans at their maximum instead. Handing control back needs gpsu to reach and log in to the iDRAC. When it cannot, the fans keep their last speed. The metrics then show the control loop as stale.
- **Learns a quieter curve.** Each server starts from a template curve that adapts over time to hold the CPUs under a target temperature with the least fan noise. You can pin a fixed curve instead. Learning never changes the hard limits.
- **Shows you what is happening.** It has a web UI, Prometheus metrics, and a CLI. Users sign in through your identity provider. They can also sign in to local accounts with a password.
- **Covers several servers.** One instance controls any number of iDRACs. Each one has its own curve and credentials.

## Usage

`gpsu serve` controls every server in its database. Its configuration file is `/etc/gpsu/config.yaml` unless `--config` or `$GPSU_CONFIG` names another. The file says how gpsu starts. It holds no servers. It needs the `api` block to manage servers. It also needs a `seal` key or a `vault` block for their passwords:

```yaml
api:
  publicURL: https://gpsu.example
seal:
  keyFile: /run/secrets/gpsu-seal-key
```

At its first start gpsu prints a setup code in its log. The sign-in page takes the code and makes the admin who owns gpsu. An admin then adds each server under Settings › Servers in the web UI. The `gpsu server` command and the API do the same. Each change reaches the server's controller at once:

```bash
gpsu server add r730xd --host idrac.example --username gpsu --template balanced
gpsu server list
gpsu server test r730xd
```

`gpsu server add` asks for the iDRAC password twice without showing it. Piped input is read instead. No flag takes a password. gpsu seals it in its database with the seal key. `--password-vault [MOUNT:]PATH#KEY` names a key in HashiCorp Vault or OpenBao instead. gpsu then reads the password from Vault at every login. A password rotated in Vault therefore takes effect at the next login without a restart. `gpsu server edit NAME --password` seals a new one. After the iDRAC refuses a login, gpsu waits a minute before it tries again. The wait doubles after each refusal up to 16 minutes. That keeps gpsu clear of the iDRAC's lockout after repeated failed logins. gpsu also keeps the last password the iDRAC accepted. It falls back to that password when Vault cannot be reached. It also tries it once when the iDRAC refuses a new password. A password can change before the iDRAC's does.

Each server starts from a template. The templates are `quiet`, `balanced`, `performance`, and `r730xd-legacy`. `gpsu server show` lists every setting of a server with the flag that sets it. `gpsu server edit` changes them. The value `default` returns a setting to its default. A server's optional settings are:

| Setting | Purpose |
|---|---|
| `hysteresis` | Degrees the control temperature must move before the curve follows it, over the template's own. `r730xd-legacy` has none so it matches the script it replaces. The other templates hold 1 °C. |
| `interval` | The time between control ticks with a default of `5s`. An iDRAC8 refreshes its CPU temperatures and fan speeds every 5 seconds. |
| `limits` | Overrides of the default hard limits field by field |
| `sensors` | The temperature sensors to use in place of the defaults |
| `cipherSuites` | The IPMI cipher suites to propose in order of preference |
| `timeout` | The longest one exchange with the iDRAC may take |
| `privilege` | The iDRAC privilege to log in with: `user`, `operator`, or the default `administrator` |
| `observe` | Decide and record fan speeds without sending them |

The hard limits and their defaults are:

| Limit | Default | Purpose |
|---|---|---|
| `minPercent` | `10` | The slowest fan speed gpsu sets |
| `maxPercent` | `100` | The fastest fan speed gpsu sets |
| `maxFallPerMinute` | `30` | The most the fan speed falls in a minute in percent. Rises are never limited. |
| `reassertEvery` | `1m` | How often gpsu sends the current command again |
| `handoffHold` | `2m` | The least time control stays with the iDRAC or the fans stay at their maximum |
| `handoffAfter` | `1m` | How long the fans run below 100 % at their maximum before a temperature still rising goes to the iDRAC. `0s` hands off at once. |
| `returnMargin` | `3` | How many degrees below its limit the control temperature must fall before the curve takes over again |

A temperature at its limit runs the fans at `maxPercent` at once. The limits cover the control temperature, the inlet, and the exhaust. The fans stay at the maximum at least for `handoffHold`. The curve takes over again once the control temperature is `returnMargin` below its limit. The iDRAC's own algorithm can run the fans slower than gpsu's maximum. That is why gpsu tries the maximum first. With `maxPercent` at 100 a temperature never goes to the iDRAC. The iDRAC cannot run the fans faster. The CPUs still slow themselves down at their own limit. With a lower `maxPercent`, a temperature further past its limit after `handoffAfter` at the maximum goes to the iDRAC. A failed or missing reading still hands off at once.

The iDRAC user needs the Administrator privilege for IPMI over LAN. Fan commands require it. A server in observe mode only reads its sensors. The IPMI specification lets the User privilege read sensors. Its iDRAC account should therefore need only that. Set `--privilege user` for it. This has not been confirmed on iDRAC firmware yet. If sensor reads fail with an insufficient privilege, use `operator`. gpsu refuses a lower privilege for a server it controls.

gpsu keeps its readings and an audit log in a database. It keeps every tick's readings for two weeks. Five-minute summaries of them last 400 days. Readings cover each temperature sensor, each fan, and the power draw. They also record the speed the policy chose and the speed gpsu set. Each tick notes how long reading took. The `store` block sets `rawRetention` and `rollupRetention`. It also picks the database:

- SQLite is the default. It keeps a local file at `path`. That defaults to `/var/lib/gpsu/gpsu.db`. The file needs local block storage such as a ReadWriteOnce volume. SQLite's write-ahead log does not work on network file systems.
- PostgreSQL needs `driver: postgres`. It reads its connection URI from `uriFile` or `uriVault`. `uriFile` may name the `uri` key of a CloudNativePG application secret. gpsu then keeps no state on its own volume.

gpsu backs up what admins set up every day at 03:00 and keeps the newest 14.

| A backup holds | It leaves out |
|---|---|
| Users and their preferences | Readings |
| Settings | Sessions and logins |
| Dashboards | Overrides |
| API tokens | The audit log |
| Curve revisions | |
| Servers with their sealed passwords | |

The `backups` block changes where they go and when:

```yaml
backups:
  dir: /var/lib/gpsu/backups
  at: "03:00"
  keep: 14
```

`at: "off"` turns the daily backup off. Admins manage backups on the Backups tab of Settings. A restore starts from a listed backup or an uploaded file. It shows what would change and lets the admin choose what to restore. A backup made before gpsu kept curves or servers leaves them as they are. Every restore first backs up the state it replaces. So does every upgrade of gpsu that changes the database. When that backup cannot be written, gpsu does not start and leaves the database as it was.

Restoring the servers replaces every server with the backup's. Only a server whose settings or password differ restarts its controller. That server's fans go to the iDRAC for a moment. The others keep running. The servers start unchosen when gpsu has some. Each sealed password stays sealed under the key that sealed it. It opens only while that key is the seal key or a previous one. A server whose key is gone needs its password again with `gpsu server edit NAME --password`.

The `api` block turns on the JSON API and browser sign-in. Users sign in to local accounts. They can also sign in through an OpenID Connect provider:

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
```

gpsu keeps the identity provider in its database. Browsers sign in through its confidential web client. Its redirect URI is `<publicURL>/auth/callback`. The provider's `name` labels its button on the sign-in page. That button sits beside the local password form.

Admins set, change, or remove the provider under Settings › Sign-in. `gpsu provider` and `/api/v1/provider` do the same. A personal API token works for both. Each change reaches sign-in at once. gpsu checks that each issuer answers before it saves anything. The client secret is encrypted with the seal key. `--client-secret-vault` names it in Vault instead. gpsu never shows it again. A change to the groups mapped to a role takes effect at each user's next sign-in. A new issuer signs out every user of the provider and ends their tokens. So does removing the provider. Their subjects come from the old provider. Someone at a new provider could otherwise sign in as one of them. Local accounts keep their logins. The web UI asks to confirm a new issuer or a removal. `gpsu provider set` needs `--yes` for a new issuer. `gpsu provider remove` needs it too.

The `oidc` and `roles` blocks are imported once. The first time gpsu starts with its database, it copies the provider into it. A client secret from a file is encrypted with the seal key. Without a seal key, gpsu doesn't start. A client secret named in Vault stays named in Vault. gpsu reads it at each start. A provider the database already has stays as it is. gpsu ignores both blocks after that. It logs a warning at each start until they are removed.

A local account signs in with a username and password at `/auth/login`. It needs no identity provider. Local sign-in is always on. Local accounts suit a homelab without a provider. They also keep an admin able to sign in while the provider is down. gpsu keeps them in its database. Admins add them on the Users page. A username has lowercase letters, digits, dots, dashes, and underscores. Its subject in gpsu is `local:<username>`. No identity provider may claim that subject. A local account's role is the one set on its page. A password has at least 15 characters.

Adding an account gives a one-time setup link. gpsu shows it once. It works for 24 hours. The new user opens it and sets a password. That signs them in. An admin can make a reset link on the user's page. The old password works until the link is used. Using it ends every other login and token of the user. A user changes their own password on My account. That ends their other logins. gpsu keeps only each link's SHA-256 and each password's Argon2id hash. Backups carry the accounts with their hashes. A restored account keeps its password.

Accounts listed under `api.local.users` are imported once. The first time gpsu starts with its database, it copies each account into it. Each account keeps its username and password. Its role becomes the one set in gpsu. An account the database already has stays as it is. gpsu ignores the list after that. It logs a warning at each start until the list is removed. Manage the accounts on the Users page from then on. Changing a hash file or a hash in Vault no longer changes a password.

```yaml
api:
  local:
    users:
      - username: breakglass
        role: admin
        passwordHashFile: /run/secrets/gpsu/breakglass-hash
```

`passwordHashFile` names a file that holds an Argon2id hash of the password. The file never holds the password itself. `passwordHashVault` names a key in Vault instead. `gpsu password hash` makes the hash. At a terminal it asks for the password twice without showing it. Otherwise it reads the first line of standard input.

After five failed sign-ins in a row, a username waits 30 seconds before its next attempt. After that the wait doubles after each failure up to 15 minutes. Unknown usernames wait the same way. They also take as long to refuse as known ones. Neither the wait nor the timing therefore reveals which usernames exist. The log names a refused username only when it names an account. A mistyped username may be a password. Behind a reverse proxy, `trustedProxies` lists the proxy addresses whose `X-Forwarded-For` header gpsu trusts to name the client.

gpsu records each user at their first browser sign-in. The `roles` block maps the identity provider's `groups` claim to the role a user starts with:

| Role | What it may do |
|---|---|
| Viewer | See status and history |
| Operator | Everything a viewer may do plus overriding fans |
| Admin | Everything an operator may do plus managing users and reading the audit log |

An admin can set a different role for a user in gpsu. That role wins over their groups. An admin can also disable a user. Every change applies to the user's next request. gpsu refuses any change that would leave no enabled admin.

Each role also has capabilities such as building dashboards or creating API tokens. Viewers and operators start locked down. Viewers see shared dashboards and chart the last 24 hours. Operators also build their own dashboards and chart 30 days. Admins turn capabilities on or off for viewers and operators at `/api/v1/access`. Admins always have every capability. gpsu checks capabilities on every request. The API therefore refuses whatever the web UI hides.

Command-line tools sign in with the device flow through the public `cli` clients. They send their access tokens as bearer tokens. A user must have signed in with a browser at least once first. A local account's command-line tools use a personal API token in `GPSU_TOKEN` instead.

Users whose role may create personal API tokens can make them for scripts. An operator's token only reads unless an admin lets it act with the operator role. An admin's tokens act with the admin role. A token's secret is shown once. A token expires within a year. It cannot create tokens or change users.

Users can see and end each of their logins. Signing out everywhere ends every login and token issued before it.

The web UI is at the API's public URL. Its Overview draws a dashboard of widgets. A widget charts readings or shows a value. Others show who controls the fans or list recent events. Every page works with plain links and forms. A signed-out browser is sent to sign in and then brought back.

The API serves these routes under `/api/v1`:

| Route | Serves |
|---|---|
| `/me` | The caller |
| `/servers` and `/servers/{name}` | Each server's state |
| `/servers/{name}/history` | A server's readings over a span that defaults to the last hour |
| `/servers/{name}/series` | The series a server can chart |
| `/readings?series=1,2&from=…&to=…&points=300` | Readings of chosen series |
| `/events` | The live event stream |
| `/dashboards` | The dashboards a user may see |
| `/access` | Each role's capabilities for admins |
| `/settings/servers` | Each server's settings for admins |
| `/settings/dashboards` | Which built-in dashboards everyone sees and where they start for admins |
| `/notifications` | The notification targets for admins when the notifications block is set |
| `/audit` | The audit log for admins |
| `/users` | Every user for admins |
| `/users/{subject}` | One user where `me` stands for the caller |

Each user also has `logins`, `sign-out`, `preferences`, and `tokens` routes under `/users/{subject}`. Preferences hold the user's display choices such as the themes, the temperature unit, and the time zone. They also pick the start dashboard, the default chart range, and live updates. Only that user sees them.

An operator can override a server with `PUT /api/v1/servers/{name}/override`. A fixed speed sends `{"kind": "fixed", "percent": 40, "duration": "2h"}`. Handing control to the iDRAC sends `{"kind": "auto", "duration": "30m"}`. `DELETE` ends an override early. An admin can also let viewers hand a server to the iDRAC. The Overview can hand every server to the iDRAC at once. That lasts an hour unless an admin picks another duration.

An override lasts up to a day. The `overrides` block sets another limit from `1h` to `168h`. Admins may lower it on the Defaults tab of Settings but never raise it. The same tab picks the durations override forms offer. It also picks the lifetimes offered for API tokens and how early a token's end stands out.

```yaml
overrides:
  longest: 24h
```

A fixed speed still stays within the server's hard limits. A temperature past a limit still runs the fans at their maximum. Overrides survive a restart until they expire. The audit log records every change.

The metrics listener serves Prometheus metrics at `/metrics`. It also serves liveness at `/healthz` and readiness at `/readyz`. `$GPSU_LOG_LEVEL` sets the log level to `trace`, `debug`, `info`, or `warn`. `debug` adds each control tick. `trace` also adds each IPMI exchange. `$GPSU_LOG_FORMAT` picks `text` or `json` output. Text is colored on a terminal.

Go's profiler pprof stays off unless the `profiling` block turns it on:

```yaml
profiling:
  listen: 127.0.0.1:6060
  api: true
```

`listen` serves pprof at `/debug/pprof/` on a listener of its own. It has no sign-in. Keep it on the loopback address. In a container, publish it only to the host's loopback with a mapping such as `127.0.0.1:6060:6060`. `api` serves pprof to admins at `/api/v1/debug/pprof/`. It needs the `api` block. pprof never shares the metrics listener.

`gpsu probe` lists a server's sensors with the numbers, names, and entities to select them by. `gpsu handoff` gives fan control back to the iDRAC at once.

`gpsu login` signs the command line in to a running gpsu. It prints a link and a code. Open the link on any device and approve the sign-in there. The identity provider needs a public client for the command line with the device code flow turned on. Its ID goes in the `cli` list of the `api` block. gpsu names that client and its issuer at `GET /auth/cli`. That route needs no sign-in. A user signs in with a browser once before the command line works.

`gpsu status` then asks gpsu who controls each server's fans. It also shows the latest readings. `--server` or `$GPSU_SERVER` names another server. A personal API token from My account in `$GPSU_TOKEN` takes the place of a sign-in. `gpsu logout` forgets the sign-in.

`gpsu mode` changes who controls a server's fans. `idrac` hands them to the iDRAC. `fixed` holds a speed. Both last for `--for`. Without it they last for the admin's default. `curve` ends the override. `--all idrac` hands every server to the iDRAC at once.

```bash
gpsu login --server https://gpsu.example
gpsu status
gpsu mode r730xd fixed 40 --for 2h
gpsu mode r730xd curve
GPSU_TOKEN=gpsu_... gpsu status --server https://gpsu.example
```

The API serves the override choices at `GET /api/v1/overrides`. `POST /api/v1/servers/hand-all` hands every server to the iDRAC.

Each server's curve has a history of revisions. Its template's curve is where each server starts.

| Request | Who | What it does |
|---|---|---|
| `GET /api/v1/servers/{name}/curve` | Anyone signed in | The curve the server runs, its template's curve, and its revisions |
| `PUT /api/v1/servers/{name}/curve` | Admins | Saves `{"curve": [...], "reason": "..."}` as a new revision and runs it |
| `POST /api/v1/servers/{name}/curve/rollback` | Admins | Runs `{"revision": 12}` or the template's curve for `0` |
| `PUT` and `DELETE /api/v1/servers/{name}/curve/pin` | Admins | `PUT` pins the curve so learning leaves it alone and `DELETE` unpins it |
| `PUT` and `DELETE /api/v1/servers/{name}/curve/learning` | Admins | Turns learning on or off for the server |

A curve never moves the hard limits. They govern every speed it gives.

`gpsu curve` does the same from the command line. `show` and `history` read a server's curve. `export` writes it as YAML. `import` saves such a file as a new revision. `rollback`, `pin`, and `unpin` change which revision runs and whether learning may change it. `learn` and `unlearn` turn learning on or off.

Learning is off for every server until an admin turns it on. It learns only from readings taken while gpsu drove the fans. Observe mode teaches it nothing. Neither does a server without power readings.

Once a day, learning looks for stretches where the fan speed held and the readings settled. From them it estimates how far each fan speed keeps the hottest CPU above the inlet. It then moves each curve point one step toward the slowest speed that keeps the hottest CPU under the target minus the margin. A point without enough evidence stays where it is. A learned curve never leaves the hard limits. Each proposal is a revision by gpsu that says what it changed. The `learning` block sets the target and how far a proposal may go:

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

gpsu sends notifications through [shoutrrr](https://github.com/nicholas-fedor/shoutrrr). Any service it supports works. Gotify is the main target:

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
| A server runs its fans at the maximum for temperature | Critical |
| A server hands fan control to the iDRAC for temperature | Critical |
| A server's control loop stops ticking for three intervals | Critical |
| A server's sensors fail and its fans can't be handed back to the iDRAC | Critical |
| A server's fans were not handed back when gpsu stopped | Critical |
| A server's sensors fail to read twice in a row | Warning |
| A scheduled backup fails | Warning |
| A server recovers from any of the above | Info |
| An override expires | Info |
| gpsu starts or stops | Info |

In observe mode a handoff or a maximum speed is a warning that says gpsu would have done it. Each recovery names the alert and how long it lasted. A blip that clears before the second read is never sent.

A target's `url` is its shoutrrr URL such as `gotify://gotify.example/<token>?useheader=yes`. `useheader=yes` keeps the token out of proxy logs. The URL holds the target's credentials. It therefore comes from a file or from Vault like every other secret. `minSeverity` is `info` by default. `services` limits the services targets may use. Every service is allowed when it is unset.

A target may reach private addresses such as a Gotify server on the local network. `allowPrivateNetworks: false` refuses them. Loopback, link-local, multicast, and unspecified addresses are always refused. A target therefore cannot reach gpsu's host or a cloud metadata service. gpsu never follows a redirect for a target.

Admins can also add targets in the web UI beside those from the configuration file. gpsu seals their URLs in the database with a key from the `seal` block. A copy of the database then holds no usable credential. `keyFile` names a file that holds it such as `seal: {keyFile: /run/secrets/gpsu-seal-key}`. `keyVault` names a key in Vault instead. It needs at least 32 random characters. `openssl rand -base64 48` makes a suitable key. Without a key, the web UI shows the targets but cannot change them. To rotate the key, list the old one under `previousKeyFiles`. List an old key in Vault under `previousKeyVault` instead. gpsu seals each secret again under the new key when it starts. A target whose key is gone stays listed but receives nothing until its URL is entered again. The web UI never shows a URL once saved. The audit log records only each target's name and host.

Admins list targets with `GET /api/v1/notifications` and add one with `POST`. One example body is `{"name": "phone", "url": "gotify://...", "minSeverity": "warning", "enabled": true}`. `PATCH /api/v1/notifications/{id}` changes one. An empty `url` keeps the URL it has. `DELETE` removes it. `POST /api/v1/notifications/{id}/test` sends it a test at most once every 10 seconds. Changes need a browser sign-in. `GET /api/v1/notifications/history` lists the notifications gpsu sent. The newest comes first. Each shows what became of it at each target. The outcomes are sent, failed with the target's reason, held by the rate limit, and dropped. `?before=` pages back from a time. `?limit=` sets the page size. The history is kept as long as the five-minute summaries and never holds a URL.

Each target has its own queue. A slow or broken target delays no other. A notification never slows fan control. A target takes a burst of 5 notifications. After that it takes at most one every 3 minutes. The next one sent says how many were held back. A failed send is tried once more after 5 seconds.

### Themes

Each user picks a mode on My account. The mode is System, Light, or Dark. Each user also picks a light theme and a dark theme. System follows the device's setting. Until a user picks, the site's defaults apply. Admins set those on the Themes tab of Settings.

gpsu ships its own two themes and 25 popular ones. Among them are GitHub, Dracula, Catppuccin, Solarized, Nord, Gruvbox, Tokyo Night, and VS Code's Dark Modern and Light Modern. Each bundled theme's info tip names its author and license. [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) holds each license in full.

A theme is a palette of 15 colors. gpsu derives every other color from it. It then raises any color that falls short of WCAG 2.2 contrast. Text needs 4.5:1. Borders and chart lines need 3:1. Admins duplicate a theme to change it. The editor sets the palette and can set any of the 38 tokens by hand. gpsu checks a token set by hand but never changes it. Export writes a theme as a gpsu theme file. Import reads gpsu themes and VS Code color themes. It also reads color schemes from Windows Terminal, iTerm2, and Ghostty. gpsu shows what it read and what it raised before it keeps an import. Added themes go into backups with the settings.

### Secrets in Vault

gpsu can read its secrets from HashiCorp Vault or OpenBao. It needs no agent beside it. The `vault` block says how to reach Vault and log in. Each secret's `Vault` setting then names a key of a KV version 2 secret in place of its `File` setting:

```yaml
vault:
  address: https://vault.example:8200
  caFile: /etc/gpsu/vault-ca.pem
  auth:
    method: kubernetes
    role: gpsu
    tokenFile: /var/run/secrets/vault/token
store:
  driver: postgres
  uriVault: {mount: secret, path: gpsu/database, key: uri}
```

A server names its iDRAC password in Vault with `gpsu server add NAME --password-vault gpsu/r730xd#password`.

| Auth `method` | Settings | Suits |
|---|---|---|
| `kubernetes` | `role` and `tokenFile` with a projected service account token | A pod in Kubernetes |
| `jwt` | `role` and `tokenFile` with a JWT Vault's JWT auth trusts | A pod when Vault cannot reach the API server |
| `approle` | `roleID` and `secretIDFile` | A host outside Kubernetes |
| `token` | `tokenFile` with a Vault token such as one Vault Agent keeps fresh | Development |

gpsu logs in again when two thirds of a token's lease have passed. It never renews a token. An AppRole secret ID must therefore stay usable for as long as gpsu runs. A secret ID limited to one use works only for the first login. So does a response-wrapped one. `mount` sets where the auth method is mounted when it is not at its default path. `caFile` pins the CA that Vault's certificate must chain to. gpsu then trusts no other CA. An `http://` address such as a Vault Agent listener on the loopback address needs `allowHTTP: true`. `namespace` and `timeout` are optional. gpsu never reads `VAULT_` or `BAO_` environment variables.

gpsu keeps its Vault token in memory only. It revokes the token when it stops. It logs in again before the token's lease ends. It also logs in again whenever Vault refuses the token. It reads the PostgreSQL URI and the OIDC client secret from `uriVault` and `clientSecretVault` once at startup. It reads each iDRAC password at every login. A rotation in Vault therefore reaches the next login. While Vault cannot be reached, gpsu logs in with the last password the iDRAC accepted. A secret in the configuration file that is missing at startup stops gpsu before it touches a fan. gpsu cannot log in to a server whose password is missing. That server's iDRAC keeps control of its fans.

## Supported hardware

gpsu is developed against a PowerEdge R730xd with iDRAC8. It sends Dell's OEM fan commands. iDRAC7 and iDRAC8 accept them. iDRAC9 firmware from 3.30.30.30 onward is reported to reject them.

## License

gpsu is licensed under the [GNU Affero General Public License v3.0 or later](LICENSE.md).

## Contributing

Development commands and repo conventions live in [AGENTS.md](AGENTS.md).

The documentation site lives in `docs/`. `task docs:serve` previews it at `http://localhost:1313`. `task docs` regenerates its CLI reference.

`task dev:up` runs gpsu in observe mode in Docker. A collection point for its logs and metrics runs beside it. Alloy ships its JSON logs to Loki. Prometheus scrapes its metrics. Grafana shows both at `http://127.0.0.1:3000`. Copy `build/docker/dev/gpsu.example.yaml` to `gpsu.yaml` beside it first. Make a seal key with `openssl rand -base64 48 > build/docker/dev/secrets/seal-key`. Hash a password for the web UI's local admin with `go run . password hash > build/docker/dev/secrets/admin-password-hash`. These all stay out of git. The web UI is at `http://127.0.0.1:8080`. Use that address exactly. A form posted from `localhost` fails the CSRF check. Every port is published on the loopback address only.
