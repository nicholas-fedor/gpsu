---
title: How It Works
description: The control loop and the safety rules around it
weight: 2
---

gpsu runs one controller per server. Each controller keeps one IPMI session open to its iDRAC. Every tick it reads the sensors and decides a speed. It then sends that speed.

## Each tick

1. **Read.** gpsu reads the selected CPU temperatures, the inlet and exhaust temperatures, every fan's speed, and the DCMI power reading. The default interval of 5 seconds matches how often an iDRAC8 refreshes its CPU temperatures and fan speeds. An iDRAC now and then flags a reading unavailable for a moment. gpsu reads such a sensor once more half a second later before it gives up on it.
2. **Decide.** The policy combines the CPU temperatures into one. A template's aggregate is the hottest CPU or the average. It adds an offset for a warm inlet. The result is the control temperature. The curve maps it to a fan speed. With hysteresis, the curve waits for the control temperature to move more than that many degrees.
3. **Govern.** The hard limits keep the speed between the minimum and the maximum. A rise takes effect at once. A fall is limited per minute. gpsu sends the same command again every minute. An iDRAC that reset and took the fans back then gets them handed over again.

## When gpsu hands control back

gpsu hands the fans to the iDRAC whenever it cannot trust what it reads:

- The sensors fail to read.
- No CPU temperature reads.
- A policy that requires the inlet temperature cannot read it.
- gpsu stops. It stops its controllers first. It then hands every server back and closes the sessions last.

A temperature past its limit is different. The iDRAC's own algorithm can run the fans slower than gpsu would. A temperature at its limit therefore runs the fans at the configured maximum at once. [Hard limits](/configuration/limits/) describes when that maximum hands off.

After a handoff or a maximum speed, the curve takes over again once the hold has passed and the control temperature is a margin below its limit.

## Logins and sessions

An iDRAC holds only a few sessions. gpsu keeps one per server. A failed login closes whatever it opened.

An iDRAC can block an address after a few failed logins. After a refused login, gpsu waits a minute before it tries again. The wait doubles after each refusal up to 16 minutes. gpsu reads the password again at every login. A rotated password therefore needs no restart. gpsu also keeps the last password the iDRAC accepted. Manual fan mode outlives a session. gpsu must always be able to log in again to hand control back.

gpsu's logs never carry handshake material. They show each IPMI exchange by its command, completion code, length, and timing only.

## What gpsu keeps

gpsu records every tick's readings and decisions in a database. The web UI charts them. Learning reads them to propose quieter curves. [Storage and backups](/configuration/storage/) covers retention.
