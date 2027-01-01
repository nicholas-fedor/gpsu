---
title: "gpsu probe"
linkTitle: "probe"
description: "Log in to a BMC and report what it is and what its sensors read"
type: docs
---

Log in to a BMC and report what it is and what its sensors read

Log in to a BMC over IPMI-over-LAN and read its Device ID and every analog sensor. Read its DCMI power reading too. Then log out.

The probe changes nothing on the BMC. Use it before you add a server to check the address and the credentials. It also checks the cipher suites.

The report gives the number and the name of each sensor. It also gives the sensor's entity. Use them in the server's sensor selectors.

The user needs the Administrator privilege level for IPMI over LAN. Dell's fan commands require it.

## Usage

```text
gpsu probe [flags]
```

## Examples

```bash
# Probe an iDRAC with the password in a file.
gpsu probe --host idrac.example --username gpsu --password-file /run/secrets/idrac

# The same with settings from the environment.
GPSU_BMC_HOST=idrac.example GPSU_BMC_USERNAME=gpsu GPSU_BMC_PASSWORD_FILE=/run/secrets/idrac gpsu probe
```

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--cipher-suites` | string | `17,3` | cipher suites to propose in order of preference: 17, 3 ($GPSU_BMC_CIPHER_SUITES) |
| `--host` | string | | BMC host and optional port ($GPSU_BMC_HOST) |
| `--password-file` | string | | file holding the BMC password ($GPSU_BMC_PASSWORD_FILE, or the password itself in $GPSU_BMC_PASSWORD) |
| `--timeout` | duration | `2s` | timeout for one attempt of one exchange ($GPSU_BMC_TIMEOUT) |
| `--username` | string | | BMC user name ($GPSU_BMC_USERNAME) |
