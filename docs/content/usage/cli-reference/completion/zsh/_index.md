---
title: "gpsu completion zsh"
linkTitle: "zsh"
description: "Generate the autocompletion script for zsh"
type: docs
---

Generate the autocompletion script for zsh

Generate the autocompletion script for the zsh shell.

If shell completion is not already enabled in your environment you will need
to enable it.  You can execute the following once:

```text
echo "autoload -U compinit; compinit" >> ~/.zshrc
```

To load completions in your current shell session:

```text
source <(gpsu completion zsh)
```

To load completions for every new session, execute once:

**Linux:**

```text
gpsu completion zsh > "${fpath[1]}/_gpsu"
```

**macOS:**

```text
gpsu completion zsh > $(brew --prefix)/share/zsh/site-functions/_gpsu
```

You will need to start a new shell for this setup to take effect.

## Usage

```text
gpsu completion zsh [flags]
```

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--no-descriptions` | bool | | disable completion descriptions |
