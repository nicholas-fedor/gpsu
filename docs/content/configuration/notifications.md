---
title: Notifications
description: Alerts by chat, push, email, and other services
weight: 7
---

gpsu sends alerts with the [Shoutrrr](https://github.com/nicholas-fedor/shoutrrr) notification library. It delivers to many services, including:

| Kind | Services |
| --- | --- |
| Chat | Slack, Discord, Microsoft Teams, Telegram, Matrix |
| Push | ntfy, Gotify, Pushover |
| Incident management | PagerDuty, Opsgenie |
| Email and SMS | Email (SMTP), Twilio |

The [Shoutrrr services overview](https://shoutrrr.nickfedor.com/latest/services/overview/) lists every service and its URL format.

Each target is one destination with its own Shoutrrr URL. Add targets in the `notifications` block:

```yaml {filename="config.yaml"}
notifications:
  targets:
    - name: phone
      urlFile: /run/secrets/notify-url
      minSeverity: warning
```

## Events

| Event | Severity |
| --- | --- |
| A temperature limit runs a server's fans at the maximum | Critical |
| gpsu hands off to the iDRAC at a temperature limit | Critical |
| A server has no reading for three intervals in a row | Critical |
| A server's sensors fail and gpsu can't hand off to the iDRAC | Critical |
| gpsu stops without handing off a server's fans to the iDRAC | Critical |
| A server's sensors fail twice in a row | Warning |
| A scheduled backup fails | Warning |
| A critical or warning alert clears | Info |
| An override expires | Info |
| gpsu starts or stops | Info |

- In observe mode, handoff and maximum-speed alerts are warnings. They say what gpsu would have done.
- When an alert clears, gpsu names the alert and says how long it lasted.
- A single sensor failure that clears at the next reading sends nothing.

## Settings

| Setting | Default | Description |
| --- | --- | --- |
| `services` | All services | Limits targets to these services, named by URL scheme such as `ntfy` |
| `allowPrivateNetworks` | `true` | Lets targets reach private addresses, such as a self-hosted service on your LAN |
| `targets[].name` | | Names the target in the web UI and the audit log |
| `targets[].urlFile` | | A file that holds the target's Shoutrrr URL |
| `targets[].urlVault` | | A key in [Vault](/configuration/vault/) that holds the URL |
| `targets[].minSeverity` | `info` | The least severe event the target receives: `info`, `warning`, or `critical` |

A Shoutrrr URL holds the service's credentials. gpsu therefore reads it from a file or from Vault. See [Secrets](/configuration/#secrets).

## Priority and links

Gotify and ntfy accept a priority and a link to open. gpsu sets both:

| Service | Info | Warning | Critical | Link |
| --- | --- | --- | --- | --- |
| Gotify | `2` | `5` | `8` | The server's page |
| ntfy | `low` | `default` | `high` | The server's page |

- Links need `api.publicURL`. Events that aren't about one server have no link.
- Other services receive the title and message only.

## Network safety

| Destination | Allowed |
| --- | --- |
| Public addresses | Always |
| Private addresses | Unless `allowPrivateNetworks` is `false` |
| Loopback, link-local, multicast, and unspecified addresses | Never |

gpsu never follows a redirect. These rules keep a target from reaching gpsu's own host or a cloud metadata service.

## Targets in the web UI

Admins can also add targets under **Settings › Notifications**. gpsu sends to them and to the targets in the configuration file.

- gpsu encrypts their URLs with the [seal key](/configuration/seal/). Without a seal key, the page lists targets but can't change them.
- If the key that encrypted a URL is gone, the target receives nothing. Enter its URL again to fix it.
- A saved URL is never shown again.
- The audit log records only each target's name and host.

The API manages the same targets. See [Notifications in the API](/api/#notifications).

## Delivery

| Rule | Behavior |
| --- | --- |
| Queue | Each target has its own queue. A slow or broken target delays no other. |
| Burst | A target sends up to 5 notifications in quick succession. |
| After a burst | A target sends at most one notification every 3 minutes. The rate limit drops the rest. The next one sent says how many it dropped. |
| Retry | A failed send is tried once more after 5 seconds. |

Notifications never slow fan control.
