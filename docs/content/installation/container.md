---
title: Container
description: The gpsu container image and what it expects
weight: 3
---

gpsu has no published image yet. Build one from a clone:

```bash
task dev:build
docker build -t gpsu bin/docker
```

`task dev:build` builds a Linux binary for your machine. It lays it out in `bin/docker` beside the Dockerfile.

The image holds only the gpsu binary with CA certificates and time zone data. It runs as user 65534. Its entry point is `gpsu` and its default command is `serve`.

| Path or port | Holds |
|---|---|
| `/etc/gpsu/config.yaml` | The [configuration file](/configuration/). Mount it read-only. |
| `/var/lib/gpsu` | The SQLite database and its backups. Mount a volume on local block storage. |
| `/run/secrets/…` | The seal key and the other secret files the configuration names |
| `9465` | Metrics at `/metrics` with `/healthz` and `/readyz` |
| `8080` | The web UI and the API when the `api` block listens there |

The image runs with a read-only root file system. A Kubernetes pod can use `readOnlyRootFilesystem: true` with every capability dropped.

```bash
docker run -d --name gpsu \
  --read-only \
  -v /srv/gpsu/config.yaml:/etc/gpsu/config.yaml:ro \
  -v /srv/gpsu/secrets:/run/secrets:ro \
  -v gpsu-data:/var/lib/gpsu \
  -p 9465:9465 -p 8080:8080 \
  gpsu serve --observe
```

Run one gpsu per set of servers. Two instances that control the same server undo each other's commands. On SIGTERM gpsu hands every server back to the iDRAC before it exits. Give it a stop timeout of a few seconds.
