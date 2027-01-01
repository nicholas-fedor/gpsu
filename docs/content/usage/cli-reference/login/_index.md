---
title: "gpsu login"
linkTitle: "login"
description: "Sign the command line in to a gpsu server"
type: docs
---

Sign the command line in to a gpsu server

Sign in to a running gpsu with its identity provider. gpsu prints a link and a code.

Open the link on any device. Sign in there and approve.

The sign-in is kept in the XDG state directory. Only you can read it.

The other commands then use it. Its refresh token keeps it working until the identity provider ends it.

## Usage

```text
gpsu login [flags]
```

## Examples

```bash
# Sign in to gpsu.example.
gpsu login --server https://gpsu.example

# Sign in again to the server you last signed in to.
gpsu login
```

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
