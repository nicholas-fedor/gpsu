// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package notify tells people what gpsu's servers are doing, through
// shoutrrr. Gotify is the main target. Any service shoutrrr supports works.
//
// A [Watch] reads each control tick's sample and turns changes into events:
// a handoff to the iDRAC, sensors that cannot be read, and the return from
// each. It waits out short blips before it reports one, and it pairs each
// alert with its recovery. A [Notifier] delivers each event to the targets
// whose minimum severity it meets.
//
// A notification never slows fan control. The watch only queues events, and
// a full queue drops them. Each target has its own worker and its own rate
// limit, so a slow or broken target delays no other. Its HTTP client refuses
// loopback, link-local, multicast, and unspecified addresses, so a target
// cannot reach gpsu's host or a cloud metadata service. Its errors never
// carry the target's URL, since the URL holds the target's credentials.
package notify
