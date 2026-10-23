---
title: "gpsu server show"
linkTitle: "show"
description: "Write a server's settings as YAML"
type: docs
---

Write a server's settings as YAML

Write a server's settings as YAML. The edit subcommand's --file reads them
back. They never hold the password.

## Usage

```text
gpsu server show NAME [flags]
```

## Global flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
