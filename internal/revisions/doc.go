// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package revisions keeps which curve each server runs and its history.
//
// Every change to a server's curve is a revision. The configuration file's
// curve is where every server starts. An admin may save a new revision. An
// admin may also roll back to any earlier revision or to the configured
// curve. Learning lets gpsu propose revisions from a server's readings. It
// is off until an admin turns it on for a server. Pinning keeps a server's
// curve as it is. Learning then proposes nothing for it.
//
// A change reaches the server's controller first. The controller refuses a
// curve its policy cannot run. Nothing is stored for such a curve. The hard
// limits govern every speed a curve gives. That holds whatever revision runs.
package revisions
