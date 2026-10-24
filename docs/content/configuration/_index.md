---
title: Configuration
description: The configuration file and every block it holds
weight: 3
type: docs
cascade:
  type: docs
---

`gpsu serve` reads one YAML file. It is `/etc/gpsu/config.yaml` unless `--config` or `$GPSU_CONFIG` names another. gpsu refuses unknown keys, duplicate keys, and values of the wrong type. The file says how gpsu starts. It holds the database, the listeners, sign-in, and where secrets come from. Every block has defaults. An empty file starts gpsu with no API.

The servers gpsu controls live in its database instead. An admin manages them in the web UI under Settings › Servers. The `gpsu server` command and the API do the same. A typical file turns on the API and names a seal key for the servers' passwords:

```yaml
api:
  publicURL: https://gpsu.example
  oidc:
    issuer: https://id.example
    clientID: gpsu
    clientSecretFile: /run/secrets/oidc/secret
  roles:
    admins: [gpsu-admins]
seal:
  keyFile: /run/secrets/gpsu-seal-key
```

| Block | Covers | Page |
|---|---|---|
| `api`, `overrides` | The web UI, the API, and sign-in | [Sign-in and the API](/configuration/sign-in/) |
| `seal` | The key that seals secrets in the database | [Sealed Secrets](/configuration/seal/) |
| `store`, `backups` | The database, retention, and backups | [Storage and backups](/configuration/storage/) |
| `vault` | Secrets from HashiCorp Vault or OpenBao | [Secrets in Vault](/configuration/vault/) |
| `notifications` | Alerts through shoutrrr | [Notifications](/configuration/notifications/) |
| `learning` | How curves learn from readings | [Learning](/configuration/learning/) |
| `metrics`, `profiling` | Metrics, health checks, logs, and pprof | [Monitoring](/configuration/monitoring/) |

Each server and its hard limits are set with `gpsu server`. [Servers](/configuration/servers/) and [Hard limits](/configuration/limits/) describe them.

Every secret in the file comes from a file or from Vault. A setting named `<name>File` reads a file such as a mounted Kubernetes secret. A setting named `<name>Vault` reads a key in Vault instead. The configuration file itself never holds a secret.
