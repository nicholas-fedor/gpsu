// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package notify tells people what gpsu's servers are doing through
// shoutrrr. Any service shoutrrr supports works.
//
// A [Watch] reads each control tick's sample and turns changes into events.
// It reports a temperature at its limit and sensors that cannot be read. It
// says whether the fans took the command that answers either. It waits out
// short blips before it reports one. It pairs each alert with its recovery. A
// [Notifier] delivers each event to the targets whose minimum severity it
// meets.
//
// A message says what happened, what runs the fans now, and what to check. It
// never carries an error's own text. The log has that.
//
// A [Manager] keeps the targets and the [Policy] in the database. Admins
// change both while gpsu runs. A target's URL is encrypted with the seal key.
//
// A notification never slows fan control. The watch only queues events. A
// full queue drops them. Each target has its own worker and its own rate
// limit. A slow or broken target therefore delays no other. Its HTTP client
// refuses loopback, link-local, multicast, and unspecified addresses. A
// target thus cannot reach gpsu's host or a cloud metadata service. Its
// errors never carry the target's URL. The URL holds the target's
// credentials.
package notify
