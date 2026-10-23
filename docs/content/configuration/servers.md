---
title: Servers
description: Each iDRAC and the policy that picks its fan speed
weight: 1
---

Each entry under `servers` is one iDRAC that gpsu controls.

```yaml
servers:
  - name: r730xd
    host: idrac.example
    username: gpsu
    passwordFile: /run/secrets/idrac/password
    template: balanced
```

| Setting | Purpose |
|---|---|
| `name` | The server's name in the web UI, the API, logs, and metrics |
| `host` | The iDRAC's address with an optional port |
| `username` | The iDRAC user |
| `passwordFile` | A file that holds the iDRAC password such as a mounted secret |
| `passwordVault` | A key in Vault that holds the password in place of `passwordFile` |
| `template` | A built-in policy |
| `policy` | A policy of your own in place of `template` |
| `hysteresis` | Degrees the control temperature must move before the curve follows it. It applies over the template's or the policy's own. |
| `interval` | The time between control ticks with a default of `5s` |
| `limits` | Overrides of the [hard limits](/configuration/limits/) field by field |
| `sensors` | The temperature sensors to read in place of the defaults |
| `cipherSuites` | The IPMI cipher suites to propose in order of preference with a default of `[17, 3]` |
| `timeout` | The longest one exchange with the iDRAC may take |
| `privilege` | The iDRAC privilege to log in with: `user`, `operator`, or the default `administrator` |
| `observe` | Decide and record fan speeds without sending them |

## Passwords

Set exactly one of `passwordFile` and `passwordVault`. Each server names its own password. Servers with different credentials therefore each get their own secret. [Secrets in Vault](/configuration/vault/) shows `passwordVault`.

gpsu reads the password at startup and again at every login. A password rotated in its file or in Vault therefore takes effect at the next login without a restart. gpsu also keeps the last password the iDRAC accepted. It falls back to that password when the file cannot be read. It also tries it once when the iDRAC refuses a new password. The file can change before the iDRAC does.

## Templates

Each server takes either a `template` or its own `policy`.

| Template | CPU temperature | Fans at maximum from | Hysteresis | Suits |
|---|---|---|---|---|
| `quiet` | Hottest CPU | 85 °C, an inlet of 35 °C, or an exhaust of 70 °C | 1 °C | Silence with the CPUs running warm |
| `balanced` | Hottest CPU | 85 °C, an inlet of 35 °C, or an exhaust of 70 °C | 1 °C | Noise and temperature traded evenly |
| `performance` | Hottest CPU | 85 °C, an inlet of 35 °C, or an exhaust of 70 °C | 1 °C | Cool CPUs at the cost of noise |
| `r730xd-legacy` | Whole-degree average | A control temperature of 75 °C, an inlet of 26 °C, or an exhaust of 65 °C | None | The fan control script many R730xd owners run |

`quiet`, `balanced`, and `performance` hand control to the iDRAC when the inlet cannot be read. `r730xd-legacy` reproduces that script exactly. It adds 10 to 20 degrees to the control temperature for a warm inlet. Set `hysteresis: 1` on the server to steady it once you no longer need the exact match.

## Policies

A policy of your own sets every field a template does:

```yaml
policy:
  aggregate: average
  spreadLimit: 15
  inletOffsets:
    - {upTo: 22, add: 0}
    - {upTo: 26, add: 5}
  handoffControlTemp: 80
  handoffInlet: 35
  handoffExhaust: 70
  requireInlet: true
  hysteresis: 1
  curve:
    - {temp: 40, percent: 15}
    - {temp: 60, percent: 30}
    - {temp: 75, percent: 70}
```

| Field | Purpose |
|---|---|
| `aggregate` | `max` uses the hottest CPU. `average` uses their average. |
| `spreadLimit` | An average switches to the hottest CPU when the CPUs differ by more than this many degrees. Zero never switches. |
| `truncateAverage` | Drops the average's fraction as an integer division does |
| `inletOffsets` | Degrees added to the control temperature by inlet temperature. Each step applies up to its `upTo`. |
| `curve` | Points of control temperature and fan speed. gpsu draws straight lines between them. |
| `hysteresis` | Degrees the control temperature must move before the curve follows it |
| `handoffControlTemp` | The control temperature's limit |
| `handoffInlet` | The inlet temperature's limit. Zero means none. |
| `handoffExhaust` | The exhaust temperature's limit. Zero means none. |
| `requireInlet` | Hands control to the iDRAC when the inlet cannot be read |

A temperature at its limit runs the fans at their maximum. [Hard limits](/configuration/limits/) describes what follows.

## Sensors

By default gpsu reads every processor temperature, "Inlet Temp", and "Exhaust Temp". That suits a 13th generation PowerEdge. `sensors` selects others:

```yaml
sensors:
  cpus:
    - {entity: 3}
  inlet: {name: Inlet Temp}
  exhaust: {number: 1}
```

A selector matches by any of `number`, `name`, `entity`, and `instance`. Every field it sets must match. A CPU selector may match several sensors. `gpsu probe` lists each sensor with these fields.

## Observe mode

`observe: true` or `gpsu serve --observe` decides and records a speed every tick without sending any fan command. gpsu can then run beside another fan controller for comparison. A server in observe mode needs only the User privilege. Set `privilege: user` for it.
