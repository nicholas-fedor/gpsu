---
title: Quick Start
description: Replace the iDRAC's automatic fan control with gpsu
weight: 1
---

By default the iDRAC runs a PowerEdge server's fans. This guide sets up gpsu and hands it a server's fans.

Before you start:

- [Install gpsu](/installation/).
- [Prepare the iDRAC](/installation/requirements/). Turn on IPMI over LAN and create an iDRAC user for gpsu with the Administrator privilege.

## Set up gpsu

{{% steps %}}

### Write a configuration file

`gpsu serve` reads `/etc/gpsu/config.yaml` by default. To use another file, pass `--config` or set `GPSU_CONFIG`.

This minimal file turns on the web UI and sets the seal key that encrypts iDRAC passwords:

```yaml {filename="config.yaml"}
api:
  publicURL: http://127.0.0.1:8080
seal:
  keyFile: /run/secrets/gpsu-seal-key
```

Create the seal key at the path in `keyFile`:

```bash
openssl rand -base64 48 > /run/secrets/gpsu-seal-key
```

> [!WARNING]
> Back up the seal key. Without it, gpsu can't decrypt the stored iDRAC passwords. See [Seal Key](/configuration/seal/).

To also sign in through an identity provider, see [Sign-In and the API](/configuration/sign-in/).

### Start gpsu

```bash
gpsu serve
```

On its first start, gpsu writes a setup code to its log. Each restart replaces the code until setup is done.

### Set up the owner account

1. Open `http://127.0.0.1:8080` and choose **Set up gpsu**.
2. Enter the setup code. Then choose your username and password.
3. On **My account**, create an API token. The next step uses it.

Your account now owns gpsu and has the admin role.

{{% /steps %}}

## Add a server

{{% steps %}}

### Add it

```bash
export GPSU_SERVER=http://127.0.0.1:8080 GPSU_TOKEN=gpsu_...
gpsu server add r730xd --host idrac.example --username gpsu --template balanced
```

`gpsu server add` prompts for the iDRAC password. `--template` sets the starting curve. [Templates](/configuration/servers/#templates) lists the others.

gpsu takes over the fans at its first reading. You don't need to restart gpsu.

### Check it

```bash
gpsu server test r730xd
```

The test shows the iDRAC's firmware and every sensor. It marks the CPU, inlet, and exhaust sensors gpsu uses.

Open the server's page. Its label reads **Curve**, and the charts show the temperatures and fan speeds at each reading.

### Tune the curve

If the fans run louder or hotter than you want, [edit the curve](/usage/curves/) or pick another template.

{{% /steps %}}

> [!NOTE]
> gpsu hands off the fans to the iDRAC whenever it can't read the sensors and whenever it stops. [How It Works](/getting-started/how-it-works/) explains each case.

To give the fans back to the iDRAC for a while, set a **Hand off to iDRAC** [override](/usage/overrides/).
