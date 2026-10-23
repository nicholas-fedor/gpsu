---
title: "gpsu curve export"
linkTitle: "export"
description: "Write the curve a server runs as YAML"
type: docs
---

Write the curve a server runs as YAML

Write the curve a server runs as YAML. Its curve key has the form of a
server's policy curve in the configuration file. The import subcommand reads
it back.

## Usage

```text
gpsu curve export SERVER [flags]
```

## Global flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
