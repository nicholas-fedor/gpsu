---
title: API
description: The JSON API under /api/v1 and its live event stream
weight: 5
type: docs
cascade:
  type: docs
---

gpsu serves a JSON API under `/api/v1` at the same address as the web UI. [Sign-In and the API](/configuration/sign-in/) describes both.

## Authentication

| Credential | Source |
| --- | --- |
| Browser session | Browser sign-in |
| Identity provider access token (bearer) | [`gpsu login`](/usage/command-line/#sign-in) |
| Personal API token (bearer) | **My account** |

- A browser session also needs its CSRF token to make changes.
- A caller can do through the API only what their role and [capabilities](/configuration/sign-in/#capabilities) allow in the web UI.
- A [read-only personal API token](/configuration/sign-in/#command-line-and-api-tokens) can't change anything.

### Changes a personal API token can't make

gpsu answers `403` when a personal API token tries to change or test any of these:

- Users and their logins
- Personal API tokens
- Each role's capabilities
- Notification targets and delivery rules

Use a browser session instead. Identity provider users can also use a `gpsu login` token. [Transferring ownership](/configuration/sign-in/#hand-over-ownership) always needs a browser session, because the owner has a local account.

## Routes

Paths are relative to `/api/v1`.

| Route | Serves | Who |
| --- | --- | --- |
| `/me` | The signed-in user and their role | Anyone signed in |
| `/servers`, `/servers/{name}` | Each server's state | Anyone signed in |
| `/servers/{name}/history` | A server's readings over a time range. The default range is the last hour. It starts no earlier than the role's charts reach. | Roles with **Chart temperatures, fans, and power** (`chartReadings`) |
| `/servers/{name}/series` | The series of a server that the caller's role may chart | Anyone signed in |
| `/readings?series=1,2&from=…&to=…&points=300` | Readings for the series you name. They start no earlier than the role's charts reach. | Roles that may chart every series named |
| `/events` | The live event stream. Each reading is an event named `sample`. The latest one can come again when the server's `handoffDue` changes. | Anyone signed in |
| `/dashboards` | The dashboards the caller may see | Anyone signed in |
| `/users` | Every user | Admins |
| `/users/{subject}` | One user. `me` stands for the caller. | That user and admins |
| `/access` | Each role's capabilities | Admins |
| `/provider` | The identity provider | Admins |
| `/settings/servers` | Each server's settings | Admins |
| `/settings/dashboards` | Which built-in dashboards appear and the default start page | Admins |
| `/settings/backups` | When the daily backup runs and how many backups stay | Admins |
| `/settings/history` | How long each reading and each five-minute summary stays | Admins |
| `/settings/learning` | How curves learn from readings | Admins |
| `/settings/sign-in-limits` | How long a browser stays signed in, how failed sign-ins slow down, and who needs a second factor | Admins |
| `/notifications` | Notification targets | Admins |
| `/audit` | The audit log | Admins |

### User routes

`me` stands for the caller's subject. The only change a [personal API token](#changes-a-personal-api-token-cant-make) can make here is to preferences.

| Request | Body | Effect | Who |
| --- | --- | --- | --- |
| `PATCH /api/v1/users/{subject}` | `{"role": "operator", "disabled": false}` | Changes the user's role or disables the user. A field left out stays as it is. | Admins |
| `POST /api/v1/users/{subject}/owner` | | [Transfers ownership](/configuration/sign-in/#hand-over-ownership) to the user | The owner |
| `GET /api/v1/users/{subject}/logins` | | Lists the user's logins | That user and admins |
| `DELETE /api/v1/users/{subject}/logins/{id}` | | Ends one login | That user and admins |
| `POST /api/v1/users/{subject}/sign-out` | | Ends the user's logins. Their personal API tokens stop working too. | That user and admins |
| `GET /api/v1/users/{subject}/tokens` | | Lists the user's personal API tokens | That user and admins |
| `POST /api/v1/users/{subject}/tokens` | `{"name": "backup script", "duration": "720h"}` | Creates a token. Only this response holds its secret. | That user, if their role has **Create API tokens** (`createTokens`) |
| `DELETE /api/v1/users/{subject}/tokens/{id}` | | Deletes a token | That user and admins |
| `GET /api/v1/users/{subject}/preferences` | | Reads the user's [preferences](#preferences) | That user |
| `PUT /api/v1/users/{subject}/preferences` | The preferences as `GET` returns them | Replaces the preferences | That user |

[The owner's](/configuration/sign-in/#the-owner) account is protected:

| Status | Change |
| --- | --- |
| `403` | Another admin ends the owner's logins or deletes their tokens. |
| `409` | Anyone demotes or disables the owner. The owner has to transfer ownership first. |

### Preferences

| Field | Values |
| --- | --- |
| `mode` | `light`, `dark`, or `system`. Empty means the site's default. |
| `lightTheme` | The ID of the theme for light pages. Empty means the site's default. |
| `darkTheme` | The ID of the theme for dark pages. Empty means the site's default. |
| `temperature` | `celsius` or `fahrenheit` |
| `clock` | `24h` or `12h` |
| `timeZone` | An IANA time zone such as `Europe/Berlin`. Empty follows the browser. |
| `startDashboard` | The ID of the dashboard the Overview opens. Empty means the site's default. |
| `defaultRange` | The time range a new chart starts with: `1h`, `6h`, `24h`, `7d`, `30d`, `1y`, or `all` |
| `live` | `true` updates readings as they arrive. |

### Dashboard settings

`GET /api/v1/settings/dashboards` reads the dashboard settings. `PUT` replaces them with a body like this:

```json
{"hidden": ["default-7d"], "start": ""}
```

| Field | Values |
| --- | --- |
| `hidden` | Built-in dashboards to hide. The IDs are `default-1h`, `default-6h`, `default` (24 hours), and `default-7d`. At least one must stay visible. |
| `start` | The default start page. Empty means the 24-hour built-in dashboard. It can also name a shared dashboard. A user's own start page takes precedence. |

### Backup settings

`GET /api/v1/settings/backups` reads when the daily backup runs and how many backups stay. `PUT` replaces them with a body like this:

```json
{"daily": true, "at": "03:00", "keep": 14}
```

| Field | Values |
| --- | --- |
| `daily` | `true` runs the daily backup |
| `at` | The time of day such as `03:00`, in gpsu's local time zone |
| `keep` | How many backups stay: 3, 7, 14, 30, 60, or 90 |

### History retention

`GET /api/v1/settings/history` reads how long the history stays. `PUT` replaces it with a body like this:

```json
{"raw": "336h", "rollup": "9600h"}
```

| Field | Values |
| --- | --- |
| `raw` | How long each reading stays: `24h`, `72h`, `168h`, `336h`, `720h`, `1440h`, or `2160h` |
| `rollup` | How long each five-minute summary stays: `2160h`, `4320h`, `9600h`, `17520h`, or `43800h` |

### Learning settings

`GET /api/v1/settings/learning` reads how curves learn. `PUT` replaces the settings with a body like this:

```json
{"target": 70, "margin": 3, "step": 2, "windowDays": 7, "minWindows": 3, "at": "04:00"}
```

[Learning](/configuration/learning/#settings) lists each default and range.

### Sign-in limits

`GET /api/v1/settings/sign-in-limits` reads the limits. `set` holds what an admin set. `inForce` holds every limit with its defaults filled in. `PUT` replaces what is set with a body like this. `DELETE` returns every limit to its default.

```json
{"idleTimeout": "2h", "failures": 3, "requireSecondFactor": true}
```

| Field | Values |
| --- | --- |
| `idleTimeout`, `sessionLength`, `firstWait`, `longestWait` | Durations such as `12h`. Leave one out to use its default. |
| `failures` | Failed sign-ins in a row before a wait. Leave it out to use its default. |
| `requireSecondFactor` | `true` makes every local account add an authenticator app. Leave it out to require one of admins only. |

[Sign-in limits](/configuration/sign-in/#sign-in-limits) lists each default and range.

## Overrides

Operators and admins can set overrides. Admins can also let viewers hand off to the iDRAC. [Overrides](/usage/overrides/) describes each kind.

| Request | Body | Effect |
| --- | --- | --- |
| `PUT /api/v1/servers/{name}/override` | `{"kind": "fixed", "percent": 40, "duration": "2h"}` | Holds a fixed speed |
| `PUT /api/v1/servers/{name}/override` | `{"kind": "auto", "duration": "30m"}` | Hands off the fans to the iDRAC |
| `DELETE /api/v1/servers/{name}/override` | | Ends the override early |
| `POST /api/v1/servers/hand-all` | | Hands off every server's fans to the iDRAC for the **Hand off all duration** |
| `GET /api/v1/overrides` | | Lists the durations an override can use, its default, and its longest |

## Curves

Anyone signed in can read a curve. Only admins can change one.

| Request | Body | Effect |
| --- | --- | --- |
| `GET /api/v1/servers/{name}/curve` | | The running curve, the template curve, and the revisions |
| `PUT /api/v1/servers/{name}/curve` | `{"curve": [...], "reason": "..."}` | Saves a new revision and runs it |
| `POST /api/v1/servers/{name}/curve/rollback` | `{"revision": 12}` | Runs that revision. Revision `0` runs the template curve. |
| `PUT /api/v1/servers/{name}/curve/pin` | | Pins the curve. Learning can't change a pinned curve. |
| `DELETE /api/v1/servers/{name}/curve/pin` | | Unpins it |
| `PUT /api/v1/servers/{name}/curve/learning` | | Turns learning on |
| `DELETE /api/v1/servers/{name}/curve/learning` | | Turns learning off |

## Servers

Admins manage servers under `/api/v1/settings/servers`. Each change reaches the server's fan control at once.

| Request | Effect |
| --- | --- |
| `GET /api/v1/settings/servers` | Lists each server's settings and whether its fan control is running. A server that didn't start includes the reason. |
| `POST /api/v1/settings/servers` | Adds a server and starts fan control for it |
| `GET /api/v1/settings/servers/{name}` | Shows one server's settings |
| `PUT /api/v1/settings/servers/{name}` | Replaces a server's settings and restarts its fan control |
| `DELETE /api/v1/settings/servers/{name}` | Hands off the server's fans to the iDRAC and removes it |
| `POST /api/v1/settings/servers/{name}/test` | Reads the server's sensors from its iDRAC and marks the ones gpsu uses |

`POST` and `PUT` take a body like this:

```json
{"settings": {...}, "password": "..."}
```

- `settings` holds the fields the [Servers](/configuration/servers/) page describes.
- gpsu stores `password` encrypted with the seal key.
- Leave out `password` when `settings` names `passwordVault`.
- A `PUT` without `password` keeps the stored password.
- Responses never include a password.
- A server's name can't change.

> [!IMPORTANT]
> A `502` from a `PUT` or `DELETE` means that the change took effect but the iDRAC didn't take the fans back. They may be stuck at their last speed. The body says what to check.
>
> gpsu [keeps trying to hand off the fans](/configuration/servers/#if-the-idrac-doesnt-take-the-fans), even after a `DELETE`. For a removed server or an earlier iDRAC address, it tries until the iDRAC takes the fans or gpsu stops. It also stops trying once another iDRAC answers at that address.

### Test responses

A test uses the iDRAC session that fan control already holds. It never opens a second session. It also respects the wait after a refused login.

| Status | Meaning |
| --- | --- |
| `200` | The test ran. The body lists the sensors. |
| `409` | Fan control isn't running for the server. The body gives the reason. |
| `502` | gpsu couldn't read the iDRAC. The body says why and what to check. |
| `503` | The server is waiting after a refused login. The body says when gpsu will try again. |

## Notifications

Admins manage notification targets under `/api/v1/notifications`. Each target is one Shoutrrr URL. A [personal API token](#changes-a-personal-api-token-cant-make) can only read these routes.

| Request | Effect |
| --- | --- |
| `GET /api/v1/notifications` | Lists targets |
| `POST /api/v1/notifications` | Adds a target |
| `PATCH /api/v1/notifications/{id}` | Changes a target. An empty `url` keeps the current one. |
| `DELETE /api/v1/notifications/{id}` | Removes a target |
| `POST /api/v1/notifications/test` | Sends a test notification to a URL before it's saved. The body is `{"name": "phone", "url": "<Shoutrrr URL>"}`. |
| `POST /api/v1/notifications/{id}/test` | Sends a test notification to a saved target. A body with a `url` tests that URL in place of the saved one. |
| `GET /api/v1/notifications/history` | Lists sent notifications, newest first |
| `GET /api/v1/notifications/policy` | Reads the delivery rules |
| `PUT /api/v1/notifications/policy` | Replaces the delivery rules |

A target looks like this:

```json
{"name": "phone", "url": "<Shoutrrr URL>", "minSeverity": "warning", "enabled": true}
```

A test answers with:

| Status | Meaning |
| --- | --- |
| `204` | The target accepted the test. |
| `400` | The URL is missing, doesn't read, or breaks the delivery rules. |
| `429` | The test came within 10 seconds of the last one. Each saved target and each admin's unsaved URLs count apart. |
| `502` | The target refused the test. The body says why. It never holds the URL. |

The delivery rules look like this. Leave `services` out to allow every service.

```json
{"allowPrivate": true, "services": ["gotify", "ntfy"]}
```

### History

Each history entry has an `outcome` for every target:

| `outcome` | Meaning |
| --- | --- |
| `pending` | The notification is queued for the target. |
| `sent` | The target accepted it. |
| `failed` | The target refused it or didn't answer. `reason` says why. |
| `held` | The target's rate limit delayed it. |
| `dropped` | The target's queue was full. |

- `?before=` returns entries older than a time.
- `?limit=` sets the page size.

gpsu keeps history as long as it keeps five-minute reading summaries. [Storage and Backups](/configuration/storage/) sets that retention. History never stores a target's URL.
