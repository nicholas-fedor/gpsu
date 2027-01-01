---
title: "gpsu owner reset"
linkTitle: "reset"
description: "Give the owner back their access"
type: docs
---

Give the owner back their access

Give gpsu's owner back their access. It enables the owner's account and gives it the admin role.

It removes the owner's authenticator app and passkeys. It also removes their recovery codes. The owner adds a new second factor at their next sign-in.

It prints a one-time link that sets a new password. The link works for 24 hours. Using it ends the owner's other logins and tokens.

Run it on gpsu's host with the startup settings gpsu serve uses. gpsu serve can keep running.

The command changes only a database gpsu serve set up. It never creates or upgrades one.

Without an owner, set one up with the setup code in gpsu's log.

## Usage

```text
gpsu owner reset [flags]
```

## Examples

```bash
GPSU_PUBLIC_URL=https://gpsu.example.com GPSU_SEAL_KEY_FILE=/run/secrets/seal-key gpsu owner reset
```

## Flags

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--backup-dir` | string | `/var/lib/gpsu/backups` | directory the backups live in ($GPSU_BACKUP_DIR) |
| `--listen` | string | `:8080` | address of the web UI and the API ($GPSU_LISTEN) |
| `--metrics-listen` | string | `:9465` | address of /metrics and the health checks ($GPSU_METRICS_LISTEN) |
| `--pprof-api` | bool | | serve pprof to admins under the API ($GPSU_PPROF_API) |
| `--pprof-listen` | string | | address of pprof without sign-in, or none ($GPSU_PPROF_LISTEN) |
| `--public-url` | string | | URL users reach gpsu at, such as https://gpsu.example.com ($GPSU_PUBLIC_URL) |
| `--seal-key-file` | string | | file holding the seal key ($GPSU_SEAL_KEY_FILE) |
| `--seal-key-vault` | string | | seal key's key in Vault as [MOUNT:]PATH#KEY ($GPSU_SEAL_KEY_VAULT) |
| `--seal-previous-key-files` | string | | comma-separated files holding previous seal keys ($GPSU_SEAL_PREVIOUS_KEY_FILES) |
| `--seal-previous-key-vault` | string | | comma-separated previous seal keys' keys in Vault ($GPSU_SEAL_PREVIOUS_KEY_VAULT) |
| `--store-driver` | string | `sqlite` | database: sqlite or postgres ($GPSU_STORE_DRIVER) |
| `--store-path` | string | | SQLite database file (default /var/lib/gpsu/gpsu.db) ($GPSU_STORE_PATH) |
| `--store-uri-file` | string | | file holding the PostgreSQL connection URI ($GPSU_STORE_URI_FILE) |
| `--store-uri-vault` | string | | PostgreSQL URI's key in Vault as [MOUNT:]PATH#KEY ($GPSU_STORE_URI_VAULT) |
| `--trusted-proxies` | string | | comma-separated reverse proxies that name the client ($GPSU_TRUSTED_PROXIES) |
| `--vault-address` | string | | Vault's URL, which turns Vault on ($GPSU_VAULT_ADDRESS) |
| `--vault-allow-http` | bool | | permit an http:// Vault address ($GPSU_VAULT_ALLOW_HTTP) |
| `--vault-auth-method` | string | | Vault login: kubernetes, jwt, approle, or token ($GPSU_VAULT_AUTH_METHOD) |
| `--vault-auth-mount` | string | | where the auth method is mounted ($GPSU_VAULT_AUTH_MOUNT) |
| `--vault-auth-role` | string | | role Kubernetes and JWT auth log in as ($GPSU_VAULT_AUTH_ROLE) |
| `--vault-ca-file` | string | | PEM file of the only CA gpsu trusts for Vault ($GPSU_VAULT_CA_FILE) |
| `--vault-namespace` | string | | Vault namespace ($GPSU_VAULT_NAMESPACE) |
| `--vault-role-id` | string | | AppRole's role ID ($GPSU_VAULT_ROLE_ID) |
| `--vault-secret-id-file` | string | | file holding AppRole's secret ID ($GPSU_VAULT_SECRET_ID_FILE) |
| `--vault-server-name` | string | | name Vault's certificate must show ($GPSU_VAULT_SERVER_NAME) |
| `--vault-timeout` | string | | bound on each request to Vault ($GPSU_VAULT_TIMEOUT) |
| `--vault-token-file` | string | | file holding the JWT or the Vault token ($GPSU_VAULT_TOKEN_FILE) |
