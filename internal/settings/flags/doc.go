// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package flags binds gpsu's command-line flags and applies them over the
// settings from the config package. A flag the user passes wins over its
// environment variable. The environment variable wins over the default.
package flags
