---
title: "gpsu handoff"
linkTitle: "handoff"
description: "Give fan control back to the iDRAC"
type: docs
---

Give fan control back to the iDRAC

Give fan control back to the iDRAC's own thermal algorithm.

This is the emergency stop. It logs in on its own, so it works while the
controller is stopped or broken. It leaves the fans to the iDRAC until a
controller takes them again.

## Usage

```text
gpsu handoff [flags]
```

## Examples

```bash
# Hand fan control back with the password in a file.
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
