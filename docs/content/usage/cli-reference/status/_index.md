---
title: "gpsu status"
linkTitle: "status"
description: "Show who controls each server's fans and their latest readings"
type: docs
---

Show who controls each server's fans and their latest readings

Ask a running gpsu server who controls each server's fans.

The table shows the hottest CPU and inlet temperatures. It also shows the mean fan speed and the power. AGE is the time since the server's latest reading.

The request authenticates as the user gpsu login signed in. A personal API token in $GPSU_TOKEN takes its place. Create one on the My account page.

## Usage

```text
gpsu status [flags]
```

## Examples

```bash
# Show the servers of the gpsu you signed in to.
gpsu status

# Show the servers of gpsu.example with a personal API token.
GPSU_TOKEN=gpsu_... gpsu status --server https://gpsu.example
```

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
