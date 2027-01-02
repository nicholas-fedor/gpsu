---
title: Monitoring
description: Prometheus metrics, health checks, logs, and pprof
weight: 9
---

gpsu serves Prometheus metrics and health checks on their own listener.

## Metrics listener

`GPSU_METRICS_LISTEN` or `--metrics-listen` sets the address. It defaults to `:9465`.

| Path | Serves |
| --- | --- |
| `/metrics` | Prometheus metrics |
| `/healthz` | The liveness check |
| `/readyz` | The readiness check |

`/readyz` fails while any server has gone three intervals, and at least 30 seconds, without a successful reading.

## Metrics

### Servers

Each of these metrics carries a `server` label.

| Metric | Labels | Meaning |
| --- | --- | --- |
| `gpsu_temperature_celsius` | `role`, `sensor`, `number` | The temperature a sensor gpsu reads reports |
| `gpsu_fan_rpm` | `fan` | The speed a fan sensor reports |
| `gpsu_power_watts` | | The system power from the DCMI power reading |
| `gpsu_control_temperature_celsius` | | The control temperature. This is the CPU temperature the template picks plus any inlet offset. |
| `gpsu_policy_percent` | | The fan speed the curve gives plus any [anticipation](/configuration/servers/#anticipation) ramp, before the hard limits. During a fixed-speed [override](/usage/overrides/), this is the override's speed. |
| `gpsu_anticipation_percent` | | The points of fan speed anticipation added to the curve's speed, or 0 outside expected load. An override replaces the ramped speed, but this series still shows the points. A server has this series only while anticipation runs. |
| `gpsu_anticipation_expected_percent` | | The points anticipation would add for expected load, whether or not it added them. A server has this series only while anticipation runs. |
| `gpsu_fan_target_percent` | | The last fan speed gpsu set while it runs fan control. A failed command leaves it unchanged. In passive mode, this is the speed gpsu would have set. |
| `gpsu_mode` | `mode` | Who controls the fans. The series whose `mode` matches is 1. `manual` means gpsu, `auto` means iDRAC auto, and `unknown` means no fan command has taken effect yet. A failed command leaves the mode unchanged. In passive mode, this is the mode gpsu would have set. The iDRAC keeps running the fans. |
| `gpsu_passive` | | 1 when the server is in passive mode |
| `gpsu_read_errors_total` | | Readings that failed because a sensor couldn't be read |
| `gpsu_send_errors_total` | | Fan commands the iDRAC didn't accept |
| `gpsu_handoffs_total` | `reason` | Handoffs to the iDRAC. See the reasons below. |
| `gpsu_last_tick_timestamp_seconds` | | When gpsu last took a reading |
| `gpsu_last_control_success_timestamp_seconds` | | When a reading last succeeded, or 0 before the first success since gpsu started. A reading succeeds when gpsu reads the sensors and sends any fan command that's due. |
| `gpsu_ipmi_request_duration_seconds` | `command` | How long an IPMI request took, including retries and opening a session |
| `gpsu_ipmi_errors_total` | `command`, `kind` | IPMI requests that failed. `kind` is `transport` for no response or `completion` for a failing completion code. |

`gpsu_handoffs_total` counts these `reason` values:

| `reason` | Handoff because |
| --- | --- |
| `read_failed` | The sensors couldn't be read |
| `no_cpu_reading` | No CPU temperature could be read |
| `no_inlet_reading` | The inlet temperature couldn't be read |
| `control_temperature` | The control temperature passed its limit |
| `inlet_temperature` | The inlet temperature passed its limit |
| `exhaust_temperature` | The exhaust temperature passed its limit |
| `override` | Someone set a **Hand off to iDRAC** override |

### Database

| Metric | Meaning |
| --- | --- |
| `gpsu_store_last_maintenance_success_timestamp_seconds` | When hourly maintenance last succeeded, or 0 before the first success since gpsu started |
| `gpsu_store_maintenance_failures_total` | Hourly maintenance passes that failed |
| `gpsu_store_dropped_samples_total` | Readings gpsu didn't store because too many were waiting |
| `gpsu_store_failed_samples_total` | Readings lost because the database didn't take them |

Hourly maintenance writes the five-minute summaries and deletes [history past its limit](/configuration/storage/#retention).

## Alerts

These Prometheus rules are a starting point. Set both `job` values to the name of your scrape job for gpsu.

```yaml
groups:
  - name: gpsu
    rules:
      - alert: GpsuDown
        expr: up{job="gpsu"} == 0 or absent(up{job="gpsu"})
        for: 2m
        annotations:
          summary: gpsu doesn't answer
      - alert: GpsuNotInControl
        expr: time() - gpsu_last_control_success_timestamp_seconds > 60
        for: 1m
        annotations:
          summary: gpsu can't read or control {{ $labels.server }}
      - alert: GpsuMaintenanceStale
        expr: time() - gpsu_store_last_maintenance_success_timestamp_seconds > 7200
        for: 15m
        annotations:
          summary: gpsu's database maintenance hasn't succeeded for two hours
      - alert: GpsuMaintenanceFailing
        expr: increase(gpsu_store_maintenance_failures_total[1d]) > 2
        annotations:
          summary: gpsu's database maintenance keeps failing
```

| Alert | What to check |
| --- | --- |
| `GpsuDown` | Whether gpsu runs and Prometheus can reach its metrics listener |
| `GpsuNotInControl` | [gpsu can't reach the iDRAC](/usage/troubleshooting/#gpsu-cant-reach-the-idrac) |
| `GpsuMaintenanceStale`, `GpsuMaintenanceFailing` | [Database maintenance fails](/usage/troubleshooting/#database-maintenance-fails) |

- The `for` times leave room for a restart.
- `GpsuDown` also fires when Prometheus finds no gpsu to scrape, such as after its pod is gone. With several gpsu targets, it doesn't notice one that disappears while others remain.
- `GpsuNotInControl` suits reading intervals up to a minute. Raise its `60` above the longest [`interval`](/configuration/servers/) you set. It can otherwise fire between readings.
- `GpsuMaintenanceFailing` is an early warning. It catches passes that fail now and then with good ones between them.

> [!IMPORTANT]
> Always set up `GpsuDown` and `GpsuNotInControl`. When gpsu stops without warning or can't reach the iDRAC, it can't hand off to the iDRAC either. The fans then keep their last speed.

## Logs

Logs are set by environment variables only:

| Variable | Values | Default |
| --- | --- | --- |
| `GPSU_LOG_LEVEL` | `trace`, `debug`, `info`, `warn` | `info` |
| `GPSU_LOG_FORMAT` | `text`, `json` | `text` |

- `debug` adds each reading. It also adds each form the CSRF check refuses for its origin or its `Sec-Fetch-Site` header.
- `trace` also adds each IPMI exchange.
- Text output is colored on a terminal.

## Profiling

Go's pprof profiler is disabled unless a setting enables it:

```bash
GPSU_PPROF_LISTEN=127.0.0.1:6060 GPSU_PPROF_API=true gpsu serve
```

| Variable | Flag | Serves pprof at | Access |
| --- | --- | --- | --- |
| `GPSU_PPROF_LISTEN` | `--pprof-listen` | `/debug/pprof/` on its own listener | Anyone who can reach the address |
| `GPSU_PPROF_API` | `--pprof-api` | `/api/v1/debug/pprof/` | Admins only |

The metrics port never exposes pprof.

> [!WARNING]
> Anyone who can reach the `GPSU_PPROF_LISTEN` address can read profiles. On a host, set it to `127.0.0.1:6060`. In a container, set it to `:6060` and publish it only to the host's loopback with `-p 127.0.0.1:6060:6060`.
