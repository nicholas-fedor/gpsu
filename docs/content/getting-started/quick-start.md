---
title: Quick Start
description: Watch a server in observe mode and then let gpsu control its fans
weight: 1
---

> [!WARNING]
> gpsu is in early development. Run it in observe mode beside your existing fan control until you trust it.

[Install gpsu](/installation/) and check that it reaches your iDRAC first.

Only one program may control a server's fans at a time. Start gpsu in observe mode beside your current fan control. It then decides and records a speed every tick but sends no fan command.

## Write a configuration file

`gpsu serve` reads `/etc/gpsu/config.yaml` unless `--config` or `$GPSU_CONFIG` names another file:

```yaml
servers:
  - name: r730xd
    host: idrac.example
    username: gpsu
    passwordFile: /run/secrets/idrac/password
    privilege: user
    observe: true
    template: balanced
```

`template` picks a starting curve. [Servers](/configuration/servers/) lists the templates. `r730xd-legacy` reproduces the fan control script many R730xd owners run.

## Observe

```bash
gpsu serve --observe
```

The web UI and the metrics show what gpsu would have done. Compare its speeds with what your current fan control sets. A handoff gpsu would have made shows as a warning.

## Take over

1. Give gpsu's iDRAC user the Administrator privilege. Set `privilege: administrator` or remove the line.
2. Stop your current fan control.
3. Remove `observe: true` and start `gpsu serve` without `--observe`.

gpsu takes the fans at its first tick. When it stops, it hands them back to the iDRAC.
