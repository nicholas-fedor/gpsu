---
title: "CLI Reference"
description: "Every gpsu command and flag generated from gpsu itself"
weight: 7
type: docs
---

gpsu keeps Dell PowerEdge servers quiet by setting their fan speed from
their own temperature sensors. It talks to each server's iDRAC over
IPMI-over-LAN. It runs in a container or anywhere else that can reach the
iDRAC.

When gpsu cannot read the sensors, it hands fan control back to the iDRAC.
A temperature past a configured limit runs the fans at their maximum.

`task docs` generates these pages from gpsu's command tree. `gpsu COMMAND --help` prints the same text in the terminal.

## Usage

```text
gpsu
gpsu [command]
```

## Commands

| Command | Description |
| --- | --- |
| [gpsu completion](/usage/cli-reference/completion/) | Generate the autocompletion script for the specified shell |
| [gpsu completion bash](/usage/cli-reference/completion/bash/) | Generate the autocompletion script for bash |
| [gpsu completion fish](/usage/cli-reference/completion/fish/) | Generate the autocompletion script for fish |
| [gpsu completion powershell](/usage/cli-reference/completion/powershell/) | Generate the autocompletion script for powershell |
| [gpsu completion zsh](/usage/cli-reference/completion/zsh/) | Generate the autocompletion script for zsh |
| [gpsu curve](/usage/cli-reference/curve/) | Read and change a server's curve |
| [gpsu curve export](/usage/cli-reference/curve/export/) | Write the curve a server runs as YAML |
| [gpsu curve history](/usage/cli-reference/curve/history/) | List a server's curve revisions newest first |
| [gpsu curve import](/usage/cli-reference/curve/import/) | Save a YAML curve as a server's new revision and run it |
| [gpsu curve learn](/usage/cli-reference/curve/learn/) | Let gpsu propose revisions of a server's curve from its readings |
| [gpsu curve pin](/usage/cli-reference/curve/pin/) | Keep a server's curve so learning leaves it alone |
| [gpsu curve rollback](/usage/cli-reference/curve/rollback/) | Run an earlier revision of a server's curve or its configured curve |
| [gpsu curve show](/usage/cli-reference/curve/show/) | Show the curve a server runs |
| [gpsu curve unlearn](/usage/cli-reference/curve/unlearn/) | Stop gpsu from proposing revisions of a server's curve |
| [gpsu curve unpin](/usage/cli-reference/curve/unpin/) | Let learning propose revisions for a server again |
| [gpsu handoff](/usage/cli-reference/handoff/) | Give fan control back to the iDRAC |
| [gpsu login](/usage/cli-reference/login/) | Sign the command line in to a gpsu server |
| [gpsu logout](/usage/cli-reference/logout/) | Forget the command line's sign-in |
| [gpsu mode](/usage/cli-reference/mode/) | Change who controls a server's fans |
| [gpsu owner](/usage/cli-reference/owner/) | Manage the admin who owns gpsu |
| [gpsu owner reset](/usage/cli-reference/owner/reset/) | Give the owner back their access |
| [gpsu password](/usage/cli-reference/password/) | Work with the passwords of local accounts |
| [gpsu password hash](/usage/cli-reference/password/hash/) | Hash a password for a local account |
| [gpsu probe](/usage/cli-reference/probe/) | Log in to a BMC and report what it is and what its sensors read |
| [gpsu provider](/usage/cli-reference/provider/) | Manage the identity provider users sign in through |
| [gpsu provider remove](/usage/cli-reference/provider/remove/) | Remove the identity provider and sign out its users |
| [gpsu provider set](/usage/cli-reference/provider/set/) | Set the identity provider or change it |
| [gpsu provider show](/usage/cli-reference/provider/show/) | Show the identity provider |
| [gpsu serve](/usage/cli-reference/serve/) | Control the fans of every server until stopped |
| [gpsu server](/usage/cli-reference/server/) | Manage the servers gpsu controls |
| [gpsu server add](/usage/cli-reference/server/add/) | Add a server and start its controller |
| [gpsu server edit](/usage/cli-reference/server/edit/) | Change a server's settings and restart its controller |
| [gpsu server list](/usage/cli-reference/server/list/) | List the servers and whether each runs |
| [gpsu server remove](/usage/cli-reference/server/remove/) | Hand a server's fans back to the iDRAC and remove it |
| [gpsu server show](/usage/cli-reference/server/show/) | Show every setting of a server |
| [gpsu server test](/usage/cli-reference/server/test/) | Read a server's BMC and show the sensors gpsu reads |
| [gpsu status](/usage/cli-reference/status/) | Show who controls each server's fans and their latest readings |
| [gpsu version](/usage/cli-reference/version/) | Print version |
