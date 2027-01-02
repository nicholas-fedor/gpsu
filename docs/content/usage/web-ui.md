---
title: Web UI
description: What each page of the web UI shows and who can open it
weight: 1
---

The web UI is served at gpsu's public URL. [Sign-In and the API](/configuration/sign-in/) explains how to turn it on and set that URL.

- Pages that show readings update as each new reading arrives.
- A chart redraws once it has room for a new point. A server's hour of history gains a point every 18 seconds.
- If you aren't signed in, gpsu sends you to sign in. It then returns you to the page you asked for.

## Pages

| Page | Shows | Who can open it |
| --- | --- | --- |
| Overview | Your start dashboard and any other dashboard you open | Everyone |
| Servers | Every server with who controls its fans and its latest readings | Everyone |
| Server | Readings, fan control, overrides, the curve and its revisions, and limits | Everyone |
| My account | Your preferences, logins, API tokens, and password | Everyone |
| Status | Each server's connection and gpsu's own health | Admins |
| Audit log | Who changed what, and when | Admins |
| Users | Every user with their role, logins, and API tokens | Admins |
| Settings | Access, sign-in, defaults, backups, notifications, themes, servers, learning, and dashboards | Admins |

These pages cover specific tasks:

- [Overrides](/usage/overrides/): fixed speeds and handoffs to the iDRAC for a set time
- [Curves](/usage/curves/): each server's curve, its revisions, and learning
- [Themes](/usage/themes/): bundled themes, added themes, and imports from other apps

## Who controls the fans

Every page shows who controls each server's fans with one of these labels:

| Label | Meaning |
| --- | --- |
| **Curve** | gpsu sets the fans from the server's curve. |
| **Maximum** | A temperature passed its limit. gpsu runs the fans at the server's maximum speed. |
| **iDRAC auto** | gpsu handed off the fans to the iDRAC. The label's detail says why. |
| **Override** | The fans follow an [override](/usage/overrides/) a user set. The label shows **iDRAC auto** or the fixed speed the user set. The fans can run faster while they slow down to it. |
| **Passive** | gpsu records fan speeds but doesn't change them. |
| **Handoff failed** | The server is in passive mode, but its iDRAC hasn't taken the fans back. They may still run at the last speed gpsu set. [gpsu keeps trying](/configuration/servers/#if-the-idrac-doesnt-take-the-fans). |
| **Command failed** | The last fan command failed. The label's detail says what the fans were last set to. |
| **No readings** | gpsu couldn't read the sensors. The iDRAC runs the fans until readings return. If that handoff failed too, the label's detail says so. |
| **Waiting** | gpsu has no reading yet. |

**Curve** and **Maximum** also show the fan speed gpsu last set.

## Live updates

Every page has a bar at the top. **As of** shows when the page was drawn. Once a new reading arrives, it shows the time of that reading. **Feed** shows whether new readings reach the page.

| Feed | Meaning |
| --- | --- |
| **Connecting** | The page is opening its connection to gpsu. |
| **Live** | The page updates as each new reading arrives. |
| **Reconnecting** | The page lost its connection to gpsu. Its readings don't change until **Live** returns. |
| **Paused** | You paused the updates, or the browser blocks scripts. |

- **Pause** stops the updates and **Resume** starts them again. A paused page keeps the time it was drawn as **As of**.
- The page connects again by itself. It also does so after 45 seconds without any message or answer from gpsu.
- A browser tab in the background stops its updates. They start again when you return to it.

> [!NOTE]
> **Feed** describes the page's connection to gpsu, not gpsu's connection to an iDRAC. The labels above show a server without readings.

## Tab icon

The browser tab's icon shows whether any server needs attention. It counts the same servers as **Needs attention** on the [Servers page](#servers-page).

| Icon | Shown when |
| --- | --- |
| The gpsu mark alone | No server needs attention. |
| A triangle in the top right corner, in the warning color | The iDRAC runs a server's fans for safety. |
| A square in the top right corner, in the critical color | A server is stopped or has no readings. The square also shows when a fan command or a handoff failed, or the fans run at their maximum. |

- The square wins when both apply.
- The icon follows the browser's light or dark mode.
- The icon changes as soon as a server's state changes while the page follows live updates.
- The sign-in page always shows the gpsu mark alone.

