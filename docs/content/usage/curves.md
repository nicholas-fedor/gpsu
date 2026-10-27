---
title: Curves
description: Each server's curve, its revisions, pinning, and learning
weight: 3
---

A curve sets the fan speed for each [control temperature](/getting-started/how-it-works/#decide). Each server starts on its template curve. Every change saves a new revision.

The server's page shows the running curve and its revisions.

> [!IMPORTANT]
> A curve never changes the [hard limits](/configuration/limits/). gpsu keeps every speed the curve sets within them.

## Edit a curve

Only admins can edit curves.

{{% steps %}}

### Open the editor

On the server's page, choose **Edit curve**. The editor opens with the running curve.

### Change the points

Each point sets the fan speed for one control temperature. Temperatures use the unit set on **My account**.

- Each temperature must be higher than the one before it.
- Each speed must be at least the one before it.

The preview draws your draft over the running curve. Hover over it to compare the two speeds at any temperature.

### Save a revision

Enter a reason. Then choose **Save revision**. gpsu saves the draft as a new revision and runs it at once.

{{% /steps %}}

## Manage a curve

Only admins can use these:

| Action | Effect |
| --- | --- |
| **Roll back** | Runs an earlier revision |
| **Use template curve** | Runs the template curve |
| **Pin**, **Unpin** | Stops learning from changing the curve, or lets it again |
| **Turn on learning**, **Turn off learning** | Turns [learning](/configuration/learning/) on or off for the server |

Only the command line can [export and import curves](/usage/command-line/#manage-curves). You can also manage curves from the [API](/api/#curves).
