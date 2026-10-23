---
title: "gpsu completion fish"
linkTitle: "fish"
description: "Generate the autocompletion script for fish"
type: docs
---

Generate the autocompletion script for fish

Generate the autocompletion script for the fish shell.

To load completions in your current shell session:

```text
gpsu completion fish | source
```

To load completions for every new session, execute once:

```text
gpsu completion fish > ~/.config/fish/completions/gpsu.fish
```

You will need to start a new shell for this setup to take effect.

## Usage

```text
gpsu completion fish [flags]
```

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--no-descriptions` | bool | | disable completion descriptions |
