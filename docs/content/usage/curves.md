---
title: Curves
description: Each server's curve, its revisions, pinning, and learning
weight: 3
---

Each server's curve has a history of revisions. Its template's curve is where each server starts. A server's page shows the curve it runs and its revisions.

Admins can roll back to any revision or to the template's curve. They can pin a curve so learning leaves it alone. They can also turn learning on or off for each server. Export writes a curve as YAML. Import saves such a file as a new revision.

A curve never moves the hard limits. They govern every speed it gives.

[Learning](/configuration/learning/) describes how gpsu proposes curves. [The command line](/usage/command-line/#curves) and [the API](/api/#curves) do the same as this page.
