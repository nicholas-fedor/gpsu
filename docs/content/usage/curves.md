---
title: Curves
description: Each server's curve, its revisions, pinning, and learning
weight: 3
---

Each server's curve has a history of revisions. Its template's curve is where each server starts. A server's page shows the curve it runs and its revisions.

Edit curve opens the curve that runs in an editor. Each point sets the fan speed at a control temperature in the admin's unit. Temperatures must rise from point to point. Speeds must never fall. The preview draws the draft over the curve that runs and redraws as the points change. Hovering it shows each curve's speed at a temperature. Save revision needs a reason. It stores the draft as a new revision and runs it. The hard limits still apply to it.

Admins can roll back to any revision or to the template's curve. They can pin a curve so learning leaves it alone. They can also turn learning on or off for each server. Export writes a curve as YAML. Import saves such a file as a new revision.

A curve never moves the hard limits. They govern every speed it gives.

[Learning](/configuration/learning/) describes how gpsu proposes curves. [The command line](/usage/command-line/#curves) and [the API](/api/#curves) do the same as this page.
