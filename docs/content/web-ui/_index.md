---
title: Web UI
description: What each page of the web UI shows and who may use it
weight: 3
cascade:
  type: docs
---

The web UI is at the API's public URL. [Sign-in and the API](/configuration/sign-in/) shows how to turn it on. Every page works with plain links and forms. Live pages update as each tick arrives. A signed-out browser is sent to sign in and then brought back.

| Page | Shows | Who |
|---|---|---|
| Overview | A dashboard of widgets that each user arranges | Everyone |
| A server's page | Its readings, who controls its fans, its curve, its history, and its limits | Everyone |
| Status | Each server's connection and the health of gpsu itself | Admins |
| Audit log | Who changed what and when | Admins |
| Users | Every user with their role, logins, and tokens | Admins |
| Settings | Access, defaults, themes, notifications, and backups | Admins |
| My account | Your preferences, logins, tokens, and password | Everyone |

- [Overrides](/web-ui/overrides/): hold a fixed speed or hand a server to the iDRAC for a while.
- [Curves](/web-ui/curves/): each server's curve, its revisions, and learning.
- [Themes](/web-ui/themes/): the bundled themes, your own, and imports from other apps.

## Overview

A widget charts readings or shows a value. Others show who controls the fans or list recent events. Each user builds their own dashboards when their role allows it. A dashboard can be shared with everyone.

## Who controls the fans

Every page says who controls each server's fans:

| Label | Meaning |
|---|---|
| Curve | gpsu follows the server's curve |
| Maximum | A temperature reached its limit and the fans run at their maximum |
| iDRAC | The iDRAC has the fans after a handoff |
| Override | A person holds a fixed speed or handed the fans to the iDRAC |
| Observe | gpsu only watches |
| No readings | The sensors failed to read and the iDRAC has the fans |
