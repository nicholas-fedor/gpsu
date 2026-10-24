---
title: Web UI
description: What each page of the web UI shows and who may use it
weight: 1
---

The web UI is at the API's public URL. [Sign-in and the API](/configuration/sign-in/) shows how to turn it on. Every page works with plain links and forms. Live pages update as each tick arrives. A signed-out browser is sent to sign in and then brought back.

| Page | Shows | Who |
|---|---|---|
| Overview | A dashboard of widgets that each user arranges | Everyone |
| A server's page | Its readings, who controls its fans, its curve, its history, and its limits | Everyone |
| Status | Each server's connection and the health of gpsu itself | Admins |
| Audit log | Who changed what and when | Admins |
| Users | Every user with their role, logins, and tokens | Admins |
| Settings | Access, defaults, backups, notifications, themes, servers, and dashboards | Admins |
| My account | Your preferences, logins, tokens, and password | Everyone |

- [Overrides](/usage/overrides/): hold a fixed speed or hand a server to the iDRAC for a while.
- [Curves](/usage/curves/): each server's curve, its revisions, and learning.
- [Themes](/usage/themes/): the bundled themes, your own, and imports from other apps.

## Overview

A widget charts readings or shows a value. Others show who controls the fans or list recent events. Each user builds their own dashboards when their role allows it. A dashboard can be shared with everyone. Duplicate opens a copy of the shown dashboard in the editor. Nothing is saved until Save.

Hovering a chart shows a marker on each line at that time. A panel beside it lists the time and each series' value with its color.

Four built-in dashboards draw the last hour, the last 6 hours, the last 24 hours, and the last 7 days. Each shows every server. They follow each user's own dashboards and the shared ones. A role sees only those within the longest range it may chart. No one can change them. A user who wants another layout duplicates one.

## Dashboards

Settings › Dashboards turns each built-in dashboard on or off for everyone. At least one stays on. A role that may chart none of those that are on sees every one it may chart. The page also picks the dashboard everyone starts on. That is the last 24 hours until an admin picks another built-in or shared one. A user's own start dashboard on My account comes first. Manage on a built-in dashboard leads admins there.

## Servers

Settings › Servers lists each server and whether its controller runs. A server that did not start says why. Test reads a running server's iDRAC over its controller's own session. It shows every sensor and the role of each one gpsu reads. Add server and Edit open a page with every setting. [Servers](/configuration/servers/) describes each one. Saving restarts the server's controller. Its fans go to the iDRAC for a moment. Read sensors lists the server's temperature sensors with a role to pick for each. A picked role names its sensor by number. Use defaults returns to every processor, Inlet Temp, and Exhaust Temp. Remove asks for the server's name before it hands the fans back to the iDRAC.

## Who controls the fans

Every page says who controls each server's fans:

| Label | Meaning |
|---|---|
| Curve | gpsu follows the server's curve |
| Maximum | A temperature reached its limit and the fans run at their maximum |
| iDRAC auto | The iDRAC runs the fans after a handoff |
| Override | A person holds a fixed speed or handed the fans off to the iDRAC |
| Observe only | gpsu records fan speeds but doesn't change them |
| No readings | The sensors failed to read and the iDRAC runs the fans |
