// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package provider manages the identity provider of a running gpsu. The
// provider command uses it.
//
// It shows the provider. It sets or changes it and removes it. A client
// secret is typed at a terminal or piped in. It never comes from a flag.
package provider
