---
title: "gpsu curve import"
linkTitle: "import"
description: "Save a YAML curve as a server's new revision and run it"
type: docs
---

Save a YAML curve as a server's new revision and run it

Save the curve in a YAML file as a server's new revision and run it at once. The file has the form the export subcommand writes.

A curve the server's policy cannot run is refused. Nothing changes.

## Usage

```text
gpsu curve import SERVER FILE [flags]
```

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--reason` | string | | the reason the history records for the change |

## Global flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
