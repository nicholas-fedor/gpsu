---
title: Troubleshooting
description: Fixes for logins, sensors, fan commands, sign-in, and storage
weight: 6
cascade:
  type: docs
---

## The iDRAC refuses the privilege

```text
lanplus: privilege level not granted: administrator ... (0x81)
```

The iDRAC user's privilege on the LAN channel is lower than gpsu asks for. Fan commands need Administrator. Raise the user's privilege in the iDRAC's user settings. A server in observe mode can log in with `privilege: user` instead. `gpsu probe` asks for Administrator. It shows whether the user has it.

## The iDRAC refuses the login

A wrong password or username shows as a refused login. After a refusal gpsu waits a minute before it tries again. The wait doubles after each refusal up to 16 minutes. An iDRAC can block an address after a few failed logins. Check the password file or the Vault key with `gpsu probe` before you restart gpsu. A corrected password file takes effect at the next login.

## The fans do not follow gpsu

- **Observe mode is on.** `gpsu serve --observe` observes every server whatever the file says. The log line "Fan control changed" then shows `"observe": true`. A server's page says Observe.
- **Another controller runs.** Only one program may control a server's fans at a time. Stop any fan control script or timer before gpsu takes over. Each sends its own speed and they undo each other.
- **The firmware rejects Dell's fan commands.** iDRAC9 firmware from 3.30.30.30 onward is reported to reject them. The send errors then show in `gpsu_send_errors_total`.

## No CPU temperature

An iDRAC now and then flags a reading unavailable for a moment. gpsu reads it again half a second later. When no CPU temperature reads at all, gpsu hands the fans to the iDRAC. If that keeps happening, the selectors may match no sensor. `gpsu probe` lists each sensor with its number, name, and entity. Select the CPUs under the server's [`sensors`](/configuration/servers/#sensors).

## gpsu cannot reach the iDRAC

Handing control back needs gpsu to reach and log in to the iDRAC. While it cannot, the fans keep their last speed. Alert on a stale `gpsu_last_control_success_timestamp_seconds`. [Monitoring](/configuration/monitoring/) lists the metrics.

## A form fails the CSRF check

Open the web UI at its `publicURL` exactly. A form posted from another host name such as `localhost` in place of `127.0.0.1` fails the check.

## The database on a network file system

SQLite's write-ahead log does not work on network file systems. Give the SQLite file local block storage such as a ReadWriteOnce volume. Use PostgreSQL to keep no state on gpsu's own volume. [Storage and backups](/configuration/storage/) covers both.
