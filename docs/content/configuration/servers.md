---
title: Servers
description: Each iDRAC gpsu controls and the template that picks its fan speed
weight: 1
---

gpsu keeps the servers it controls in its database. The configuration file holds none. An admin adds, changes, and removes them in the [web UI](/usage/web-ui/#servers) under Settings › Servers. The `gpsu server` command and the [API](/api/#servers) do the same. Each change reaches the server's controller at once. gpsu needs no restart.

Managing servers needs the `api` block from [Sign-in and the API](/configuration/sign-in/). It also needs a place for each server's password. That is the `seal` block from [Sealed Secrets](/configuration/seal/) or the `vault` block from [Secrets in Vault](/configuration/vault/).

## Adding a server

Sign the command line in as an admin first. `gpsu login` signs in through the identity provider. A personal API token from My account in `$GPSU_TOKEN` works too. That suits local accounts.

```bash
gpsu server add r730xd --host idrac.example --username gpsu --template balanced
```

gpsu asks for the iDRAC password twice without showing it. Piped input is read instead. gpsu seals the password in its database. No flag takes a password. It would otherwise stay in the shell's history.

```bash
gpsu server add r730xd --host idrac.example --username gpsu --template balanced < idrac-password
```

`gpsu server list` shows each server and whether its controller runs. A server that did not start says why. `gpsu server test r730xd` reads the iDRAC over the controller's own session. It shows the firmware and every sensor. The temperatures gpsu reads show their role.

## Settings

| Setting | Flag | Purpose |
|---|---|---|
| `name` | The argument | The server's name in the web UI, the API, logs, and metrics. It has lowercase letters, digits, dots, dashes, and underscores. It stays as it was added. |
| `host` | `--host` | The iDRAC's address with an optional port |
| `username` | `--username` | The iDRAC user |
| `template` | `--template` | A built-in policy |
| `passwordVault` | `--password-vault PATH#KEY` | A key in Vault that holds the password in place of a sealed one |
| `hysteresis` | `--hysteresis` | Degrees the control temperature must move before the curve follows it. It applies over the template's own. |
| `privilege` | `--privilege` | The iDRAC privilege to log in with: `user`, `operator`, or the default `administrator` |
| `observe` | `--observe` | Decide and record fan speeds without sending them |
| `interval` | `--interval` | The time between control ticks with a default of `5s` |
| `timeout` | `--timeout` | The longest one exchange with the iDRAC may take with a default of `2s` |
| `cipherSuites` | `--cipher-suites` | The IPMI cipher suites to propose in order of preference with a default of `17,3` |
| `pcieCooling` | `--pcie-cooling` | The iDRAC's cooling response to third-party PCIe cards: `enabled`, `disabled`, or left alone by default |
| `limits` | `--min-percent` and others | Overrides of the [hard limits](/configuration/limits/) field by field |
| `sensors` | `--cpu-sensor`, `--inlet-sensor`, `--exhaust-sensor` | The temperature sensors to read in place of the defaults |

The first column names each setting in the [API](/api/#servers). `gpsu server show` lists every setting of a server with its flag. It says which ones are at their default. A setting with a default returns to it with the value `default`:

```bash
gpsu server show r730xd
gpsu server edit r730xd --hysteresis 1 --min-percent 15
gpsu server edit r730xd --min-percent default
```

`gpsu server edit` changes only what its flags name. The old controller hands the fans back to the iDRAC before the new one starts. Settings gpsu would refuse change nothing. `gpsu server remove` hands the fans back to the iDRAC and removes the server. Its readings and curves stay until they age out.

## Passwords

A server's password is sealed in gpsu's database or named in Vault. `--password-vault gpsu/r730xd#password` names the key `password` of the secret `gpsu/r730xd`. Its mount is `secret`. `--password-vault kv:gpsu/r730xd#password` names the mount `kv` instead.

`gpsu server edit r730xd --password` asks for a new password and seals it. A password in Vault rotates in Vault. gpsu reads it again at every login. A rotation therefore reaches the next login without a restart.

After the iDRAC refuses a login, gpsu waits a minute before it tries again. The wait doubles after each refusal up to 16 minutes. That keeps gpsu clear of the iDRAC's lockout after repeated failed logins. gpsu also keeps the last password the iDRAC accepted. It falls back to that password when Vault cannot be reached. It also tries it once when the iDRAC refuses a new password. A password can change before the iDRAC's does.

## Templates

| Template | CPU temperature | Fans at maximum from | Hysteresis | Suits |
|---|---|---|---|---|
| `quiet` | Hottest CPU | 85 °C, an inlet of 35 °C, or an exhaust of 70 °C | 1 °C | Silence with the CPUs running warm |
| `balanced` | Hottest CPU | 85 °C, an inlet of 35 °C, or an exhaust of 70 °C | 1 °C | Noise and temperature traded evenly |
| `performance` | Hottest CPU | 85 °C, an inlet of 35 °C, or an exhaust of 70 °C | 1 °C | Cool CPUs at the cost of noise |
| `r730xd-legacy` | Whole-degree average | A control temperature of 75 °C, an inlet of 26 °C, or an exhaust of 65 °C | None | The fan control script many R730xd owners run |

`quiet`, `balanced`, and `performance` hand control to the iDRAC when the inlet cannot be read. `r730xd-legacy` reproduces that script exactly. It adds 10 to 20 degrees to the control temperature for a warm inlet. Set `--hysteresis 1` on the server to steady it once you no longer need the exact match.

A template's curve is where a server's curve starts. [Curves](/usage/curves/) shows how to change it.

## Sensors

By default gpsu reads every processor temperature, "Inlet Temp", and "Exhaust Temp". That suits a 13th generation PowerEdge. The sensor flags select others. A selector matches by any of `number`, `name`, `entity`, and `instance`. Every field it sets must match. A CPU selector may match several sensors. `gpsu server test` and `gpsu probe` list each sensor with these fields.

```bash
gpsu server edit r730xd --cpu-sensor entity=3 --inlet-sensor "name=Inlet Temp" --exhaust-sensor number=1
gpsu server edit r730xd --exhaust-sensor none
gpsu server edit r730xd --default-sensors
```

A selector lists its fields as `key=value` pairs joined by commas. A name comes last and may hold commas of its own. `--cpu-sensor` replaces every CPU selector. Repeat it for several. `none` reads no inlet or exhaust. `--default-sensors` returns every selector to its default. In the API, `sensors` holds `cpus`, `inlet`, and `exhaust`. Each selector there is an object of the same fields such as `{"entity": 3}`.

## Third-party PCIe cooling

An iDRAC raises fan speeds while it controls the fans and sees a PCIe card it does not know. gpsu leaves that response as the iDRAC has it unless `pcieCooling` says otherwise. With `enabled` or `disabled`, the controller sets it once each time it starts. A server in observe mode never sets it. The iDRAC keeps the setting itself. It therefore still applies after gpsu hands the fans back and after gpsu stops. Turn it off only when every card stays cool with the iDRAC's own fan speeds. Each controller reads the iDRAC's setting as it starts. The server's page under Settings › Servers shows it beside the choice. So do `gpsu server show` and the API's `pcieCooling` beside `running`. A test on Settings › Servers and `gpsu probe` read it again.

## Observe mode

`--observe` on a server or `gpsu serve --observe` decides and records a speed every tick without sending any fan command. gpsu can then run beside another fan controller for comparison. A server in observe mode needs only the User privilege. Set `--privilege user` for it. Such a server also needs `--observe` in its own settings. gpsu refuses it otherwise. `gpsu serve --observe` alone is not enough. The server would not start once gpsu runs without the flag.
