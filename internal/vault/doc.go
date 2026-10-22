// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package vault reads secrets from HashiCorp Vault or OpenBao. Both serve the
// same HTTP API, and this client uses only the few endpoints gpsu needs:
//
//   - log in with Kubernetes, JWT, or AppRole auth, or use a token from a file
//   - read one key of a KV version 2 secret, optionally at a given version
//   - revoke its own token when gpsu stops
//
// The client takes all of its settings from gpsu's configuration. It never
// reads VAULT_ or BAO_ environment variables, so an inherited token cannot
// become its identity. It trusts only the CA it is given when one is set. It
// sends X-Vault-Request on every request, as Vault's own clients do.
//
// It keeps its Vault token in memory only. It logs in again when the token
// nears the end of its lease, or when Vault refuses it. Every request is
// bounded by a short timeout, so a Vault that hangs cannot stall a login to
// a BMC.
package vault
