---
title: "gpsu server test"
linkTitle: "test"
description: "Read a server's BMC and show the sensors gpsu reads"
type: docs
---

Read a server's BMC and show the sensors gpsu reads

Read a running server's BMC over its controller's own session. It opens no
second session. It shows the firmware and every sensor. The temperatures
gpsu reads show their role.

A server that waits after a refused login says until when. gpsu does not
log in again before then.

## Usage

```text
gpsu server test NAME [flags]
```

## Global flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
