---
title: "gpsu curve"
linkTitle: "curve"
description: "Read and change a server's curve"
type: docs
---

Read and change a server's curve

Read and change the curve a server runs on a running gpsu. Every change is a
revision. The configuration file's curve is where each server starts.
Only admins change curves. The hard limits govern every speed a curve gives.

## Usage

```text
gpsu curve [flags]
gpsu curve [command]
```

## Examples

```bash
# Show the curve r730xd runs. Then show its history.
gpsu curve show r730xd
gpsu curve history r730xd

# Export the curve. Edit it and save it as a new revision.
gpsu curve export r730xd > curve.yaml
gpsu curve import r730xd curve.yaml --reason "quieter at idle"

# Go back to revision 3. Then go back to the configured curve.
gpsu curve rollback r730xd 3
gpsu curve rollback r730xd configured
```

## Commands

| Command | Description |
| --- | --- |
| [gpsu curve export](/usage/cli-reference/curve/export/) | Write the curve a server runs as YAML |
| [gpsu curve history](/usage/cli-reference/curve/history/) | List a server's curve revisions newest first |
| [gpsu curve import](/usage/cli-reference/curve/import/) | Save a YAML curve as a server's new revision and run it |
| [gpsu curve learn](/usage/cli-reference/curve/learn/) | Let gpsu propose revisions of a server's curve from its readings |
| [gpsu curve pin](/usage/cli-reference/curve/pin/) | Keep a server's curve so learning leaves it alone |
| [gpsu curve rollback](/usage/cli-reference/curve/rollback/) | Run an earlier revision of a server's curve or its configured curve |
| [gpsu curve show](/usage/cli-reference/curve/show/) | Show the curve a server runs |
| [gpsu curve unlearn](/usage/cli-reference/curve/unlearn/) | Stop gpsu from proposing revisions of a server's curve |
| [gpsu curve unpin](/usage/cli-reference/curve/unpin/) | Let learning propose revisions for a server again |

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--server` | string | | gpsu server URL such as https://gpsu.example ($GPSU_SERVER) |
