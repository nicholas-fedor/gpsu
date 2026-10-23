// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package live keeps each server's latest sample and passes every sample on
// to the event streams.
//
// The controllers record into the hub. The API, the event stream, and the
// pages read from it. The package also derives who controls each server's fans
// from its latest sample and override. That way every view says the same
// thing.
package live
