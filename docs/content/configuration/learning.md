---
title: Learning
description: How gpsu learns a quieter curve from its own readings
weight: 8
---

Learning tunes a server's curve toward the slowest fan speeds that keep its CPUs under a target temperature.

> [!NOTE]
> Learning is disabled for every server until an admin enables it. [Curves](/usage/curves/) shows how.

## What it learns from

| Readings | Used |
| --- | --- |
| Taken while gpsu ran fan control | Yes |
| Taken in observe mode | No |
| Taken in iDRAC auto | No |
| Taken on a server without power readings | No |

Learning needs power readings. It uses the power draw to find steady windows and to model how warm each fan speed keeps the CPUs.

## How it works

Once a day, learning:

1. Finds windows where the fan speed and temperatures stayed steady.
2. Uses those windows to estimate how far above the inlet temperature each fan speed keeps the hottest CPU.
3. Moves each curve point by up to the step toward the slowest speed that keeps the hottest CPU at least the margin below the target.
4. Saves the result as a new curve revision. gpsu is its author. Its note lists what changed.

- A point with fewer steady windows than the minimum stays where it is.
- A learned curve never leaves the [hard limits](/configuration/limits/).

## Settings

Admins set how learning works under **Settings › Learning** or at [`/api/v1/settings/learning`](/api/#learning-settings). The settings apply to every server that learns.

| Setting | Default | Accepts | Description |
| --- | --- | --- | --- |
| Target temperature | 70 °C | 40 to 95 °C | The hottest a CPU should run |
| Margin | 3 °C | 0 to 20 °C | How far below the target the predicted CPU temperature must stay |
| Step | 2 | 0.5 to 10 | The most a point moves in one day, in percentage points |
| Window | 7 days | 1, 3, 7, 14, 30, 60, or 90 days | How far back learning looks |
| Minimum windows | 3 | 1 to 100 | The fewest steady windows a point needs before it moves |
| Time | `04:00` | Any time of day | When learning runs each day, in gpsu's local time zone |

- Learning reads no further back than [each reading stays](/configuration/storage/#retention).
- A new time applies at once. Learning runs at the new time the next time it comes.
