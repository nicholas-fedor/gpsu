---
title: Requirements
description: The hardware, network access, and iDRAC user gpsu needs
weight: 1
---

## Hardware

gpsu works with any iDRAC that accepts Dell's fan commands over IPMI.

| iDRAC | Status | Notes |
| --- | --- | --- |
| iDRAC8 | Supported | gpsu is tested on a PowerEdge R730xd. |
| iDRAC7 | Expected to work | It accepts the same fan commands as iDRAC8. |
| iDRAC9 before firmware 3.30.30.30 | Expected to work | This firmware is reported to accept the fan commands. |
| iDRAC9 with firmware 3.30.30.30 or later | Not supported | This firmware is reported to reject the fan commands. |

## Network

| Requirement | Detail |
| --- | --- |
| UDP port 623 | Open from gpsu to each iDRAC |
| IPMI over LAN | Enabled in each iDRAC's network settings |

You don't need ipmitool or other IPMI tools. gpsu has its own IPMI client. It runs on any host that can reach the iDRACs, including a container in Kubernetes.

> [!WARNING]
> Don't run gpsu on a server whose fans it controls. If that server hangs or reboots, gpsu can't hand off its fans to the iDRAC. The fans then stay at their last speed.

## iDRAC user

Create an iDRAC user for gpsu alone. Its privilege depends on whether gpsu controls the server's fans or only observes them:

| Mode | IPMI LAN privilege | `--privilege` |
| --- | --- | --- |
| Fan control | Administrator | `administrator` |
| Observe mode | User | `user` |

- gpsu refuses a privilege below Administrator for a server it controls.
- If sensor reads fail with an insufficient privilege in observe mode, give the user the Operator privilege and set `--privilege operator`.

## Check the connection

`gpsu probe` logs in and reads the iDRAC's device details and every sensor. Then it logs out. It changes no settings and sends no fan commands.

```bash
gpsu probe --host idrac.example --username gpsu --password-file /run/secrets/idrac
```

- It lists each sensor's number, name, and entity. Use them to choose sensors in a server's [sensor settings](/configuration/servers/#sensors).
- It logs in with the Administrator privilege. A user without it gets `privilege level not granted`.

> [!TIP]
> For an observe-mode user with a lower privilege, check the connection after you add the server instead. `gpsu server test` logs in with the server's own privilege.

[Troubleshooting](/usage/troubleshooting/) covers other errors.
