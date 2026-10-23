---
title: "gpsu server add"
linkTitle: "add"
description: "Add a server and start its controller"
type: docs
---

Add a server and start its controller

Add a server and start its controller at once. A name has lowercase letters,
digits, dots, dashes, and underscores. It stays as it was added.

The host, the username, and the template are needed. They come from flags
or from --file. Without --password-vault, gpsu asks for the BMC password.

## Usage

```text
gpsu server add NAME [flags]
```

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `-f`, `--file` | string | | a YAML file of every setting. The other flags apply over it |
| `--host` | string | | the BMC's address with an optional port |
| `--hysteresis` | float64 | | degrees the temperature must fall before the fans slow |
| `--observe` | bool | | decide and record fan speeds without sending any fan command |
| `--password-vault` | string | | read the password from this key in Vault as PATH#KEY in place of a sealed one |
| `--privilege` | string | | user, operator, or administrator (default administrator) |
| `--template` | string | | the policy the server starts from such as quiet or balanced |
| `--username` | string | | the BMC user name |

## Global flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
