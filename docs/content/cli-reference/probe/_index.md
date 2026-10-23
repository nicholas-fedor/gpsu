---
title: "gpsu probe"
linkTitle: "probe"
description: "Log in to a BMC and report what it is and what its sensors read"
type: docs
---

Log in to a BMC and report what it is and what its sensors read

Log in to a BMC over IPMI-over-LAN and read its Device ID, every analog
sensor, and its DCMI power reading. Then log out.

The probe changes nothing on the BMC. Use it to check the address,
credentials, and cipher suites before running the controller. Use it also to
find the sensor numbers, names, and entities to select in the configuration.
The user needs the Administrator privilege level for IPMI over LAN. Dell's
fan commands require it.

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
