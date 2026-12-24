---
title: Overrides
description: Hold a fixed fan speed or hand off to the iDRAC for a set time
weight: 2
---

An override takes a server off its curve for a set time. Set one from the server's page, the [command line](/usage/command-line/#change-who-controls-the-fans), or the [API](/api/#overrides).

| Override | Effect |
| --- | --- |
| **Fixed speed** | Holds the fans at one speed |
| **Hand off to iDRAC** | The iDRAC runs the fans |
| **Hand off all to iDRAC** | Hands off every server's fans to the iDRAC from the Overview |

- Operators and admins can set overrides.
- Admins can let viewers hand off to the iDRAC under **Settings › Access**.
- **Hand off all to iDRAC** lasts for the **Hand off all duration** under **Settings › Defaults**. It's an hour by default.

## Set an override

{{% steps %}}

### Open the server's page

The override panel is on the server's page.

### Pick the kind

Pick **Fixed speed** and enter a **Fan speed (%)**. Or pick **Hand off to iDRAC**.

### Pick a duration

Choose how long it lasts under **For**. The list starts on the default from **Settings › Defaults**.

### Confirm

Choose **Review override**. Then confirm with **Set override**.

{{% /steps %}}

To end an override early, choose **End override** on the server's page.

## Safety still applies

- A fixed speed stays within the server's [hard limits](/configuration/limits/).
- If a temperature passes its limit, gpsu still [protects the server](/configuration/limits/#at-a-temperature-limit). The server's fan control label then shows **Maximum** or **iDRAC auto** in place of **Override**.
- An override that hasn't ended applies again after that. A fixed speed waits until the curve would otherwise take over. **Hand off to iDRAC** applies as soon as the temperature is below its limit.
- A fixed speed set while the iDRAC runs the fans waits until gpsu takes them back. The label shows **iDRAC auto** until then, or **No readings** while gpsu can't read the sensors.
- The server's page still shows the override in each case, so operators and admins can end it early.

## Expiry and records

- An override lasts through a gpsu restart. It ends when its duration runs out.
- When **Hand off to iDRAC** ends, the server shows **iDRAC auto** until gpsu takes the fans back. That is usually at its next reading. The [hold time and margin](/getting-started/how-it-works/#at-a-temperature-limit) after a handoff can delay it.
- gpsu sends a notification when an override expires.
- The audit log records who set or ended each override.
- **Maximum duration** under **Settings › Defaults** sets the [longest an override may last](/configuration/sign-in/#overrides). It is 24 hours by default.
