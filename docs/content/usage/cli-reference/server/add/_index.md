---
title: "gpsu server add"
linkTitle: "add"
description: "Add a server and start its fan control"
type: docs
---

Add a server and start its fan control

Add a server and start its fan control at once. A name has lowercase letters, digits, dots, dashes, and underscores. It can't change later.

--host and --username are required. --template is required too. Every other setting has a default.

Without --password-vault, gpsu asks for the BMC password.

## Usage

```text
gpsu server add NAME [flags]
```

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--anticipation` | string | | ramp the fans before load that recurs daily: off, record, alternate, or on (default off) |
| `--anticipation-lead` | string | | how long before expected load anticipation starts such as 1m (default 1m) |
| `--anticipation-ramp` | string | | points of fan speed anticipation adds for each 10 W of expected load (default 4) |
| `--cipher-suites` | string | | cipher suites to propose in order such as 17,3 |
| `--cpu-sensor` | stringArray | | a CPU sensor selector such as entity=3. Repeat it for several. They replace the CPU selectors |
| `--default-sensors` | bool | | return every sensor selector to its default first |
| `--exhaust-sensor` | string | | the exhaust sensor as a selector such as number=1, or none |
| `--handoff-after` | string | | time the fans run at a maximum below 100% before a handoff if a temperature keeps rising |
| `--handoff-hold` | string | | least time control stays with the iDRAC or the fans stay at their maximum |
| `--host` | string | | the BMC's address with an optional port |
| `--hysteresis` | string | | degrees the temperature must fall before the fans slow (default: the template's) |
| `--inlet-hold` | string | | wait for a new inlet reading to last before offsets use it: off, record, or on (default off) |
| `--inlet-hold-time` | string | | how long a new inlet reading must last such as 30m (default 30m) |
| `--inlet-sensor` | string | | the inlet sensor as a selector such as "name=Inlet Temp", or none |
| `--interval` | string | | time between readings such as 5s |
| `--max-fall-per-minute` | string | | most the fan speed falls in a minute in percent |
| `--max-percent` | string | | fastest fan speed gpsu sets in percent |
| `--min-percent` | string | | slowest fan speed gpsu sets in percent |
| `--passive` | bool | | decide and record fan speeds without sending any fan command |
| `--password-vault` | string | | read the password from this key in Vault as [MOUNT:]PATH#KEY in place of a stored one |
| `--pcie-cooling` | string | | the iDRAC's cooling response to third-party PCIe cards: enabled, disabled, or unchanged |
| `--privilege` | string | | user, operator, or administrator (default administrator) |
| `--reassert-every` | string | | how often gpsu sends the current command again |
| `--return-margin` | string | | degrees below its limit the control temperature must fall for the curve to take over |
| `--template` | string | | the policy the server starts from: quiet, balanced, performance, or r730xd-legacy |
| `--timeout` | string | | longest one exchange with the BMC may take such as 2s |
| `--username` | string | | the BMC user name |

## Global flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
