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

`gpsu serve` reads `/etc/gpsu/config.yaml` unless `--config` or `$GPSU_CONFIG` names another file. It turns on the web UI and the API with a local admin. It also names a key that seals each server's iDRAC password in gpsu's database:

```yaml
api:
  publicURL: http://127.0.0.1:8080
  local:
    users:
      - username: admin
        role: admin
        passwordHashFile: /run/secrets/admin-password-hash
seal:
  keyFile: /run/secrets/gpsu-seal-key
```

`gpsu password hash` writes the admin's password hash. `openssl rand -base64 48` makes a seal key. [Sign-in and the API](/configuration/sign-in/) shows how to sign in through an identity provider instead.

## Add a server

Start gpsu:

```bash
gpsu serve
```

Sign in to the web UI as the admin. Make a personal API token on My account. Then add the server from a terminal. gpsu asks for its iDRAC password:

```bash
export GPSU_SERVER=http://127.0.0.1:8080 GPSU_TOKEN=gpsu_...
gpsu server add r730xd --host idrac.example --username gpsu --template balanced --privilege user --observe
gpsu server test r730xd
```

`--template` picks a starting curve. [Servers](/configuration/servers/) lists the templates. `r730xd-legacy` reproduces the fan control script many R730xd owners run. `--observe` keeps the server in observe mode. `--privilege user` lets gpsu's iDRAC user be a User. `gpsu server test` shows the sensors gpsu reads.

## Observe

The web UI and the metrics show what gpsu would have done. Compare its speeds with what your current fan control sets. A handoff gpsu would have made shows as a warning.

## Take over

1. Give gpsu's iDRAC user the Administrator privilege.
2. Stop your current fan control.
3. Run `gpsu server edit r730xd --privilege administrator --observe=false`.

The change restarts the server's controller. It takes the fans at its first tick. gpsu needs no restart. When gpsu stops, it hands the fans back to the iDRAC.
