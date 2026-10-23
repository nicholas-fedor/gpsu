---
title: Hard Limits
description: The limits around every fan speed and what happens at a temperature limit
weight: 2
---

The hard limits come from each server's settings only. Learning never changes them. Neither does a curve or an override. A server's `limits` overrides them field by field. They come from the YAML file `gpsu server edit --file` reads:

```yaml
name: r730xd
host: idrac.example
username: gpsu
template: balanced
limits:
  minPercent: 15
  maxFallPerMinute: 20
```

| Limit | Default | Purpose |
|---|---|---|
| `minPercent` | `10` | The slowest fan speed gpsu sets |
| `maxPercent` | `100` | The fastest fan speed gpsu sets |
| `maxFallPerMinute` | `30` | The most the fan speed falls in a minute in percent. Rises are never limited. |
| `reassertEvery` | `1m` | How often gpsu sends the current command again |
| `handoffHold` | `2m` | The least time control stays with the iDRAC or the fans stay at their maximum |
| `handoffAfter` | `1m` | How long the fans run below 100 % at their maximum before a temperature still rising goes to the iDRAC. `0s` hands off at once. |
| `returnMargin` | `3` | How many degrees below its limit the control temperature must fall before the curve takes over again |

## At a temperature limit

The policy sets limits for the control temperature, the inlet, and the exhaust. A temperature at its limit runs the fans at `maxPercent` at once. The fans stay at the maximum at least for `handoffHold`. The curve takes over again once the control temperature is `returnMargin` below its limit.

The iDRAC's own algorithm can run the fans slower than gpsu's maximum. That is why gpsu tries the maximum first. With `maxPercent` at 100 a temperature never goes to the iDRAC. The iDRAC cannot run the fans faster. The CPUs still slow themselves down at their own limit. With a lower `maxPercent`, a temperature further past its limit after `handoffAfter` at the maximum goes to the iDRAC.

A failed or missing reading still hands off at once.
