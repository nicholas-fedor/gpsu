---
title: Secrets in Vault
description: Reading secrets from HashiCorp Vault or OpenBao
weight: 5
---

gpsu reads secrets from HashiCorp Vault or OpenBao directly. You don't need to run Vault Agent. On this page, Vault means either one.

The `vault` block says how to reach Vault and log in. Then use a secret's `<name>Vault` setting in place of its `<name>File` setting. It names a key in a KV version 2 secret:

```yaml {filename="config.yaml"}
vault:
  address: https://vault.example:8200
  caFile: /etc/gpsu/vault-ca.pem
  auth:
    method: kubernetes
    role: gpsu
    tokenFile: /var/run/secrets/vault/token
store:
  driver: postgres
  uriVault: {mount: secret, path: gpsu/database, key: uri}
```

In the file, a key is an object with `mount`, `path`, and `key`. On the command line, it's `[MOUNT:]PATH#KEY`.

iDRAC passwords aren't in the file. Name a server's Vault key when you add it:

```bash
gpsu server add r730xd --password-vault gpsu/r730xd#password
```

See [server passwords](/configuration/servers/#passwords).

## Log in to Vault

| `auth.method` | Settings | Best for |
| --- | --- | --- |
| `kubernetes` | `role` and `tokenFile`. The file holds a projected service account token. | A pod in Kubernetes |
| `jwt` | `role` and `tokenFile`. The file holds a JWT that Vault's JWT auth trusts. | A pod when Vault can't reach the Kubernetes API server |
| `approle` | `roleID` and `secretIDFile` | A host outside Kubernetes |
| `token` | `tokenFile`. The file holds a Vault token, such as one Vault Agent keeps fresh. | Testing |

gpsu reads `tokenFile` again at each login. A rotated file is therefore used.

> [!WARNING]
> gpsu never renews a token. It logs in again instead. An AppRole secret ID must therefore stay usable for as long as gpsu runs. A single-use or response-wrapped secret ID works only for the first login.

## Settings

| Setting | Default | Description |
| --- | --- | --- |
| `address` | | The URL of the Vault server |
| `auth.mount` | The method's name | The auth method's mount path. Set it when the method isn't at its default path. |
| `caFile` | | A CA file. Vault's certificate must chain to this CA. |
| `serverName` | | The name to verify in Vault's certificate when it differs from the host in `address` |
| `allowHTTP` | `false` | Allows an `http://` address, such as a Vault Agent listener on the loopback address |
| `namespace` | | The Vault namespace |
| `timeout` | `5s` | How long one request may take |

gpsu never reads `VAULT_` or `BAO_` environment variables. Set everything in the `vault` block.

## Tokens

- gpsu keeps its Vault token in memory only.
- It logs in again when two thirds of the token's TTL have passed.
- It also logs in again whenever Vault refuses the token.
- It revokes the token when it stops.

## When each secret is read

| Secret | When gpsu reads it |
| --- | --- |
| PostgreSQL URI (`uriVault`) | Once at startup |
| Seal key (`keyVault`) | Once at startup |
| Notification URLs (`urlVault`) | Once at startup |
| OIDC client secret (`clientSecretVault`) | At each start |
| Local password hashes (`passwordHashVault`) | Once, at the first start with a new database |
| Each iDRAC password | At each iDRAC login. A rotated password takes effect at the next login. |

## When Vault or a secret is missing

| If | Then |
| --- | --- |
| Vault can't be reached | gpsu logs in to each iDRAC with the last password that iDRAC accepted. |
| A secret the configuration file names is missing at startup | gpsu doesn't start. It changes no fan speed. |
| A server's password is missing | gpsu can't log in. That server stays in iDRAC auto. |
