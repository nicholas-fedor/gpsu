---
title: Storage and Backups
description: The database, retention, and backups
weight: 3
---

gpsu keeps its readings and an audit log in a database. It keeps every tick's readings for two weeks. Five-minute summaries of them last 400 days. Readings cover each temperature sensor, each fan, and the power draw. They also record the speed the policy chose and the speed gpsu set. Each tick notes how long reading took.

```yaml
store:
  path: /var/lib/gpsu/gpsu.db
  rawRetention: 336h
  rollupRetention: 9600h
```

The `store` block sets `rawRetention` and `rollupRetention`. It also picks the database:

- SQLite is the default. It keeps a local file at `path`. That defaults to `/var/lib/gpsu/gpsu.db`. The file needs local block storage such as a ReadWriteOnce volume. SQLite's write-ahead log does not work on network file systems.
- PostgreSQL needs `driver: postgres`. It reads its connection URI from `uriFile` or `uriVault`. `uriFile` may name the `uri` key of a CloudNativePG application secret. gpsu then keeps no state on its own volume.

## Backups

gpsu backs up what admins set up every day at 03:00 and keeps the newest 14.

| A backup holds | It leaves out |
|---|---|
| Users and their preferences | Readings |
| Settings | Sessions and logins |
| Dashboards | Overrides |
| API tokens | The audit log |
| Curve revisions | |
| Servers with their sealed passwords | |

The `backups` block changes where they go and when:

```yaml
backups:
  dir: /var/lib/gpsu/backups
  at: "03:00"
  keep: 14
```

`at: "off"` turns the daily backup off. Admins manage backups on the Backups tab of Settings. A restore starts from a listed backup or an uploaded file. It shows what would change and lets the admin choose what to restore. Every restore first backs up the state it replaces. So does every upgrade of gpsu that changes the database. When that backup cannot be written, gpsu does not start and leaves the database as it was.

Restoring the servers replaces every server with the backup's. Only a server whose settings or password differ restarts its controller. That server's fans go to the iDRAC for a moment. The others keep running. The servers start unchosen when gpsu has some. Each sealed password stays sealed under the key that sealed it. It opens only while that key is the seal key or a previous one. A server whose key is gone needs its password again with `gpsu server edit NAME --password`.
