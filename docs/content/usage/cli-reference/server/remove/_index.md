---
title: "gpsu server remove"
linkTitle: "remove"
description: "Hand a server's fans back to the iDRAC and remove it"
type: docs
---

Hand a server's fans back to the iDRAC and remove it

Stop a server's controller and remove the server. The controller hands the
fans back to the iDRAC first. The server is removed even when that fails.
Its readings and curves stay until they age out.

## Usage

```text
gpsu server remove NAME [flags]
```

## Global flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
