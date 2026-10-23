---
title: Configuration
description: The configuration file and every block it holds
weight: 3
type: docs
cascade:
  type: docs
---

`gpsu serve` reads one YAML file. It is `/etc/gpsu/config.yaml` unless `--config` or `$GPSU_CONFIG` names another. gpsu refuses unknown keys, duplicate keys, and values of the wrong type. A file needs only the servers:

```yaml
servers:
  - name: r730xd
    host: idrac.example
    username: gpsu
    passwordFile: /run/secrets/idrac/password
    template: balanced
```

| Block | Covers | Page |
|---|---|---|
| `servers` | Each iDRAC, its login, and its policy | [Servers](/configuration/servers/) |
| `servers[].limits` | The hard limits around every speed | [Hard limits](/configuration/limits/) |
| `store`, `backups` | The database, retention, and backups | [Storage and backups](/configuration/storage/) |
| `api`, `overrides` | The web UI, the API, and sign-in | [Sign-in and the API](/configuration/sign-in/) |
| `vault` | Secrets from HashiCorp Vault or OpenBao | [Secrets in Vault](/configuration/vault/) |
| `seal` | The key that seals secrets in the database | [Sealed Secrets](/configuration/seal/) |
| `notifications` | Alerts through shoutrrr | [Notifications](/configuration/notifications/) |
| `learning` | How curves learn from readings | [Learning](/configuration/learning/) |
| `metrics`, `profiling` | Metrics, health checks, logs, and pprof | [Monitoring](/configuration/monitoring/) |

Every secret comes from a file or from Vault. A setting named `<name>File` reads a file such as a mounted Kubernetes secret. A setting named `<name>Vault` reads a key in Vault instead. The configuration file itself never holds a secret.
