---
title: "gpsu mode"
linkTitle: "mode"
description: "Change who controls a server's fans"
type: docs
---

Change who controls a server's fans

Change who controls a server's fans on a running gpsu.

idrac hands them to the iDRAC. fixed holds a speed within the hard limits.
Both last for --for. Without it they last as long as the admin's default.
gpsu still hands the fans to the iDRAC past a hand-off temperature. curve
ends the override. The curve then sets the speed again.

--all hands every server to the iDRAC at once.

## Usage

```text
gpsu mode SERVER idrac|fixed PERCENT|curve [flags]
```

## Examples

```bash
# Hand r730xd's fans to the iDRAC for 30 minutes.
gpsu mode r730xd idrac --for 30m

# Hold r730xd's fans at 40%.
gpsu mode r730xd fixed 40

# Let the curve set r730xd's fans again.
gpsu mode r730xd curve

# Hand every server to the iDRAC.
gpsu mode --all idrac
```

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--all` | bool | | hand every server to the iDRAC for as long as the admin's default |
| `--for` | duration | | how long the override lasts as a duration like 30m (default: the admin's default) |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
