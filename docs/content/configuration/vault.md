---
title: Secrets in Vault
description: Read every secret from HashiCorp Vault or OpenBao
weight: 5
---

gpsu can read its secrets from HashiCorp Vault or OpenBao. It needs no agent beside it. The `vault` block says how to reach Vault and log in. Each secret's `Vault` setting then names a key of a KV version 2 secret in place of its `File` setting:

```yaml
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

A server names its iDRAC password in Vault with `gpsu server add r730xd --password-vault gpsu/r730xd#password`. [Servers](/configuration/servers/#passwords) shows how.

## Logging in to Vault

| Auth `method` | Settings | Suits |
|---|---|---|
| `kubernetes` | `role` and `tokenFile` with a projected service account token | A pod in Kubernetes |
| `jwt` | `role` and `tokenFile` with a JWT Vault's JWT auth trusts | A pod when Vault cannot reach the API server |
| `approle` | `roleID` and `secretIDFile` | A host outside Kubernetes |
| `token` | `tokenFile` with a Vault token such as one Vault Agent keeps fresh | Development |

gpsu logs in again when two thirds of a token's lease have passed. It never renews a token. An AppRole secret ID must therefore stay usable for as long as gpsu runs. A secret ID limited to one use works only for the first login. So does a response-wrapped one. `mount` sets where the auth method is mounted when it is not at its default path. `caFile` pins the CA that Vault's certificate must chain to. gpsu then trusts no other CA. `serverName` overrides the name Vault's certificate must show. An `http://` address such as a Vault Agent listener on the loopback address needs `allowHTTP: true`. `namespace` and `timeout` are optional. gpsu never reads `VAULT_` or `BAO_` environment variables.

## Tokens and rotation

gpsu keeps its Vault token in memory only. It revokes the token when it stops. It logs in again before the token's lease ends. It also logs in again whenever Vault refuses the token. It reads the PostgreSQL URI and the OIDC client secret from `uriVault` and `clientSecretVault` once at startup. It reads each iDRAC password at every login. A rotation in Vault therefore reaches the next login. While Vault cannot be reached, gpsu logs in with the last password the iDRAC accepted. A secret in the configuration file that is missing at startup stops gpsu before it touches a fan. gpsu cannot log in to a server whose password is missing. That server's iDRAC keeps control of its fans.
