---
title: Command Line
description: Check a running gpsu from a terminal and change who controls the fans
weight: 5
---

The `gpsu` binary is also the command-line client. The [CLI reference](/usage/cli-reference/) lists every command and flag.

## Talking to an iDRAC

`gpsu probe` lists a server's sensors with the numbers, names, and entities to select them by. `gpsu handoff` gives fan control back to the iDRAC at once. Both talk to the iDRAC directly. They need no running gpsu.

```bash
gpsu probe --host idrac.example --username gpsu --password-file /run/secrets/idrac
gpsu handoff --host idrac.example --username gpsu --password-file /run/secrets/idrac
```

## Signing in

`gpsu login` signs the command line in to a running gpsu. It prints a link and a code. Open the link on any device and approve the sign-in there. The identity provider needs a public client for the command line with the device code flow turned on. Its ID goes in the `cli` list of the `api` block. gpsu names that client and its issuer at `GET /auth/cli`. That route needs no sign-in. A user signs in with a browser once before the command line works.

`gpsu status` then asks gpsu who controls each server's fans. It also shows the latest readings. `--server` or `$GPSU_SERVER` names another server. A personal API token from My account in `$GPSU_TOKEN` takes the place of a sign-in. `gpsu logout` forgets the sign-in.

`gpsu mode` changes who controls a server's fans. `idrac` hands them to the iDRAC. `fixed` holds a speed. Both last for `--for`. Without it they last for the admin's default. `curve` ends the override. `--all idrac` hands every server to the iDRAC at once.

```bash
gpsu login --server https://gpsu.example
gpsu status
gpsu mode r730xd fixed 40 --for 2h
gpsu mode r730xd curve
GPSU_TOKEN=gpsu_... gpsu status --server https://gpsu.example
```

## Servers

`gpsu server` manages the servers gpsu controls. Only admins may. `list` shows each server and whether it runs. `add` adds one and starts its controller. `edit` changes one and restarts its controller. `remove` hands its fans back to the iDRAC and removes it. `show` writes its settings as YAML. `--file` reads them back. `test` reads its iDRAC over its controller's own session. [Servers](/configuration/servers/) describes every setting.

```bash
gpsu server add r730xd --host idrac.example --username gpsu --template balanced
gpsu server list
gpsu server test r730xd
gpsu server edit r730xd --hysteresis 1
gpsu server edit r730xd --password
```

`add` and `edit --password` ask for the iDRAC password twice without showing it. Piped input is read instead.

## Curves

`gpsu curve` manages each server's [curve](/usage/curves/). `show` and `history` read a server's curve. `export` writes it as YAML. `import` saves such a file as a new revision. `rollback`, `pin`, and `unpin` change which revision runs and whether learning may change it. `learn` and `unlearn` turn learning on or off.

## Passwords

`gpsu password hash` makes the Argon2id hash a [local account](/configuration/sign-in/#local-accounts) needs. At a terminal it asks for the password twice without showing it. Otherwise it reads the first line of standard input.
