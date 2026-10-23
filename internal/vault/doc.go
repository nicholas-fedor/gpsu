// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package vault reads secrets from HashiCorp Vault or OpenBao. Both serve the
// same HTTP API. This client uses only the few endpoints gpsu needs:
//
//   - log in with Kubernetes, JWT, or AppRole auth
//   - use a token from a file in place of a login
//   - read one key of a KV version 2 secret at its latest or a given version
//   - revoke its own token when gpsu stops
//
// The client takes all of its settings from gpsu's configuration. It never
// reads VAULT_ or BAO_ environment variables. An inherited token therefore
// cannot become its identity. It trusts only the CA it is given when one is
// set. It sends X-Vault-Request on every request. Vault's own clients do the
// same.
//
// It keeps its Vault token in memory only. It logs in again when the token
// nears the end of its lease. It also logs in again when Vault refuses the
// token. Every request is bounded by a short timeout. A Vault that hangs
// therefore cannot stall a login to a BMC.
package vault
