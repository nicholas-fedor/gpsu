// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package password hashes and verifies the passwords of local accounts with
// Argon2id (RFC 9106).
//
// A hash is a PHC string such as
// $argon2id$v=19$m=65536,t=3,p=4$<salt>$<key>. Its salt and key are in
// unpadded standard base64. New hashes use the second recommended option of
// RFC 9106 Section 4: 64 MiB of memory, 3 passes, and 4 lanes. Verify
// accepts other parameters within bounds. An older hash therefore keeps
// working.
//
// A password is normalized to Unicode NFKC before it is hashed. The same
// password typed on another keyboard or system then still matches.
package password
