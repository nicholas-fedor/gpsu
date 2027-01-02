---
title: Storage and Backups
description: The database, retention, and backups
weight: 3
---

gpsu keeps its data in SQLite or PostgreSQL. It backs up what admins set up every day.

## Database

`GPSU_STORE_DRIVER` chooses SQLite or PostgreSQL:

{{< tabs >}}
{{< tab name="SQLite (default)" >}}

```bash
GPSU_STORE_PATH=/var/lib/gpsu/gpsu.db
```

| Variable | Flag | Default |
| --- | --- | --- |
| `GPSU_STORE_PATH` | `--store-path` | `/var/lib/gpsu/gpsu.db` |

The file needs local block storage, such as a ReadWriteOnce volume.

> [!WARNING]
> Don't put the database on a network file system such as NFS. SQLite's write-ahead log doesn't work there.

{{< /tab >}}
{{< tab name="PostgreSQL" >}}

```bash
GPSU_STORE_DRIVER=postgres
GPSU_STORE_URI_FILE=/run/secrets/gpsu-db/uri
```

- gpsu reads the connection URI from `GPSU_STORE_URI_FILE`, or from `GPSU_STORE_URI_VAULT` in [Vault](/configuration/vault/).
- `GPSU_STORE_URI_FILE` can point at the mounted `uri` key of a CloudNativePG application secret.
- With PostgreSQL, gpsu needs a volume only for backups.

{{< /tab >}}
{{< /tabs >}}

Each reading records:

- every temperature sensor and fan sensor
- the power draw
- the fan speed the curve gave, including any anticipation ramp
- the fan speed gpsu set
- the points [anticipation](/configuration/servers/#anticipation) added and would add, while it runs
- how long the reading took

## Retention

Admins set how long history stays under **History** on **Settings › Backups**, or at [`/api/v1/settings/history`](/api/#history-retention).

| Setting | Default | Accepts |
| --- | --- | --- |
| Each reading | 14 days | 1, 3, 7, 14, 30, 60, or 90 days |
| 5-minute summaries | 400 days | 90, 180, or 400 days, or 2 or 5 years |

- gpsu deletes older history within the hour. [Alerts](/configuration/monitoring/#alerts) can tell you when that fails.
- Charts read the five-minute summaries for any range past each reading's limit.
- Charts also read the summaries when each point covers about five minutes or more. A full-width chart of 24 hours is one example.
- Learning reads no further back than each reading stays.

## Backups

gpsu backs up everything admins have set up once a day. Admins set when and how many backups stay under **Automatic backups** on **Settings › Backups**, or at [`/api/v1/settings/backups`](/api/#backup-settings).

| Setting | Default | Accepts |
| --- | --- | --- |
| Daily backup | Enabled | Enabled, Disabled |
| Time | `03:00` | Any time of day |
| Backups kept | 14 | 3, 7, 14, 30, 60, or 90 |

- The time is in gpsu's local time zone. The `TZ` environment variable sets it.
- A new time applies at once. The next backup runs at the new time.
- Older backups past the number kept are deleted after the next backup. Every kind of backup counts.
- The newest backup from before an upgrade and the newest from before a restore always stay. Manual and uploaded backups never push them out.

`GPSU_BACKUP_DIR` sets where backups live. It defaults to `/var/lib/gpsu/backups`. Its flag is `--backup-dir`.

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
- handoffs an iDRAC still has to take
- the audit log

gpsu also backs up before every restore and before every upgrade that changes the database.

> [!IMPORTANT]
> If gpsu can't write the backup before an upgrade, it doesn't start. If it can't write the backup before a restore, it doesn't restore. The database stays as it was.

If gpsu can't write a backup you make or upload, the page that follows says why, such as a full disk. The same goes for the backup before a restore. The log has the full error.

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
| Any backup | The current owner of gpsu stays the owner. |
| Users or API tokens, when you aren't the owner | The owner's account and API tokens stay as they are. The account covers their role and sign-in methods. It also covers their preferences. |
| Users, when you are the owner | Your own account is restored too. gpsu refuses if the backup has you as anything but an enabled admin with a local password. |
| An edited backup with a clashing or incomplete entry, such as a setting listed twice | Nothing is restored. The page names the entry. |
| Users who were signed out everywhere since the backup | Their earlier logins and API tokens stay ended. |
| Encrypted passwords | They stay encrypted with their original key. gpsu can read them only while that key is the seal key or a previous key. |

> [!TIP]
> If the key that encrypted a server's password is gone, enter the password again. Use `gpsu server edit r730xd --password` or **Settings › Servers**.

## Go back to an earlier version

An earlier gpsu doesn't start on a database that a newer one has upgraded. The backup from before the upgrade brings your setup back.

{{% steps %}}

### Stop gpsu

Read the warnings in its log. Each names an iDRAC that hasn't taken its fans back. That includes the iDRAC of a server you moved or removed.

- The warnings at the end cover every handoff gpsu was still trying.
- A warning at the start covers a handoff gpsu couldn't resume.

### Hand off the fans it named

Run [`gpsu handoff`](/usage/command-line/) against each of those iDRACs. The backup doesn't hold these handoffs, so the earlier version doesn't retry them.

### Start on an empty database

Start the earlier version with a new, empty database and the same backup directory and seal key. Keep the upgraded database until everything works.

### Restore the backup

Set up the owner. Then [restore](#restore) the newest backup from before the upgrade.

{{% /steps %}}

> [!NOTE]
> Changes made after the upgrade aren't in that backup. Neither is anything a backup leaves out, such as readings.
