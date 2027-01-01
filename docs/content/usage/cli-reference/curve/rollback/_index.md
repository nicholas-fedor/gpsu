---
title: "gpsu curve rollback"
linkTitle: "rollback"
description: "Run an earlier revision of a server's curve or its template curve"
type: docs
---

Run an earlier revision of a server's curve or its template curve

Run an earlier revision of a server's curve. Give "configured" in place of a revision to run the template curve.

## Usage

```text
gpsu curve rollback SERVER REVISION|configured [flags]
```

## Global flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
