// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"bytes"
	"compress/gzip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// testFile returns a backup of one of each thing it holds. That is a user,
// local account, its second factors, setting, theme, preference, dashboard, token, and curve
// revision.
//
// Returns:
//   - File: the backup.
func testFile() File {
	at := time.Date(2026, time.October, 21, 3, 0, 0, 0, time.UTC)

	return File{
		header: Header{Created: at, Kind: KindScheduled, Version: "v0.4.0", Format: format, Schema: 1},
		snapshot: store.Snapshot{
			Users: []store.User{{Created: at, LastSeen: at, Subject: "nick", Name: "Nick", GroupRole: "admin"}},
			Accounts: []store.Account{{
				Created: at, Changed: at, Subject: "local:riley", Username: "riley", CreatedBy: "nick",
				PasswordHash: "$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$a2V5",
			}},
			TOTPFactors: []store.TOTPFactor{{
				Created: at, Confirmed: at, Subject: "local:riley", KeyID: "k1", SealedSecret: []byte{3}, LastStep: 9,
			}},
			RecoveryCodes: []store.RecoveryCode{{Created: at, Subject: "local:riley", Hash: []byte{4}}},
			Passkeys: []store.Passkey{{
				Created: at, Subject: "local:riley", Name: "Laptop", KeyID: "k1", ID: []byte{5}, SealedCredential: []byte{6},
			}},
			PasskeyHandles: []store.PasskeyHandle{{Subject: "local:riley", Handle: []byte{7}}},
			Preferences:    []store.Preference{{Updated: at, Subject: "nick", Value: `{"theme":"dark"}`}},
			Settings:       []store.Setting{{Updated: at, Name: "access", Value: "{}", UpdatedBy: "nick"}},
			Themes: []store.Theme{{
				Created: at, Updated: at, ID: "ops-night", Name: "Ops Night", Source: "added", Document: "{}",
				CreatedBy: "nick", UpdatedBy: "nick",
			}},
			Dashboards: []store.Dashboard{{Created: at, Updated: at, ID: "d1", Owner: "nick", Name: "Mine", Layout: "{}"}},
			Tokens: []store.Token{{
				Created: at, Expires: at.Add(time.Hour), ID: "t1", Subject: "nick", Name: "cron", SecretHash: []byte{1},
			}},
			Curves: &store.Curves{
				Revisions: []store.Revision{{
					Created: at, Server: "r730xd", Author: "nick", Reason: "quieter",
					Curve: curve.Curve{{Temp: 40, Percent: 10}, {Temp: 70, Percent: 60}}, ID: 3,
				}},
				States: []store.CurveState{{
					Updated: at, Server: "r730xd", UpdatedBy: "nick", RevisionID: 3, Pinned: true, Learning: false,
				}},
			},
			Inventory: &store.Inventory{Servers: []store.Server{{
				Created: at, Updated: at, Name: "r730xd", Settings: `{"host":"idrac.example"}`, KeyID: "k1",
				CreatedBy: "nick", UpdatedBy: "nick", SealedPassword: []byte{7, 8},
			}}},
		},
	}
}

// gzipped compresses text as a backup file would be.
//
// Parameters:
//   - t: the test.
//   - text: the text.
//
// Returns:
//   - []byte: the compressed text.
func gzipped(t *testing.T, text string) []byte {
	t.Helper()

	var out bytes.Buffer

	zipped := gzip.NewWriter(&out)
	_, err := zipped.Write([]byte(text))
	require.NoError(t, err)
	require.NoError(t, zipped.Close())

	return out.Bytes()
}

// TestEncodeDecode covers a round trip through a file.
func TestEncodeDecode(t *testing.T) {
	t.Parallel()

	file := testFile()

	var out bytes.Buffer
	require.NoError(t, file.Encode(&out))

	read, err := Decode(&out)
	require.NoError(t, err)
	assert.Equal(t, file.Header(), read.Header())
	assert.Equal(t, file.Snapshot(), read.Snapshot())
}

// TestDecodeWithoutCurves covers a backup made before gpsu kept curves. It
// decodes with no curves. A restore then leaves them as they are.
func TestDecodeWithoutCurves(t *testing.T) {
	t.Parallel()

	file, err := Decode(bytes.NewReader(gzipped(t, `{"header":{"format":1},"users":[]}`)))
	require.NoError(t, err)

	snapshot := file.Snapshot()
	assert.Nil(t, snapshot.Curves)
}

// padded compresses a valid header behind more whitespace than a backup
// may expand to.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - []byte: the compressed text.
func padded(t *testing.T) []byte {
	t.Helper()

	var out bytes.Buffer

	zipped := gzip.NewWriter(&out)
	spaces := bytes.Repeat([]byte(" "), 1<<20)

	for range maxUnzipped >> 20 {
		_, err := zipped.Write(spaces)
		require.NoError(t, err)
	}

	_, err := zipped.Write([]byte(`{"header":{"format":1}}`))
	require.NoError(t, err)
	require.NoError(t, zipped.Close())

	return out.Bytes()
}

// TestDecodeRefuses covers files this gpsu cannot read as backups. Some are
// not compressed JSON. One has a field gpsu does not know. One expands too
// far. One comes from another format.
func TestDecodeRefuses(t *testing.T) {
	t.Parallel()

	for name, data := range map[string][]byte{
		"plain":   []byte(`{"header":{}}`),
		"garbled": gzipped(t, "{"),
		"unknown": gzipped(t, `{"header":{"format":1},"passwords":[]}`),
		"newer":   gzipped(t, `{"header":{"format":2}}`),
		"huge":    padded(t),
	} {
		_, err := Decode(bytes.NewReader(data))
		require.ErrorIs(t, err, ErrUnreadable, name)
	}
}
