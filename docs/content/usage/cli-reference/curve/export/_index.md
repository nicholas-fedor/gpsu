---
title: "gpsu curve export"
linkTitle: "export"
description: "Write the curve a server runs as YAML"
type: docs
---

Write the curve a server runs as YAML

Write the curve a server runs as YAML under a curve key. Each point has a
temp and a percent. The import subcommand reads it back.

## Usage

```text
gpsu curve export SERVER [flags]
```

## Global flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
