---
title: Sealed Secrets
description: The key that seals the secrets gpsu keeps in its database
weight: 6
---

gpsu keeps some secrets in its database. Each server's iDRAC password is one. Notification targets added in the web UI are others. gpsu seals each one with a key from the `seal` block. A copy of the database then holds no usable credential. Without a key, a server can only name its password in [Vault](/configuration/vault/).

```yaml
seal:
  keyFile: /run/secrets/gpsu-seal-key
```

`keyFile` names a file that holds the key. `keyVault` names a key in [Vault](/configuration/vault/) instead. The key needs at least 32 random characters. `openssl rand -base64 48` makes a suitable key.

To rotate the key, put the new one in `keyFile` and list the old one under `previousKeyFiles`. List an old key in Vault under `previousKeyVault` instead. gpsu seals each secret again under the new key when it starts. A secret whose key is gone cannot be opened. It must be entered again.

Keep the key apart from the database and its backups. Anyone with both can open every sealed secret.
