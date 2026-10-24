---
title: "gpsu provider show"
linkTitle: "show"
description: "Show the identity provider"
type: docs
---

Show the identity provider

Show the identity provider and the groups mapped to each role. It also shows
the redirect URL the web client must allow. The client secret is never
shown.

## Usage

```text
gpsu provider show [flags]
```

## Global flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
