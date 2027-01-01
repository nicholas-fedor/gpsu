---
title: "gpsu server remove"
linkTitle: "remove"
description: "Hand off a server's fans to the iDRAC and remove it"
type: docs
---

Hand off a server's fans to the iDRAC and remove it

Stop a server's fan control and remove the server. gpsu hands off the fans to the iDRAC first. The server is removed even when that fails.

gpsu then keeps trying until the iDRAC takes the fans or gpsu stops. It also stops trying once another iDRAC answers at that address. gpsu then sends a critical notification.

The server's readings stay until they age out. Its curve revisions stay in the database.

## Usage

```text
gpsu server remove NAME [flags]
```

## Global flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
