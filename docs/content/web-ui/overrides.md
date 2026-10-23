---
title: Overrides
description: Hold a fixed speed or hand a server to the iDRAC for a while
weight: 1
---

Operators override a server from its page. A fixed speed holds the fans at one speed. Handing off gives the fans to the iDRAC. Both last for a duration from the list. The admin's default applies when none is picked. An override ends early from the same panel.

An admin can also let viewers hand a server to the iDRAC. The Overview can hand every server to the iDRAC at once. That lasts an hour unless an admin picks another duration.

A fixed speed still stays within the server's hard limits. A temperature past a limit still runs the fans at their maximum. Overrides survive a restart until they expire. The audit log records every change. An override that expires sends a notification.

[Sign-in and the API](/configuration/sign-in/#overrides) shows how to set the longest an override may last.
