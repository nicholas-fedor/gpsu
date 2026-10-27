---
title: Configuration
description: Where gpsu's settings live and the blocks of its configuration file
weight: 3
type: docs
cascade:
  type: docs
---

gpsu's settings live in two places:

| Where | Holds | Changed with | Takes effect |
| --- | --- | --- | --- |
| The configuration file | Startup settings such as the database, listeners, sign-in, and secret sources | Editing the file | After a restart |
| gpsu's database | Servers, curves, users, and the settings admins change in the web UI | The web UI, `gpsu` commands, or the API | At once |

## The configuration file

`gpsu serve` reads one YAML file. The flag wins over the variable. Both win over the default:

| Set by | Value |
| --- | --- |
| Flag | `--config` |
| Environment | `GPSU_CONFIG` |
| Default | `/etc/gpsu/config.yaml` |

- Every block has defaults. An empty file starts gpsu with the web UI and the API disabled. Add the `api` block to manage servers.
- gpsu doesn't start if the file has an unknown key, a duplicate key, or a value of the wrong type.

A typical file enables the web UI and the API. It also names the seal key:

```yaml {filename="config.yaml"}
api:
  publicURL: https://gpsu.example.com
seal:
  keyFile: /run/secrets/gpsu-seal-key
```

## Blocks

| Block | Covers | Page |
| --- | --- | --- |
| `api` | The web UI, the API, and sign-in | [Sign-In and the API](/configuration/sign-in/) |
| `seal` | The key that encrypts secrets in the database | [Seal Key](/configuration/seal/) |
| `store`, `backups` | The database and where backups live | [Storage and Backups](/configuration/storage/) |
| `vault` | Secrets from HashiCorp Vault or OpenBao | [Secrets in Vault](/configuration/vault/) |
| `metrics`, `profiling` | Metrics, health checks, and pprof | [Monitoring](/configuration/monitoring/) |

These live in the database instead:

| Settings | Page |
| --- | --- |
| Servers and their hard limits | [Servers](/configuration/servers/), [Hard Limits](/configuration/limits/) |
| Notification targets and delivery rules | [Notifications](/configuration/notifications/) |
| How curves learn | [Learning](/configuration/learning/) |
| Backups and history retention | [Storage and Backups](/configuration/storage/) |

## Secrets

The configuration file never holds a secret. Each secret has two settings. Use one of them:

| Setting | Reads the secret from |
| --- | --- |
| `<name>File` | A file, such as a mounted Kubernetes secret |
| `<name>Vault` | A key in [Vault](/configuration/vault/) |
