---
title: API
description: The JSON API under /api/v1 and its live event stream
weight: 5
type: docs
cascade:
  type: docs
---

The `api` block serves the JSON API under `/api/v1` beside the web UI. [Sign-in and the API](/configuration/sign-in/) shows how to turn it on.

## Authentication

A request carries a browser session or a bearer token. The bearer token is an identity provider's access token from the [command line's sign-in](/usage/command-line/#signing-in) or a personal API token. A change made with a browser session also needs the session's CSRF token. Every request is checked against the caller's role and capabilities. The API therefore refuses whatever the web UI hides.

## Routes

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

`GET` and `PUT /api/v1/settings/dashboards` read and replace how the site offers dashboards, such as `{"hidden": ["default-7d"], "start": ""}`. `hidden` names the built-in dashboards no one sees: `default-1h`, `default-6h`, `default`, and `default-7d`. `start` names the dashboard everyone starts on. It is empty for the last 24 hours. It may also name a shared dashboard.

## Overrides

An operator can override a server with `PUT /api/v1/servers/{name}/override`. A fixed speed sends `{"kind": "fixed", "percent": 40, "duration": "2h"}`. Handing control to the iDRAC sends `{"kind": "auto", "duration": "30m"}`. `DELETE` ends an override early. An admin can also let viewers hand a server to the iDRAC. The Overview can hand every server to the iDRAC at once. That lasts an hour unless an admin picks another duration.

The API serves the override choices at `GET /api/v1/overrides`. `POST /api/v1/servers/hand-all` hands every server to the iDRAC.

## Curves

Each server's curve has a history of revisions. Its template's curve is where it starts.

| Request | Who | What it does |
|---|---|---|
| `GET /api/v1/servers/{name}/curve` | Anyone signed in | The curve the server runs, its template's curve, and its revisions |
| `PUT /api/v1/servers/{name}/curve` | Admins | Saves `{"curve": [...], "reason": "..."}` as a new revision and runs it |
| `POST /api/v1/servers/{name}/curve/rollback` | Admins | Runs `{"revision": 12}` or the template's curve for `0` |
| `PUT` and `DELETE /api/v1/servers/{name}/curve/pin` | Admins | `PUT` pins the curve so learning leaves it alone and `DELETE` unpins it |
| `PUT` and `DELETE /api/v1/servers/{name}/curve/learning` | Admins | Turns learning on or off for the server |

## Servers

Admins manage the servers gpsu controls under `/api/v1/settings/servers`. Each change reaches the server's controller at once. A personal API token may make these changes. A read-only one may only list them.

| Request | What it does |
|---|---|
| `GET /api/v1/settings/servers` | Lists every server's settings with whether it runs and why it did not start |
| `POST /api/v1/settings/servers` | Adds a server and starts its controller |
| `GET /api/v1/settings/servers/{name}` | Shows one server's settings |
| `PUT /api/v1/settings/servers/{name}` | Replaces a server's settings and restarts its controller |
| `DELETE /api/v1/settings/servers/{name}` | Hands the server's fans back to the iDRAC and removes it |
| `POST /api/v1/settings/servers/{name}/test` | Reads the server's BMC and marks the sensors gpsu reads |

A change sends `{"settings": {...}, "password": "..."}`. The settings are those on the [Servers](/configuration/servers/) page. gpsu seals the password in its database. A server whose settings name `passwordVault` sends no password. A change without one keeps the sealed password. No answer holds a password. A server's name stays as it was added.

A test runs over the server's own session with its BMC. It opens no second session. It logs in no more often than the controller may. A server that waits after a refused login answers `503` with the time it may try again. A server that does not run answers `409` with the reason.

## Notifications

Admins list targets with `GET /api/v1/notifications` and add one with `POST`. One example body is `{"name": "phone", "url": "gotify://...", "minSeverity": "warning", "enabled": true}`. `PATCH /api/v1/notifications/{id}` changes one. An empty `url` keeps the URL it has. `DELETE` removes it. `POST /api/v1/notifications/{id}/test` sends it a test at most once every 10 seconds. Changes need a browser sign-in. `GET /api/v1/notifications/history` lists the notifications gpsu sent. The newest comes first. Each shows what became of it at each target. The outcomes are sent, failed with the target's reason, held by the rate limit, and dropped. `?before=` pages back from a time. `?limit=` sets the page size. The history is kept as long as the five-minute summaries and never holds a URL.
