---
title: Monitoring
description: Prometheus metrics, health checks, logs, and pprof
weight: 8
---

The `metrics` block sets the listener's address. It defaults to `:9465`. It serves Prometheus metrics at `/metrics`. It also serves liveness at `/healthz` and readiness at `/readyz`. `$GPSU_LOG_LEVEL` sets the log level to `trace`, `debug`, `info`, or `warn`. `debug` adds each control tick. `trace` also adds each IPMI exchange. `$GPSU_LOG_FORMAT` picks `text` or `json` output. Text is colored on a terminal.

## Metrics

Every metric carries a `server` label.

| Metric | Labels | Meaning |
|---|---|---|
| `gpsu_temperature_celsius` | `role`, `sensor`, `number` | Temperature a selected sensor reads |
| `gpsu_fan_rpm` | `fan` | Fan speed a fan sensor reads |
| `gpsu_power_watts` | | System power the DCMI power reading reports |
| `gpsu_control_temperature_celsius` | | Temperature the policy's curve is read at after aggregation and the inlet offset |
| `gpsu_policy_percent` | | Fan speed the policy's curve gives before the hard limits |
| `gpsu_fan_target_percent` | | Fan speed gpsu sets while it controls the fans |
| `gpsu_mode` | `mode` | 1 for who controls the fans: `manual` for gpsu, `auto` for the iDRAC, or `unknown` |
| `gpsu_observe` | | 1 when the server is in observe mode |
| `gpsu_read_errors_total` | | Control ticks whose sensors could not be read |
| `gpsu_send_errors_total` | | Fan commands the iDRAC did not accept |
| `gpsu_handoffs_total` | `reason` | Times fan control went to the iDRAC |
| `gpsu_last_tick_timestamp_seconds` | | When the last control tick ran |
| `gpsu_last_control_success_timestamp_seconds` | | When a control tick last read the sensors and sent any due command |
| `gpsu_ipmi_request_duration_seconds` | `command` | Time an IPMI request took including retries and opening a session |
| `gpsu_ipmi_errors_total` | `command`, `kind` | IPMI requests that got no response or a completion code other than success |

A stale `gpsu_last_control_success_timestamp_seconds` is the alert worth having. When gpsu cannot reach the iDRAC, it cannot hand control back either. The fans then keep their last speed.

## Profiling

Go's profiler pprof stays off unless the `profiling` block turns it on:

```yaml
profiling:
  listen: 127.0.0.1:6060
  api: true
```

`listen` serves pprof at `/debug/pprof/` on a listener of its own. It has no sign-in. Keep it on the loopback address. In a container, publish it only to the host's loopback with a mapping such as `127.0.0.1:6060:6060`. `api` serves pprof to admins at `/api/v1/debug/pprof/`. It needs the `api` block. pprof never shares the metrics listener.
