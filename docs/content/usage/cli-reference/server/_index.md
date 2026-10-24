---
title: "gpsu server"
linkTitle: "server"
description: "Manage the servers gpsu controls"
type: docs
---

Manage the servers gpsu controls

Manage the servers a running gpsu controls. gpsu keeps them in its database.
Each change reaches the server's controller at once. Only admins manage
servers.

A password is typed at a terminal or piped in. It never comes from a flag.
gpsu seals it in its database. A server can name its password in Vault
instead.

## Usage

```text
gpsu server [flags]
gpsu server [command]
```

## Examples

```bash
# Add r730xd. Type its iDRAC password when asked.
gpsu server add r730xd --host 192.0.2.10 --username gpsu --template quiet

# Pipe the password in instead.
gpsu server add r730xd --host 192.0.2.10 --username gpsu --template quiet < idrac-password

# List the servers. Then check what r730xd's BMC reads.
gpsu server list
gpsu server test r730xd

# Show every setting. Raise r730xd's slowest fan speed.
gpsu server show r730xd
gpsu server edit r730xd --min-percent 15

# Return it to the default.
gpsu server edit r730xd --min-percent default
```

## Commands

| Command | Description |
| --- | --- |
| [gpsu server add](/usage/cli-reference/server/add/) | Add a server and start its controller |
| [gpsu server edit](/usage/cli-reference/server/edit/) | Change a server's settings and restart its controller |
| [gpsu server list](/usage/cli-reference/server/list/) | List the servers and whether each runs |
| [gpsu server remove](/usage/cli-reference/server/remove/) | Hand a server's fans back to the iDRAC and remove it |
| [gpsu server show](/usage/cli-reference/server/show/) | Show every setting of a server |
| [gpsu server test](/usage/cli-reference/server/test/) | Read a server's BMC and show the sensors gpsu reads |

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
