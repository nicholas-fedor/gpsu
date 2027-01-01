---
title: "gpsu mode"
linkTitle: "mode"
description: "Change who controls a server's fans"
type: docs
---

Change who controls a server's fans

Change who controls a server's fans on a running gpsu.

idrac hands them off to the iDRAC. fixed holds a speed within the hard limits. While a fixed speed holds, a temperature past a limit still runs the fans at their maximum.

Both overrides last for --for. Without it they last as long as the admin's default.

curve ends the override. The curve then sets the speed again.

--all hands off every server's fans to the iDRAC at once.

## Usage

```text
gpsu mode SERVER idrac|fixed PERCENT|curve [flags]
```

## Examples

```bash
# Hand off r730xd's fans to the iDRAC for 30 minutes.
gpsu mode r730xd idrac --for 30m

# Hold r730xd's fans at 40%.
gpsu mode r730xd fixed 40

# Let the curve set r730xd's fans again.
gpsu mode r730xd curve

# Hand off every server's fans to the iDRAC.
gpsu mode --all idrac
```

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--all` | bool | | hand off every server's fans to the iDRAC for the admin's Hand off all duration |
| `--for` | duration | | how long the override lasts as a duration like 30m (default: the admin's default) |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
