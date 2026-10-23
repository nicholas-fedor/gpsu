---
title: "gpsu serve"
linkTitle: "serve"
description: "Control the fans of every configured server until stopped"
type: docs
---

Control the fans of every configured server until stopped

Control the fans of every server in the configuration file. Serve
Prometheus metrics at /metrics, liveness at /healthz, and readiness at /readyz.

Each server's controller reads its temperatures every interval and picks a
fan speed from its policy. It sets that speed within the configured hard
limits. When it cannot read the sensors, it hands fan control back to the
iDRAC. A temperature past a limit runs the fans at their maximum. On SIGINT
or SIGTERM, every server is handed back to the iDRAC before gpsu exits.

With --observe or observe: true on a server, gpsu decides and records fan
speeds without sending any fan command. It can then run beside another fan
controller for comparison.

## Usage

```text
gpsu serve [flags]
```

## Examples

```bash
# Run with /etc/gpsu/config.yaml.
gpsu serve

# Run another configuration without touching any fan.
gpsu serve --config ./config.yaml --observe
```

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--config` | string | `/etc/gpsu/config.yaml` | configuration file ($GPSU_CONFIG) |
| `--observe` | bool | | decide and record fan speeds for every server without sending any fan command |