> [!NOTE]
> Browsers aren't required to redraw a tab's icon while the page is open. A browser that keeps the old icon shows the new one when the page loads again.

## Servers page

The **Servers** page lists every server. Open it from the **Servers** heading in the sidebar or the **Servers** tab on a phone.

| Column | Shows |
| --- | --- |
| **Fan control** | Who controls the fans, with the labels above |
| **Hottest CPU** | The highest CPU temperature in your temperature unit |
| **Inlet** | The inlet temperature |
| **Fans** | The fan speed gpsu last set and the fans' average RPM. In passive mode, the fan speed is the one gpsu would have set. |
| **Power** | The server's power draw |

- The search box matches a server's name.
- A server whose fan control didn't start shows **Stopped** with the reason. [Troubleshooting](/usage/troubleshooting/#a-server-is-stopped) lists each reason and its fix.
- The tabs above the list show one kind of fan control.
- **Needs attention** gathers **Stopped**, **No readings**, **Command failed**, **Handoff failed**, **Maximum**, and **iDRAC auto** for safety. After an override to iDRAC auto, a server counts only if it stays too warm for gpsu to take the fans back.
- Each tab counts the servers that match the search.
- The list and the counts follow each new reading. A server joins or leaves the open tab when its state changes.
- The sidebar lists the servers whose fan control runs. Its list scrolls on its own. The pages below it stay in view.
- A small square in the sidebar marks a server that **Needs attention** counts.
- The sidebar follows servers that join or leave while a page is open. The change shows with the next reading of any server.
- An open Overview or Servers page loads again on its own after you update gpsu.

## Overview and dashboards

The **Fan control** bar above the dashboard says who controls each server's fans.

