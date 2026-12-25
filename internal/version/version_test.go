// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package version

import (
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stampForTest sets the link-time variables and restores them after the test.
//
// The variables are package globals. Tests that use this helper therefore do
// not run in parallel.
//
// Parameters:
//   - t: the test that owns the cleanup.
//   - version: value for Version.
//   - commitSHA: value for CommitSHA.
//   - buildTime: value for BuildTime.
func stampForTest(t *testing.T, version, commitSHA, buildTime string) {
	t.Helper()

	previousVersion, previousSHA, previousTime := Version, CommitSHA, BuildTime

	t.Cleanup(func() {
		Version, CommitSHA, BuildTime = previousVersion, previousSHA, previousTime
	})

	Version, CommitSHA, BuildTime = version, commitSHA, buildTime
}

// TestGetVersionPrefersStampedValue checks a release build reports its stamp.
//
// The stamp is what a user quotes in a bug report. It has to win over
// whatever the module cache happens to hold.
func TestGetVersionPrefersStampedValue(t *testing.T) {
	stampForTest(t, "v1.2.3", unknown, unknown)

	assert.Equal(t, "v1.2.3", GetVersion())
}

// TestGetVersionFallsBackToBuildInfo checks a dev build still reports a
// version and leaves the Version variable unchanged.
//
// Mutating the package variable would make the first call sticky. A later
// stamp would then be ignored.
func TestGetVersionFallsBackToBuildInfo(t *testing.T) {
	stampForTest(t, devVersion, unknown, unknown)

	assert.NotEmpty(t, GetVersion())
	assert.Equal(t, devVersion, Version)
}

// TestCurrent checks the snapshot carries every stamped field.
func TestCurrent(t *testing.T) {
	stampForTest(t, "v9.9.9", "abc1234", "2026-01-01T00:00:00Z")

	assert.Equal(t, Info{Version: "v9.9.9", CommitSHA: "abc1234", BuildTime: "2026-01-01T00:00:00Z"}, Current())
}

// TestBuild covers naming a build. A build without link-time metadata still names
// its module version.
func TestBuild(t *testing.T) {
	stampForTest(t, "v9.9.9", "abc1234", unknown)
	assert.Equal(t, "v9.9.9-abc1234", Build())

	stampForTest(t, devVersion, unknown, unknown)
	assert.Equal(t, GetVersion()+"-unknown", Build())
}

// TestUnstampedDefaultsAreVisible checks an unstamped build says so.
//
// Printing empty fields would look like a bug. "unknown" tells the reader the
// binary was not stamped.
func TestUnstampedDefaultsAreVisible(t *testing.T) {
	stampForTest(t, "v1.0.0", unknown, unknown)

	info := Current()

	assert.Equal(t, unknown, info.CommitSHA)
	assert.Equal(t, unknown, info.BuildTime)
}

// TestWrite checks the version line names the program and its version. It
// also checks that a broken stream is reported.
func TestWrite(t *testing.T) {
	stampForTest(t, "v1.2.3", unknown, unknown)

	var out bytes.Buffer

	require.NoError(t, Write(&out))
	assert.Equal(t, "gpsu v1.2.3\n", out.String())
	require.Error(t, Write(failingWriter{}))
}

// failingWriter rejects every write.
type failingWriter struct{}

// Write fails without writing.
//
// Parameters:
//   - p: ignored bytes.
//
// Returns:
//   - int: always 0.
//   - error: always io.ErrClosedPipe.
func (failingWriter) Write(_ []byte) (int, error) {
	return 0, io.ErrClosedPipe
}
