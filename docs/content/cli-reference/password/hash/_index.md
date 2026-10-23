---
title: "gpsu password hash"
linkTitle: "hash"
description: "Hash a password for a local account"
type: docs
---

Hash a password for a local account

Hash a password for a local account in the configuration file. At a
terminal, it asks for the password twice without showing it. Otherwise it
reads the first line of standard input. It writes an Argon2id hash for the
account's passwordHashFile or passwordHashVault.

A password has at least 15 characters.

## Usage

```text
gpsu password hash
```

## Examples

```bash
gpsu password hash > secrets/admin-password-hash
```
