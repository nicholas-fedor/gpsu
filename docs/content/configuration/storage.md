---
title: Storage and Backups
description: The database, retention, and backups
weight: 3
---

gpsu keeps its data in SQLite or PostgreSQL. It backs up what admins set up every day.

## Database

The `store` block chooses SQLite or PostgreSQL:

{{< tabs >}}
{{< tab name="SQLite (default)" >}}

```yaml {filename="config.yaml"}
store:
  path: /var/lib/gpsu/gpsu.db
```

The file needs local block storage, such as a ReadWriteOnce volume.

> [!WARNING]
> Don't put the database on a network file system such as NFS. SQLite's write-ahead log doesn't work there.

{{< /tab >}}
{{< tab name="PostgreSQL" >}}

```yaml {filename="config.yaml"}
store:
  driver: postgres
  uriFile: /run/secrets/gpsu-db/uri
```

- gpsu reads the connection URI from `uriFile`, or from `uriVault` in [Vault](/configuration/vault/).
- `uriFile` can point at the mounted `uri` key of a CloudNativePG application secret.
- With PostgreSQL, gpsu needs a volume only for backups.

{{< /tab >}}
{{< /tabs >}}

Each reading records:

- every temperature sensor and fan sensor
- the power draw
- the fan speed the curve gave and the fan speed gpsu set
- how long the reading took

## Retention

| Data | Setting in `store` | Default |
| --- | --- | --- |
| Every reading | `rawRetention` | `336h` (2 weeks) |
| Five-minute summaries | `rollupRetention` | `9600h` (400 days) |

## Backups

Every day at 03:00, gpsu backs up everything admins have set up. It keeps the newest 14 backups. The time is in gpsu's local time zone. The `TZ` environment variable sets it.

```yaml {filename="config.yaml"}
backups:
  dir: /var/lib/gpsu/backups
  at: "03:00"   # "off" disables the daily backup
  keep: 14
```

A backup includes:

- users and their preferences
- local accounts and their password hashes
- second factors, with each authenticator app's secret and each passkey's credential encrypted, and only a hash of each recovery code
- settings
- themes admins added
- dashboards
- API tokens
- curve revisions
- servers and their encrypted passwords

A backup leaves out:

- readings
- sessions and logins
- overrides
- the audit log

gpsu also backs up before every restore and before every upgrade that changes the database.

> [!IMPORTANT]
> If gpsu can't write the backup before an upgrade, it doesn't start. If it can't write the backup before a restore, it doesn't restore. The database stays as it was.

## Restore

Admins restore from **Settings › Backups**.

{{% steps %}}

### Pick a backup

Choose a listed backup or upload a file.

### Review the changes

gpsu shows what would change. Choose what to restore.

### Confirm

gpsu backs up the current state first. It then restores what you chose.

{{% /steps %}}

| When you restore | What happens |
| --- | --- |
| A backup without curves or servers | The current curves or servers stay as they are. |
| Servers | Every server is replaced with the backup's. The **Servers** choice starts cleared when gpsu already has servers. |
| A server whose settings or password differ | Fan control restarts for that server. Its fans run in iDRAC auto for a moment. Other servers keep running. |
| Encrypted passwords | They stay encrypted with their original key. gpsu can read them only while that key is the seal key or a previous key. |

> [!TIP]
> If the key that encrypted a server's password is gone, enter the password again. Use `gpsu server edit r730xd --password` or **Settings › Servers**.
