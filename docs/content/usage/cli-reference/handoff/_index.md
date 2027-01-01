---
title: "gpsu handoff"
linkTitle: "handoff"
description: "Hand off a server's fans to the iDRAC"
type: docs
---

Hand off a server's fans to the iDRAC

Hand off a server's fans to the iDRAC's own thermal algorithm.

This is the emergency stop. It logs in to the iDRAC on its own. It therefore works while gpsu serve is stopped or broken.

The iDRAC runs the fans until gpsu serve takes them again.

## Usage

```text
gpsu handoff [flags]
```

## Examples

```bash
# Hand off the fans with the password in a file.
gpsu handoff --host idrac.example --username gpsu --password-file /run/secrets/idrac
```

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--cipher-suites` | string | `17,3` | cipher suites to propose in order of preference: 17, 3 ($GPSU_BMC_CIPHER_SUITES) |
| `--host` | string | | BMC host and optional port ($GPSU_BMC_HOST) |
| `--password-file` | string | | file holding the BMC password ($GPSU_BMC_PASSWORD_FILE, or the password itself in $GPSU_BMC_PASSWORD) |
| `--timeout` | duration | `2s` | timeout for one attempt of one exchange ($GPSU_BMC_TIMEOUT) |
| `--username` | string | | BMC user name ($GPSU_BMC_USERNAME) |
