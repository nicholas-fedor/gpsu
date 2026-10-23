---
title: Installation
description: Build gpsu and check that it reaches your iDRAC
weight: 1
---

gpsu is a single static binary. It needs no IPMI tools on the host. It has no published release yet. Build it from source with Go 1.27 or later and [Task](https://taskfile.dev/):

```bash
git clone https://github.com/nicholas-fedor/gpsu.git
cd gpsu
task build
```

`task build` writes the binary to `bin/gpsu`. `task release:snapshot` also builds the container image locally.

## Hardware

gpsu is developed against a PowerEdge R730xd with iDRAC8. It sends Dell's OEM fan commands. iDRAC7 and iDRAC8 accept them. iDRAC9 firmware from 3.30.30.30 onward is reported to reject them.

## Network and iDRAC user

gpsu reaches each iDRAC on UDP port 623. IPMI over LAN must be turned on in the iDRAC's settings.

Give gpsu an iDRAC user of its own. Fan commands need the Administrator privilege on the LAN channel. A server in [observe mode](/getting-started/first-run/) only reads its sensors. Its account can then have the User privilege. Set `privilege: user` for it. If sensor reads fail with an insufficient privilege, use `operator`.

## Check the connection

`gpsu probe` logs in and reads the iDRAC's identity and every sensor. It then logs out. It changes nothing:

```bash
gpsu probe --host idrac.example --username gpsu --password-file /run/secrets/idrac
```

The probe lists each sensor with the number, name, and entity to select it by. A refused privilege shows as `privilege level not granted`. See [Troubleshooting](/troubleshooting/) for that and other errors.
