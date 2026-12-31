---
title: Hard Limits
description: The bounds on every fan speed and what happens when a temperature reaches its limit
weight: 2
---

Hard limits bound every fan speed gpsu sets. Admins set them in each server's settings. Learning, curves, and overrides never change them.

## Settings

| Setting | Flag | Default | Description |
| --- | --- | --- | --- |
| `minPercent` | `--min-percent` | `10` | The slowest fan speed gpsu sets, in percent |
| `maxPercent` | `--max-percent` | `100` | The fastest fan speed gpsu sets, in percent |
| `maxFallPerMinute` | `--max-fall-per-minute` | `30` | The most the fan speed may drop in one minute, in percentage points. Rises are never limited. |
| `reassertEvery` | `--reassert-every` | `1m` | How often gpsu sends the current fan speed again, even when it hasn't changed |
| `handoffHold` | `--handoff-hold` | `2m` | The shortest time the fans stay at the maximum after a temperature limit, unless gpsu hands off first. It is also the shortest time in iDRAC auto after a handoff. |
| `handoffAfter` | `--handoff-after` | `1m` | How long the fans run at a `maxPercent` below 100 before gpsu hands off to the iDRAC if a temperature at its limit keeps rising. `0s` hands off at once. |
| `returnMargin` | `--return-margin` | `3` | How far below its limit, in °C, the temperature must fall before the curve takes over again |

Each limit has its own flag. `default` returns a limit to its default value:

```bash
gpsu server edit r730xd --min-percent 15 --max-fall-per-minute 20
gpsu server edit r730xd --min-percent default
```

## At a temperature limit

Each server's template sets temperature limits for the control temperature, the inlet, and the exhaust. [Templates](/configuration/servers/#templates) lists them. Admins can't change them. When any one reaches its limit:

{{% steps %}}

### The fans go to the maximum

gpsu runs the fans at `maxPercent` at once. They stay there for at least `handoffHold`, unless gpsu hands off first.

### gpsu hands off to the iDRAC if a temperature keeps rising

This happens only when `maxPercent` is below 100. With `handoffAfter` at `0s`, gpsu hands off as soon as a temperature reaches its limit.

Otherwise it waits for `handoffAfter` at the maximum. It then hands off the fans to the iDRAC once both of these are true for any one temperature:

- It is at or past its own limit.
- It is hotter than when the maximum began. One without a reading then is compared with its first reading after that.

A steady inlet at its limit therefore doesn't hide a CPU that keeps rising. If the iDRAC doesn't take the fans, gpsu tries again at the next reading while a temperature still meets these conditions. If none does, the fans stay at the maximum until the curve takes over again.

### The curve takes over again

Once the temperature is `returnMargin` below its limit and `handoffHold` has passed, gpsu follows the curve again.

{{% /steps %}}

> [!NOTE]
> gpsu runs the fans at its maximum first because the iDRAC's own algorithm can run them slower. With `maxPercent` at 100, gpsu never hands off for temperature. The iDRAC can't run the fans any faster.

Past their own limit, the CPUs also slow themselves down.

## When a reading fails

When gpsu can't read a temperature it needs, it hands off the fans to the iDRAC. It doesn't run them at the maximum first. [How It Works](/getting-started/how-it-works/#when-gpsu-hands-off-to-the-idrac) lists the cases.

> [!NOTE]
> gpsu can keep the last fan speed through a [short gap in CPU readings](/getting-started/how-it-works/#short-gaps-in-cpu-readings).
