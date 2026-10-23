---
title: Getting started
description: Install gpsu and run it beside your current fan control before it takes over
weight: 1
cascade:
  type: docs
---

**gpsu** keeps PowerEdge servers quiet by setting their fan speed from their own temperature sensors. It talks to each server's iDRAC over IPMI-over-LAN. It runs anywhere that can reach the iDRAC such as a container in a Kubernetes cluster.

- [Installation](/getting-started/installation/): build gpsu and check that it reaches your iDRAC.
- [First run](/getting-started/first-run/): watch a server in observe mode and then hand gpsu the fans.
- [How it works](/getting-started/how-it-works/): the control loop and what keeps it safe.

> [!WARNING]
> gpsu is in early development. Run it with `--observe` beside your existing fan control until you trust it.
