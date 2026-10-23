---
title: "gpsu completion bash"
linkTitle: "bash"
description: "Generate the autocompletion script for bash"
type: docs
---

Generate the autocompletion script for bash

Generate the autocompletion script for the bash shell.

This script depends on the 'bash-completion' package.
If it is not installed already, you can install it via your OS's package manager.

To load completions in your current shell session:

```text
source <(gpsu completion bash)
```

To load completions for every new session, execute once:

**Linux:**

```text
gpsu completion bash > /etc/bash_completion.d/gpsu
```

**macOS:**

```text
gpsu completion bash > $(brew --prefix)/etc/bash_completion.d/gpsu
```

You will need to start a new shell for this setup to take effect.

## Usage

```text
gpsu completion bash
```

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--no-descriptions` | bool | | disable completion descriptions |
