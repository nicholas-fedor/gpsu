---
title: "gpsu provider remove"
linkTitle: "remove"
description: "Remove the identity provider and sign out its users"
type: docs
---

Remove the identity provider and sign out its users

Remove the identity provider. Every user of the provider is signed out. Their logins and tokens end.

Only local accounts sign in afterwards. The users stay listed with their roles.

## Usage

```text
gpsu provider remove [flags]
```

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--yes` | bool | | remove it and sign out every user of the provider |

## Global flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
