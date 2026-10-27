---
title: Seal Key
description: The key that encrypts the secrets gpsu keeps in its database
weight: 6
---

gpsu encrypts the secrets in its database with the key the `seal` block names. A copy of the database is useless without that key.

| Encrypted secret | Set in |
| --- | --- |
| Each server's iDRAC password | [Servers](/configuration/servers/#passwords) |
| Notification target URLs added in the web UI | [Notifications](/configuration/notifications/#targets-in-the-web-ui) |
| The identity provider's client secret | [Sign-In and the API](/configuration/sign-in/#identity-provider) |
| Each authenticator app's key | [Second factors](/configuration/sign-in/#second-factors) |

Without a seal key:

- server passwords must come from [Vault](/configuration/vault/)
- the identity provider's client secret must come from Vault
- admins can't add or change notification targets in the web UI
- no account can add an authenticator app, and gpsu asks no one to add one

> [!CAUTION]
> An account that has an authenticator app can't sign in while the seal key is missing. gpsu can't check its codes without the key.

## Set the key

```yaml {filename="config.yaml"}
seal:
  keyFile: /run/secrets/gpsu-seal-key
```

| Setting | Reads the key from |
| --- | --- |
| `keyFile` | A file that holds the key |
| `keyVault` | A key in [Vault](/configuration/vault/) |

The key needs at least 32 random characters. Make one with:

```bash
openssl rand -base64 48
```

> [!WARNING]
> Keep the key apart from the database and its backups. Anyone with both can decrypt every secret.

## Rotate the key

{{% steps %}}

### Add the new key

Put the new key in `keyFile` or `keyVault`.

### Keep the old key as a previous key

Add the old key to `previousKeyFiles` or `previousKeyVault`. Both take a list:

```yaml {filename="config.yaml"}
seal:
  keyFile: /run/secrets/gpsu-seal-key-2
  previousKeyFiles:
    - /run/secrets/gpsu-seal-key
```

### Restart gpsu

At startup, gpsu encrypts each secret again with the new key.

{{% /steps %}}

After the restart, you can remove the previous key. Backups made before the rotation still need it to restore passwords.

## Lost keys

gpsu can't decrypt a secret whose key is gone. Enter that secret again where you first set it:

| Secret | Enter it again with |
| --- | --- |
| A server's iDRAC password | `gpsu server edit r730xd --password` or **Settings › Servers** |
| A notification target URL | **Settings › Notifications** |
| The identity provider's client secret | **Settings › Sign-in** or `gpsu provider set` |
