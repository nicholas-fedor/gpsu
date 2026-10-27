---
title: gpsu
description: Fan control for Dell PowerEdge servers over IPMI
layout: hextra-home
---

{{< hextra/hero-headline style="margin-top: 1rem; margin-bottom: 1rem" >}}
  gpsu
{{< /hextra/hero-headline >}}

{{< hextra/hero-subtitle style="margin-bottom: 2rem" >}}
  goPowerEdgeShutup (gpsu) is a service for managing Dell PowerEdge server fan speeds. It uses IPMI to monitor server metrics and enable the configuration of fan curves to reduce fan noise.
{{< /hextra/hero-subtitle >}}

{{< hextra/hero-button text="Get Started" link="/getting-started/" style="margin-bottom: 2.5rem" >}}

![A server's page in gpsu with its temperatures, fan speed, curve, and history](/images/screenshots/server.png)

{{< hextra/feature-grid cols="3" style="margin-top: 2.5rem" >}}
  {{< hextra/feature-card title="Getting Started" icon="play" link="/getting-started/" subtitle="Set up gpsu and hand it a server's fans" >}}
  {{< hextra/feature-card title="Installation" icon="download" link="/installation/" subtitle="Requirements, the container image, and building from source" >}}
  {{< hextra/feature-card title="Configuration" icon="adjustments" link="/configuration/" subtitle="The configuration file and the settings admins change in gpsu" >}}
  {{< hextra/feature-card title="Usage" icon="desktop-computer" link="/usage/" subtitle="The web UI, overrides, curves, the command line, and troubleshooting" >}}
  {{< hextra/feature-card title="API" icon="code" link="/api/" subtitle="The JSON API under /api/v1 and its live event stream" >}}
  {{< hextra/feature-card title="CLI Reference" icon="document-text" link="/usage/cli-reference/" subtitle="Every command and flag" >}}
{{< /hextra/feature-grid >}}
