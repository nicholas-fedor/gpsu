---
title: Build from Source
description: Build the gpsu binary with Go and Task
weight: 2
---

gpsu builds to a single static binary.

| Requirement | Version |
| --- | --- |
| [Go](https://go.dev/dl/) | 1.27.3 or later |
| [Task](https://taskfile.dev/installation/) | 3.x |

```bash
git clone https://github.com/nicholas-fedor/gpsu.git
cd gpsu
task build
```

| Command | Result |
| --- | --- |
| `task build` | Writes the binary to `bin/gpsu` |
| `task install` | Installs the binary to `$GOBIN` or `$GOPATH/bin` |

You can also build with plain `go build`. The repository includes the generated web UI files.

Next, follow the [Quick Start](/getting-started/quick-start/).
