---
title: gpsu
description: Fan control for Dell PowerEdge servers over IPMI
layout: hextra-home
---

{{< hextra/hero-headline style="margin-top: 1rem; margin-bottom: 1rem" >}}
  Quiet PowerEdge fans
{{< /hextra/hero-headline >}}

{{< hextra/hero-subtitle style="margin-bottom: 2rem" >}}
  gpsu sets each server's fan speed from its own temperature sensors over IPMI. It hands control back to the iDRAC whenever it is in doubt.
{{< /hextra/hero-subtitle >}}

{{< hextra/hero-button text="Get Started" link="/getting-started/" style="margin-bottom: 2.5rem" >}}

![The gpsu page of one server with its temperatures, fan speed, curve, and history](/images/screenshots/server.png)

{{< hextra/feature-grid cols="3" style="margin-top: 2.5rem" >}}
  {{< hextra/feature-card title="Getting Started" icon="play" link="/getting-started/" subtitle="Watch a server in observe mode and then let gpsu take over its fans." >}}
  {{< hextra/feature-card title="Installation" icon="download" link="/installation/" subtitle="What gpsu needs and how to build it or run it in a container." >}}
  {{< hextra/feature-card title="Configuration" icon="adjustments" link="/configuration/" subtitle="Every block of the configuration file." >}}
  {{< hextra/feature-card title="Usage" icon="desktop-computer" link="/usage/" subtitle="The web UI and the command line." >}}
  {{< hextra/feature-card title="API" icon="code" link="/api/" subtitle="The JSON API under /api/v1 and its live event stream." >}}
  {{< hextra/feature-card title="CLI Reference" icon="document-text" link="/usage/cli-reference/" subtitle="Every command and flag generated from gpsu itself." >}}
{{< /hextra/feature-grid >}}
