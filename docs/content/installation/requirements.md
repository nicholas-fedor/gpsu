---
title: Requirements
description: The hardware, network access, and iDRAC user gpsu needs
weight: 1
---

## Hardware

gpsu is developed against a PowerEdge R730xd with iDRAC8. It sends Dell's OEM fan commands. iDRAC7 and iDRAC8 accept them. iDRAC9 firmware from 3.30.30.30 onward is reported to reject them.

## Network

gpsu reaches each iDRAC on UDP port 623. IPMI over LAN must be turned on in the iDRAC's settings. gpsu needs no IPMI tools on its host. It can run anywhere that reaches the iDRAC such as a container in a Kubernetes cluster.

Run gpsu somewhere other than the server it cools. While gpsu cannot reach an iDRAC, it cannot hand the fans back either. They then keep their last speed.

## iDRAC user

Give gpsu an iDRAC user of its own. Fan commands need the Administrator privilege on the LAN channel. A server in observe mode only reads its sensors. Its account can then have the User privilege. Set `privilege: user` for it. If sensor reads fail with an insufficient privilege, use `operator`.

## Check the connection

`gpsu probe` logs in and reads the iDRAC's identity and every sensor. It then logs out. It changes nothing:

```bash
gpsu probe --host idrac.example --username gpsu --password-file /run/secrets/idrac
```

The probe asks for the Administrator privilege. It lists each sensor with the number, name, and entity to select it by. A refused privilege shows as `privilege level not granted`. [Troubleshooting](/usage/troubleshooting/) covers that and other errors.
