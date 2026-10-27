---
title: "gpsu owner reset"
linkTitle: "reset"
description: "Give the owner back their access"
type: docs
---

Give the owner back their access

Give gpsu's owner back their access. It enables the owner's account and gives
it the admin role. It removes the owner's authenticator app, passkeys, and
recovery codes. The owner adds a new second factor at their next sign-in. It
prints a one-time link that sets a new password. The link works for 24 hours. Using it signs
out the owner's other logins and tokens.

Run it on gpsu's host with the configuration gpsu serve uses. gpsu serve can
keep running. The command changes only a database gpsu serve set up. It
never creates or upgrades one.

Without an owner, set one up with the setup code in gpsu's log.

## Usage

```text
gpsu owner reset [flags]
```

## Examples

```bash
gpsu owner reset --config /etc/gpsu/config.yaml
```

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--config` | string | `/etc/gpsu/config.yaml` | configuration file ($GPSU_CONFIG) |
