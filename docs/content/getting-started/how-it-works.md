---
title: How It Works
description: How gpsu sets fan speeds and when it hands off to the iDRAC
weight: 2
---

gpsu runs fan control for each server separately. It keeps one IPMI session open to each iDRAC. At every reading it takes the three steps below.

## At each reading

{{% steps %}}

### Read

gpsu reads these sensors over IPMI:

| Sensor | Used for |
| --- | --- |
| CPU temperatures | The control temperature (see the next step) |
| Inlet temperature | A warm-air offset and a temperature limit |
| Exhaust temperature | A temperature limit |
| Fan speeds | Charts and metrics |
| Power draw (DCMI) | Charts, metrics, and learning |

gpsu takes a reading every 5 seconds by default. That matches how often an iDRAC8 refreshes its CPU temperatures and fan speeds.

If a power reading fails, gpsu tries again at the next reading. After a second failure in a row, it waits at least 1 second before it tries again. Each further failure doubles the wait, up to 1 hour.

### Decide

1. gpsu combines the CPU temperatures into one. The server's template chooses the hottest CPU or the average.
2. It adds an offset when the inlet air is warm. The result is the **control temperature**.
3. The curve maps the control temperature to a fan speed.

Hysteresis steadies the fans. With a hysteresis of 2 degrees, the curve follows the control temperature only after it moves more than 2 degrees.

### Limit

gpsu applies the [hard limits](/configuration/limits/) before it sends the speed:

- The speed stays between the minimum and the maximum.
- The speed rises at once.
- The speed falls by at most a set percentage each minute.

gpsu also resends the current speed every minute. If an iDRAC resets and takes back the fans, gpsu takes them over again.

{{% /steps %}}

## When gpsu hands off to the iDRAC

An iDRAC sometimes marks a temperature sensor unavailable for a moment. gpsu then reads it once more after half a second.

gpsu hands off the fans to the iDRAC in these cases:

| Case | Detail |
| --- | --- |
| Reading the sensor list or a temperature fails | The iDRAC doesn't answer or returns an error. gpsu tries to hand off at once. If that fails, the fans stay at their last speed. [Troubleshooting](/usage/troubleshooting/#gpsu-cant-reach-the-idrac) has the fix. |
| Every CPU temperature is unavailable | gpsu has no control temperature to work from. It can keep the last fan speed through a [short gap](#short-gaps-in-cpu-readings). |
| The inlet temperature is unavailable | This applies only to the `quiet`, `balanced`, and `performance` [templates](/configuration/servers/#templates). |
| gpsu stops | gpsu stops fan control first. Then it hands off every server's fans. It closes the IPMI sessions last. |

### Short gaps in CPU readings

The CPU temperatures sometimes stay unavailable for a few seconds. Handing off then would run the fans loud for the whole handoff hold. So for up to 15 seconds without CPU readings, gpsu keeps the last fan speed when all of these hold:

- The last control temperature was at least 10 °C below its limit.
- No inlet or exhaust reading is at its limit or past it.
- The inlet temperature is available, if the template hands off without it.

### At a temperature limit

A temperature past its limit doesn't hand off at once. The iDRAC's own algorithm can run the fans slower than gpsu's maximum. gpsu therefore runs the fans at the configured maximum first.

[Hard limits](/configuration/limits/#at-a-temperature-limit) explains when gpsu then hands off to the iDRAC.

After a handoff or a run at the maximum speed, the curve takes over again once both of these are true:

- The [hold time](/configuration/limits/) has passed.
- The control temperature has fallen a set margin below its limit.

## Logins and sessions

| Rule | Why |
| --- | --- |
| One session per server | An iDRAC allows only a few open sessions. |
| A failed login closes whatever it opened | A session left open takes one of those few slots. |
| gpsu waits after a refused login | An iDRAC can block an address after a few failed logins. The wait starts at 1 minute and doubles up to 16 minutes. |
| gpsu reads the password again at every login | A rotated password needs no restart. |
| gpsu falls back to the last password the iDRAC accepted | The fans stay under gpsu's control after a session ends. gpsu must always be able to log in again to hand them off. |
| gpsu falls back to the last address where it logged in | The iDRAC's name can stop resolving during a DNS outage. gpsu still needs to reach it to hand off the fans. |
| gpsu waits when another client reads the sensor list at the same time | Each reader makes the iDRAC cancel the other's read. The waits let one of them finish. They add up to 10 seconds at most. |

> [!NOTE]
> gpsu never logs passwords, keys, or other login secrets. For each IPMI exchange it logs only the command, completion code, length, and timing.

## What gpsu keeps

gpsu stores every reading and the speed it chose. The web UI charts them. [Learning](/configuration/learning/) uses them to tune each curve.

[Storage and Backups](/configuration/storage/) explains how long gpsu keeps them.
