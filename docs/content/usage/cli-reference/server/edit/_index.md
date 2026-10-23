---
title: "gpsu server edit"
linkTitle: "edit"
description: "Change a server's settings and restart its controller"
type: docs
---

Change a server's settings and restart its controller

Change a server's settings and restart its controller. The old controller
hands the fans back to the iDRAC first. Settings gpsu would refuse change
nothing.

The flags change only what they name. --file replaces every setting. The
other flags then apply over it. The sealed password stays unless --password
asks for a new one.

## Usage

```text
gpsu server edit NAME [flags]
```

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `-f`, `--file` | string | | a YAML file of every setting. The other flags apply over it |
| `--host` | string | | the BMC's address with an optional port |
| `--hysteresis` | float64 | | degrees the temperature must fall before the fans slow |
| `--observe` | bool | | decide and record fan speeds without sending any fan command |
| `--password` | bool | | ask for a new BMC password and seal it |
| `--password-vault` | string | | read the password from this key in Vault as PATH#KEY in place of a sealed one |
| `--privilege` | string | | user, operator, or administrator (default administrator) |
| `--template` | string | | the policy the server starts from such as quiet or balanced |
| `--username` | string | | the BMC user name |

## Global flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
