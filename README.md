<!-- markdownlint-disable MD033 MD041 -->
<div align="center">

<img src="internal/web/assets/static/favicon.svg" alt="" width="88" height="88">

# gpsu

Fan control for Dell PowerEdge servers over IPMI.

[![Go 1.27+](https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat&logo=go)](https://go.dev/)
[![License: AGPL-3.0-or-later](https://img.shields.io/badge/License-AGPL--3.0--or--later-blue.svg)](LICENSE.md)
[![Documentation](https://img.shields.io/badge/Docs-gpsu.nickfedor.com-0E7490.svg)](https://gpsu.nickfedor.com/)

</div>
<!-- markdownlint-restore -->

goPowerEdgeShutup (gpsu) is a service for managing Dell PowerEdge server fan speeds. It uses IPMI to monitor server metrics and enable the configuration of fan curves to reduce fan noise.

![A server's page in gpsu](docs/static/images/screenshots/server.png)

## Features

- **Fan curves:** Each server runs its own curve. It starts from a built-in template that you can edit.
- **Curve learning:** gpsu can tune each curve from the server's temperature history.
- **Fail-safe:** gpsu hands off the fans to the iDRAC when it can't read the sensors or when it stops.
- **Overrides:** Operators can hold a fixed fan speed or hand off a server's fans to the iDRAC for a set time.
- **Multiple servers:** One gpsu instance manages all your servers.
- **Web UI, CLI, and API:** You can monitor and control servers from a browser, a terminal, or a script.
- **Sign-in:** Users sign in with local accounts or through an OpenID Connect provider.
- **Secrets:** gpsu encrypts iDRAC passwords in its database or reads them from HashiCorp Vault or OpenBao.
- **Metrics:** gpsu exports Prometheus metrics for your dashboards and alerts.
- **Notifications:** gpsu sends alerts through [Shoutrrr](https://github.com/nicholas-fedor/shoutrrr) to Slack, Discord, ntfy, email, and many other services.

## Hardware

| iDRAC | Status | Notes |
| --- | --- | --- |
| iDRAC8 | Supported | gpsu is tested on a PowerEdge R730xd. |
| iDRAC7 | Expected to work | It accepts the same fan commands as iDRAC8. |
| iDRAC9 before firmware 3.30.30.30 | Expected to work | This firmware is reported to accept the fan commands. |
| iDRAC9 with firmware 3.30.30.30 or later | Not supported | This firmware is reported to reject the fan commands. |

## Install

Pull the container image from GitHub Container Registry. It's also on Docker Hub as `nickfedor/gpsu`.

```bash
docker pull ghcr.io/nicholas-fedor/gpsu
```

Binaries and deb, rpm, apk, and Arch Linux packages are on the [releases page](https://github.com/nicholas-fedor/gpsu/releases/latest). [Installation](https://gpsu.nickfedor.com/installation/) covers every option.

After you install gpsu, follow the [Quick Start](https://gpsu.nickfedor.com/getting-started/quick-start/).

## Documentation

- [Getting Started](https://gpsu.nickfedor.com/getting-started/)
- [Installation](https://gpsu.nickfedor.com/installation/)
- [Configuration](https://gpsu.nickfedor.com/configuration/)
- [Usage](https://gpsu.nickfedor.com/usage/)
- [API](https://gpsu.nickfedor.com/api/)
- [CLI Reference](https://gpsu.nickfedor.com/usage/cli-reference/)

## Contributing

Contributions are welcome. See the [contributing guide](CONTRIBUTING.md) to get started.

## Acknowledgements

gpsu began as a replacement for the `fancontrol.sh` script from [PowerEdge-shutup](https://github.com/White-Raven/PowerEdge-shutup). The `r730xd-legacy` template reproduces that script's behavior.

## License

gpsu is licensed under the [GNU Affero General Public License v3.0 or later](LICENSE.md). The bundled themes' licenses are in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
