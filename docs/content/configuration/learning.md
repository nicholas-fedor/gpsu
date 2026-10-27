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
3. Moves each curve point by up to `step` toward the slowest speed that keeps the hottest CPU at least `margin` below `target`.
4. Saves the result as a new curve revision. gpsu is its author. Its note lists what changed.

- A point with fewer than `minWindows` steady windows stays where it is.
- A learned curve never leaves the [hard limits](/configuration/limits/).

## Settings

The `learning` block applies to every server:

```yaml {filename="config.yaml"}
learning:
  target: 70
  margin: 3
  step: 2
  window: 168h
  minWindows: 3
  at: "04:00"
```

| Setting | Default | Description |
| --- | --- | --- |
| `target` | `70` | The hottest a CPU should run, in °C |
| `margin` | `3` | How far below `target` the predicted CPU temperature must stay, in °C |
| `step` | `2` | The most a point moves in one day, in percentage points |
| `window` | `168h` | How far back learning looks, from `1h` to `2160h`. Learning reads no further back than [each reading stays](/configuration/storage/#retention). |
| `minWindows` | `3` | The fewest steady windows a point needs before it moves |
| `at` | `04:00` | When learning runs each day, in gpsu's local time zone |