- With up to six servers, it shows each server with its label. A stopped server links to the **Needs attention** tab, which says why it stopped.
- With more, it shows how many servers each kind of fan control has. Each count opens its tab on the [Servers page](#servers-page).
- It names up to five servers that need attention and counts the rest.
- Users who may hand off see **Hand off all to iDRAC**.

A dashboard is a set of widgets. Each widget is one of these kinds:

| Widget | Shows |
| --- | --- |
| Server | A server's summary card |
| Chart | Readings over time |
| Value | The latest value of one series |
| Fan control | Who controls the fans |
| Events | A server's recent overrides and those ended early |

Hover over a chart to see each series' value at that time. On a touchscreen, tap the chart.

A line breaks where two points are more than two and a half times their usual spacing apart. It continues across a single missing point. A small square marks a single reading between two breaks.

A chart fits the width it has. On a phone or in a narrow widget:

- The name of each line is below the chart instead of at the line's right end.
- The time axis has fewer labels.

### Chart options

A chart's widget editor has these options. The chart on a built-in dashboard with one server uses the first three.

| Option | Draws |
| --- | --- |
| **Show handoff temperatures** | A dashed line at the [temperature limit](/configuration/limits/#at-a-temperature-limit) of each temperature on the chart |
| **Shade time under iDRAC control** | Hatching over the time the iDRAC ran the fans |
| **Shade anticipated load** | Hatching or dashed edges around [anticipated load](#anticipated-load) |
| **Show the low to high band** | The lowest and highest reading around each line. It breaks where the line does. |

#### Handoff temperatures

- **Control limit** needs the control temperature or a CPU temperature on the chart. **Inlet limit** and **Exhaust limit** need their own temperature.
- The lines show the server's current settings, not those in effect at the time. A limit that isn't set has no line.
- The temperature axis grows to fit each line.
- A stopped server's chart has no lines.

#### Time under iDRAC control

- A server in passive mode is generally shaded all the time, because the iDRAC always runs its fans.
- A point that covers up to 10 minutes is shaded if the iDRAC ran the fans for any reading in it. A longer point is shaded only if it ran them for at least half. A short handoff therefore doesn't show on the 7-day range.
- Time isn't shaded while gpsu's commands to take the fans back fail, because the fans may no longer be on iDRAC auto.
- Only roles that may see who controls the fans get the shading.

> [!WARNING]
> History from before the update that added this shading is less exact. Time in passive mode can be missing where only five-minute summaries were left. Time when gpsu's commands to take the fans back failed can be shaded.

### Anticipated load

A chart can shade the load that [anticipation](/configuration/servers/#anticipation) expects. Each shade tells you whether anticipation raised the fans for that load.

| Shade | Meaning |
| --- | --- |
| **Ramped ahead of load** | Anticipation raised the fans for this load. |
| **Expected load, not ramped** | Anticipation expected this load but left the fans alone. A `record` trial does that for every load. An `alternate` trial does it for every other load. |

- A server's history chart always shades anticipated load.
- A chart whose points each cover more than 10 minutes shades nothing. The 7-day range is one.
- A ramp that stops because the load didn't come leaves a short shade up to the moment it stopped.

### Built-in dashboards

Each built-in dashboard shows every server over one range: the last hour, 6 hours, 24 hours, or 7 days.

- In the dashboard list, they appear after each user's own dashboards and the shared ones.
- Users see only the built-in dashboards whose range their role may chart.
- No one can change them.
- **Duplicate** opens a copy in the editor. The copy is kept only when you choose **Save dashboard**.

### Your own dashboards

Users whose role allows it can choose **New dashboard** on the Overview. The owner can share a dashboard with **Everyone**.

### Dashboard settings

Admins choose the built-in dashboards and the default start page under **Settings › Dashboards**:

| Setting | Detail |
| --- | --- |
| **Built-in dashboards** | At least one stays enabled. If a role may chart none of the enabled ones, its users see every built-in dashboard the role may chart. |
| **Default start page** | The 24-hour built-in dashboard, unless an admin picks another built-in or shared one. A user's **Start page** on **My account** takes precedence. |

Admins can also reach these settings from **Manage** on a built-in dashboard.

## Servers

**Settings › Servers** lists each server and whether its fan control is running. If fan control didn't start, the list says why. [Troubleshooting](/usage/troubleshooting/#a-server-is-stopped) lists each reason and its fix.

| Column | Shows |
| --- | --- |
| **State** | **Active**, **Passive**, or **Stopped** |
| **Password** | Where the password is kept: **Seal key** or **Vault** |
| **Changed** | When the server's settings last changed. The **Audit log** records who changed them. |

- The search box matches a server's name, host, or template.
- The tabs above the list show one state. Each tab counts the servers that match the search.

On the list:

| Action | Effect |
| --- | --- |
| **Add server** | Opens a form for a new server. [Servers](/configuration/servers/) describes each setting. |
| **Edit** | Opens the server's form |
| **Test** | Reads the server's sensors without opening a second iDRAC session. The result marks each sensor gpsu uses. A failed test says what went wrong and what to check. |
| **Remove** | Asks you to type the server's name. gpsu then hands off its fans to the iDRAC and removes the server. |

On a server's form:

| Action | Effect |
| --- | --- |
| **Read sensors** | Lists the server's temperature sensors so you can pick a role for each. gpsu finds each picked sensor by its number. |
| **Use defaults** | Selects the default sensors again: every CPU sensor, `Inlet Temp`, and `Exhaust Temp`. |
| **Save changes** | Restarts fan control for the server. The iDRAC runs its fans for a moment during the restart. |

## When a request fails

A request that fails in the browser shows a page that says what went wrong. Its button leads on from there. These are the pages you're most likely to see:

| Page title | Cause | Button |
| --- | --- | --- |
| This page doesn't exist | The address names nothing, or what it named was removed | Go to the overview |
| You don't have access to this page | Your role doesn't allow the page or the action | Go to the overview |
| Your account has no access | An admin disabled your account or removed its role | Go to sign in |
| Sign in first | Your session ended | Go to sign in |
| Too many sign-in attempts | One address sent more than 30 sign-in requests in a minute | Try again |
| This page expired, and two more about a form's origin | A form failed the CSRF check. [Troubleshooting](/usage/troubleshooting/#a-form-fails-the-csrf-check) explains each one. | Reload the page or Open gpsu |
| Something went wrong | gpsu couldn't finish the request. The log names the cause. | Try again |

- A page that htmx updates in place shows the error page in place of the whole page.
- No cache keeps an error page.
- The JSON API and scripts get a JSON error instead of a page.
