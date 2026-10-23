---
title: "gpsu server list"
linkTitle: "list"
description: "List the servers and whether each runs"
type: docs
---

List the servers and whether each runs

List the servers gpsu keeps. A server that did not start shows why. That is
often a password in Vault gpsu cannot reach.

## Usage

```text
gpsu server list [flags]
```

## Global flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
