---
title: "CLI reference"
description: "Every gpsu command and flag generated from gpsu itself"
weight: 50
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
| [gpsu completion](/cli-reference/completion/) | Generate the autocompletion script for the specified shell |
| [gpsu completion bash](/cli-reference/completion/bash/) | Generate the autocompletion script for bash |
| [gpsu completion fish](/cli-reference/completion/fish/) | Generate the autocompletion script for fish |
| [gpsu completion powershell](/cli-reference/completion/powershell/) | Generate the autocompletion script for powershell |
| [gpsu completion zsh](/cli-reference/completion/zsh/) | Generate the autocompletion script for zsh |
| [gpsu curve](/cli-reference/curve/) | Read and change a server's curve |
| [gpsu curve export](/cli-reference/curve/export/) | Write the curve a server runs as YAML |
| [gpsu curve history](/cli-reference/curve/history/) | List a server's curve revisions newest first |
| [gpsu curve import](/cli-reference/curve/import/) | Save a YAML curve as a server's new revision and run it |
| [gpsu curve learn](/cli-reference/curve/learn/) | Let gpsu propose revisions of a server's curve from its readings |
| [gpsu curve pin](/cli-reference/curve/pin/) | Keep a server's curve so learning leaves it alone |
| [gpsu curve rollback](/cli-reference/curve/rollback/) | Run an earlier revision of a server's curve or its configured curve |
| [gpsu curve show](/cli-reference/curve/show/) | Show the curve a server runs |
| [gpsu curve unlearn](/cli-reference/curve/unlearn/) | Stop gpsu from proposing revisions of a server's curve |
| [gpsu curve unpin](/cli-reference/curve/unpin/) | Let learning propose revisions for a server again |
| [gpsu handoff](/cli-reference/handoff/) | Give fan control back to the iDRAC |
| [gpsu login](/cli-reference/login/) | Sign the command line in to a gpsu server |
| [gpsu logout](/cli-reference/logout/) | Forget the command line's sign-in |
| [gpsu mode](/cli-reference/mode/) | Change who controls a server's fans |
| [gpsu password](/cli-reference/password/) | Work with the passwords of local accounts |
| [gpsu password hash](/cli-reference/password/hash/) | Hash a password for a local account |
| [gpsu probe](/cli-reference/probe/) | Log in to a BMC and report what it is and what its sensors read |
| [gpsu serve](/cli-reference/serve/) | Control the fans of every configured server until stopped |
| [gpsu status](/cli-reference/status/) | Show who controls each server's fans and their latest readings |
| [gpsu version](/cli-reference/version/) | Print version |
