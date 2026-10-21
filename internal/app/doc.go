// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package app is the gpsu composition root.
//
// It is the only package that names the process streams or constructs the
// logger. Commands return errors. This package maps them to process status
// codes.
package app
