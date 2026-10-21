<!-- markdownlint-disable -->
<div align="center">

# gpsu

  Fan control for Dell PowerEdge servers over IPMI.<br/><br/>

  [![Go 1.27+](https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat&logo=go)](https://go.dev/)
  [![License](https://img.shields.io/badge/License-AGPL--3.0--or--later-blue.svg)](LICENSE.md)
</div>
<!-- markdownlint-restore -->

gpsu keeps PowerEdge servers quiet by setting their fan speed from their own temperature sensors. It talks to each server's iDRAC over IPMI-over-LAN, so it runs anywhere that can reach the iDRAC, such as a container in a Kubernetes cluster. It replaces [PowerEdge-shutup](https://github.com/White-Raven/PowerEdge-shutup)'s `fancontrol.sh`.

> [!WARNING]
> gpsu is in early development and does not control fans yet. Until it does, keep using your existing fan control.

## What it does

- **Hands control back when in doubt.** When gpsu cannot read the sensors, a reading goes stale, or a temperature crosses a configured limit, the iDRAC takes over again. It also takes over when gpsu stops.
- **Learns a quieter curve.** Each server starts from a template curve that adapts over time to hold the CPUs under a target temperature with the least fan noise. You can pin a fixed curve instead. Learning never changes the hard limits.
- **Shows you what is happening.** A web UI, Prometheus metrics, and a CLI, all behind sign-in with your identity provider.
- **Covers several servers.** One instance controls any number of iDRACs, each with its own curve and credentials.

## Supported hardware

gpsu is developed against a PowerEdge R730xd with iDRAC8. It sends Dell's OEM fan commands, which iDRAC7 and iDRAC8 accept. iDRAC9 firmware from 3.30.30.30 onward is reported to reject them.

## License

gpsu is licensed under the [GNU Affero General Public License v3.0 or later](LICENSE.md).

## Contributing

Development commands and repo conventions live in [AGENTS.md](AGENTS.md).
