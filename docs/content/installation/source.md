---
title: Build from Source
description: Build the gpsu binary with Go and Task
weight: 2
---

gpsu is a single static binary. It has no published release yet. Build it with Go 1.27 or later and [Task](https://taskfile.dev/):

```bash
git clone https://github.com/nicholas-fedor/gpsu.git
cd gpsu
task build
```

`task build` writes the binary to `bin/gpsu`. `task install` installs it with `go install`. The web UI's templates and stylesheet are generated and committed. A plain `go build` therefore works from a clean clone too.

Then follow the [Quick Start](/getting-started/quick-start/).
