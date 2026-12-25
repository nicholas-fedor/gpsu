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

The [Shoutrrr services overview](https://shoutrrr.nickfedor.com/latest/services/overview/) lists every service and its URL format. The [Shoutrrr Playground](https://shoutrrr.nickfedor.com/latest/playground/) builds a URL in the browser. The editor links both.

Each target is one destination with its own Shoutrrr URL. Admins add targets under **Settings › Notifications** or through the [API](/api/#notifications).

{{% steps %}}

### Add a target

Fill in **Add target** beside the target list. Enter a name and the target's Shoutrrr URL. The URL shows as you type it.

### Choose a minimum severity

The target receives events at or above it: info, warning, or critical.

### Send a test

Select **Send test** to check the URL and its credentials before you save. The result shows under the buttons. The URL stays in its field.

### Save

Select **Save**. gpsu encrypts the URL and starts sending to the target.

{{% /steps %}}

## Tests

| Test | Where | Sends to |
| --- | --- | --- |
| A URL not saved yet | **Send test** in **Add target** | The URL as typed. Nothing is saved. |
| A new URL for a saved target | **Send test** in **Edit target** with a new URL | The new URL. The saved one stays until you select **Save**. |
| A saved target | **Test** in its row, or **Send test** in **Edit target** with the URL left empty | The saved URL |

- Each saved target allows one test every 10 seconds. Each admin allows one test of an unsaved URL every 10 seconds.
- A test follows the [delivery rules](#delivery-rules). A URL they refuse isn't sent to.
- A failed test says why in plain words. The history shows the same reason for each failed notification.
- The history lists each test. The audit log records who sent it, the target's name, and its host.

> [!IMPORTANT]
> Adding targets needs the [seal key](/configuration/seal/). gpsu encrypts each target's URL with it. A saved URL is never shown again. Without the key, the page shows **Seal key needed** in place of the editor.

## Events

| Event | Severity |
| --- | --- |
| A server reaches a temperature limit | Critical |
| The iDRAC stops reporting a temperature gpsu needs | Critical |
| A server is hot or can't be read, and its fans are stuck | Critical |
| A server has no reading for three intervals in a row | Critical |
| gpsu stops without handing off a server's fans to the iDRAC | Critical |
| Another iDRAC takes over the address of one that hasn't taken its fans | Critical |
| A server's sensors fail twice in a row | Warning |
| Stuck fans take gpsu's command again | Warning |
| A scheduled backup fails | Warning |
| A critical or warning alert clears | Info |
| An override expires | Info |
| gpsu starts or stops | Info |

- Fans are stuck when the iDRAC doesn't confirm gpsu's command. The alert gives the last speed it confirmed, if there is one. The fans most likely still run at that speed.
- Once stuck fans take the command, gpsu says how long they were stuck and what runs them now.
- When gpsu stops, it also reports each iDRAC that still [hasn't taken the fans](/configuration/servers/#if-the-idrac-doesnt-take-the-fans). That includes the iDRAC of a server you moved or removed.
- In passive mode, temperature alerts are warnings. They say what gpsu would have done.
- When a temperature alert clears, gpsu says how long the fans ran at their maximum, ran on iDRAC auto, or were stuck. It also says what runs them now.
- A single sensor failure that clears at the next reading sends nothing.
- A server with no reading for three intervals clears after three readings in a row, each within two intervals of the last.
- While a sensor failure is reported, a server's slow readings send no alert of their own.

## Messages

A message about a server names it, because some services don't show a notification's title.

| Part | Example |
| --- | --- |
| What happened | r730xd's inlet temperature reached 39 °C. Its limit is 38 °C. |
| What the fans do now | gpsu set the fans to their 80% maximum. |
| What to check | The iDRAC isn't answering. Check its network connection. |

- The control temperature combines the CPU and inlet temperatures. A message about it also gives the hottest CPU's own temperature when the two differ.
- A failure is described in plain words. gpsu's log has the full error.
- An override's message names the local account that set it. It leaves out an identity provider's users, because gpsu knows them by ID.

## Targets

| Setting | Default | Description |
| --- | --- | --- |
| Name | | Names the target in the web UI and the audit log |
| URL | | The target's Shoutrrr URL. It holds the service's credentials. |
| Minimum severity | Warning | The least severe event the target receives |
| Enabled | Enabled | Disabled targets receive nothing |

- gpsu encrypts each URL with the seal key. A saved URL is never shown again.
- If the key that encrypted a URL is gone, the target receives nothing. Enter its URL again to fix it.
- The audit log records only each target's name and host.

## Delivery rules

**Delivery rules** on **Settings › Notifications** limit where targets may send. The API sets them at [`/api/v1/notifications/policy`](/api/#notifications).

| Setting | Default | Description |
| --- | --- | --- |
| Private networks | Enabled | Lets targets reach private addresses, such as a self-hosted service on your LAN |
| Allowed services | Every service | Targets may use only the services chosen, named by URL scheme such as `ntfy` |

- New rules apply to every target at once.
- gpsu refuses rules that would leave an existing target's service out. Change or delete that target first.

## Priority and links

Gotify and ntfy accept a priority and a link to open. gpsu sets both:

| Service | Info | Warning | Critical | Link |
| --- | --- | --- | --- | --- |
| Gotify | `2` | `5` | `8` | The server's page |
| ntfy | `low` | `default` | `high` | The server's page |

- Links open pages at the address in [`GPSU_PUBLIC_URL`](/configuration/sign-in/#web-ui-and-api). Events that aren't about one server have no link.
- Other services receive the title and message only.

## Network safety

| Destination | Allowed |
| --- | --- |
| Public addresses | Always |
| Private addresses | While **Private networks** is enabled |
| Loopback, link-local, multicast, and unspecified addresses | Never |

gpsu never follows a redirect. These rules keep a target from reaching gpsu's own host or a cloud metadata service.

## Delivery

| Rule | Behavior |
| --- | --- |
| Queue | Each target has its own queue. A slow or broken target delays no other. |
| Burst | A target sends up to 5 notifications in quick succession. |
| After a burst | A target sends at most one notification every 3 minutes. The rate limit drops the rest. The next one sent says how many it dropped. |
| Retry | A failed send is tried again after 5 seconds. Each later wait doubles, up to 5 minutes. gpsu keeps trying for an hour. |
| Order | Notifications behind a failed send wait for it. A target receives them in the order they happened. |
| Late | A notification sent a minute or more after it happened says how long ago that was. |

Notifications never slow fan control.
