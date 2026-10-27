---
title: Container
description: The gpsu container image and what it expects
weight: 3
---

The image is published for `linux/amd64` and `linux/arm64`:

{{< tabs >}}
{{< tab name="GitHub Container Registry" >}}

```bash
docker pull ghcr.io/nicholas-fedor/gpsu
```

{{< /tab >}}
{{< tab name="Docker Hub" >}}

```bash
docker pull nickfedor/gpsu
```

{{< /tab >}}
{{< /tabs >}}

Each release is tagged `latest`, by major version such as `1`, by minor version such as `1.2`, and by full version such as `1.2.3`. Pin a version tag in production.

## Image details

| Item | Value |
| --- | --- |
| Contents | The gpsu binary, CA certificates, and time zone data |
| User | `65534` (nobody) |
| Entry point | `/gpsu` |
| Default command | `serve` |
| Root file system | Can be mounted read-only |

## Mounts

| Path | Contents |
| --- | --- |
| `/etc/gpsu/config.yaml` | The [configuration file](/configuration/), mounted read-only |
| `/var/lib/gpsu` | The SQLite database and its backups, on a local volume |
| `/run/secrets/` | Secret files such as the seal key |

> [!WARNING]
> SQLite needs local storage. Don't put `/var/lib/gpsu` on a network file system.

## Ports

| Port | Serves |
| --- | --- |
| `9465` | Metrics at `/metrics` and health checks at `/healthz` and `/readyz` |
| `8080` | The web UI and the API, at the `api.listen` address in the [configuration file](/configuration/sign-in/) |

## Run it

```bash
docker run -d --name gpsu \
  --read-only \
  --stop-timeout 30 \
  -v /srv/gpsu/config.yaml:/etc/gpsu/config.yaml:ro \
  -v /srv/gpsu/secrets:/run/secrets:ro \
  -v gpsu-data:/var/lib/gpsu \
  -p 9465:9465 -p 8080:8080 \
  ghcr.io/nicholas-fedor/gpsu
```

Read the setup code from the log with `docker logs gpsu`. Then follow the [Quick Start](/getting-started/quick-start/#set-up-the-owner-account).

> [!NOTE]
> `docker stop` sends `SIGTERM`. gpsu then hands off every server's fans to the iDRAC before it exits. `--stop-timeout 30` gives it time to finish.

In Kubernetes, set `readOnlyRootFilesystem: true` and drop every capability.

> [!IMPORTANT]
> Let only one gpsu instance control each server. Two instances undo each other's fan commands.
