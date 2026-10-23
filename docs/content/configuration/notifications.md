---
title: Notifications
description: Alerts through Gotify or any other shoutrrr service
weight: 6
---

gpsu sends notifications through [shoutrrr](https://github.com/nicholas-fedor/shoutrrr). Any service it supports works. Gotify is the main target:

```yaml
notifications:
  services: [gotify]
  targets:
    - name: phone
      urlFile: /run/secrets/gotify-url
      minSeverity: warning
```

## Events

| Event | Severity |
|---|---|
| A server runs its fans at the maximum for temperature | Critical |
| A server hands fan control to the iDRAC for temperature | Critical |
| A server's control loop stops ticking for three intervals | Critical |
| A server's sensors and its handback to the iDRAC both fail | Critical |
| A server's fans were not handed back when gpsu stopped | Critical |
| A server's sensors fail to read twice in a row | Warning |
| A scheduled backup fails | Warning |
| A server recovers from any of the above | Info |
| An override expires | Info |
| gpsu starts or stops | Info |

In observe mode a handoff or a maximum speed is a warning that says gpsu would have done it. Each recovery names the alert and how long it lasted. A blip that clears before the second read is never sent.

## Targets

A target's `url` is its shoutrrr URL such as `gotify://gotify.example/<token>?useheader=yes`. `useheader=yes` keeps the token out of proxy logs. The URL holds the target's credentials. It therefore comes from `urlFile` or from `urlVault` in Vault like every other secret. `minSeverity` is `info` by default. `services` limits the services targets may use. Every service is allowed when it is unset.

A target may reach private addresses such as a Gotify server on the local network. `allowPrivateNetworks: false` refuses them. Loopback, link-local, multicast, and unspecified addresses are always refused. A target therefore cannot reach gpsu's host or a cloud metadata service. gpsu never follows a redirect for a target.

## Targets in the web UI

Admins can also add targets in the web UI beside those from the configuration file. Those need a key to seal their URLs in the database. A copy of the database then holds no usable credential. `keyFile` names a file that holds it. One example is `keyFile: /run/secrets/gpsu-notify-key`. `keyVault` names a key in Vault instead. It needs at least 32 random characters. `openssl rand -base64 48` makes a suitable key. Without a key, the web UI shows the targets but cannot change them. To rotate the key, list the old one under `previousKeyFiles`. List an old key in Vault under `previousKeyVault` instead. gpsu seals each target again under the new key when it starts. A target whose key is gone stays listed but receives nothing until its URL is entered again. The web UI never shows a URL once saved. The audit log records only each target's name and host.

Admins list targets with `GET /api/v1/notifications` and add one with `POST`. One example body is `{"name": "phone", "url": "gotify://...", "minSeverity": "warning", "enabled": true}`. `PATCH /api/v1/notifications/{id}` changes one. An empty `url` keeps the URL it has. `DELETE` removes it. `POST /api/v1/notifications/{id}/test` sends it a test at most once every 10 seconds. Changes need a browser sign-in. `GET /api/v1/notifications/history` lists the notifications gpsu sent. The newest comes first. Each shows what became of it at each target. The outcomes are sent, failed with the target's reason, held by the rate limit, and dropped. `?before=` pages back from a time. `?limit=` sets the page size. The history is kept as long as the five-minute summaries and never holds a URL.

## Delivery

Each target has its own queue. A slow or broken target delays no other. A notification never slows fan control. A target takes a burst of 5 notifications. After that it takes at most one every 3 minutes. The next one sent says how many were held back. A failed send is tried once more after 5 seconds.
