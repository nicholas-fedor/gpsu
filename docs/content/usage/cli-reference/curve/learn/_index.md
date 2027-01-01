---
title: "gpsu curve learn"
linkTitle: "learn"
description: "Let gpsu propose revisions of a server's curve from its readings"
type: docs
---

Let gpsu propose revisions of a server's curve from its readings

Let gpsu propose revisions of a server's curve from its readings. Learning needs readings from while gpsu drove the fans. Passive mode therefore teaches it nothing.

A pinned curve stays as it is.

## Usage

```text
gpsu curve learn SERVER [flags]
```

## Global flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
