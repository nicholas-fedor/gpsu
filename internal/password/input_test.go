// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package password

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// terminal is a scripted terminal.
type terminal struct {
	// err fails every read when set.
	err error

	// lines are what the user types in order.
	lines []string

	// prompts are the prompts shown.
	prompts []string

	// interactive reports a terminal.
	interactive bool
}

// errTyping is a failed read from the terminal.
var errTyping = errors.New("terminal closed")

// Interactive reports whether the input is a terminal.
func (t *terminal) Interactive() bool {
	return t.interactive
}

// ReadSecret returns the next typed line.
func (t *terminal) ReadSecret(prompt string) (secret.Secret, error) {
	t.prompts = append(t.prompts, prompt)
	if t.err != nil {
		return "", t.err
	}

	line := t.lines[0]
	t.lines = t.lines[1:]

	return secret.Secret(line), nil
}

// TestInputPiped covers a password piped in. Its first line is hashed without
// the line ending. Spaces inside it are kept. Empty input is refused.
func TestInputPiped(t *testing.T) {
	t.Parallel()

	hash, err := NewInput(strings.NewReader("  spaced pass phrase  \r\nignored\n"), &terminal{}).Hash()
	require.NoError(t, err)
	assert.True(t, hash.Verify("  spaced pass phrase  "))

	_, err = NewInput(strings.NewReader("\n"), &terminal{}).Hash()
	require.ErrorIs(t, err, ErrEmpty)

	_, err = NewInput(strings.NewReader("short"), &terminal{}).Hash()
	require.ErrorIs(t, err, ErrTooShort)
}

// TestInputReadAs covers a secret that is not a password. The terminal's
// first prompt names it.
func TestInputReadAs(t *testing.T) {
	t.Parallel()

	typed := &terminal{interactive: true, lines: []string{"client-secret", "client-secret"}}

	read, err := NewInput(strings.NewReader(""), typed).ReadAs("Client secret")
	require.NoError(t, err)
	assert.Equal(t, secret.Secret("client-secret"), read)
	assert.Equal(t, []string{"Client secret: ", "Again: "}, typed.prompts)
}

// TestInputTerminal covers a password typed at a terminal. It is asked for
// twice. Two that differ are refused. So is a failed read.
func TestInputTerminal(t *testing.T) {
	t.Parallel()

	typed := &terminal{interactive: true, lines: []string{"a long enough passphrase", "a long enough passphrase"}}

	hash, err := NewInput(strings.NewReader(""), typed).Hash()
	require.NoError(t, err)
	assert.True(t, hash.Verify("a long enough passphrase"))
	assert.Equal(t, []string{"Password: ", "Again: "}, typed.prompts)

	_, err = NewInput(strings.NewReader(""), &terminal{
		interactive: true, lines: []string{"a long enough passphrase", "a long enough passphrasE"},
	}).Hash()
	require.ErrorIs(t, err, ErrMismatch)

	_, err = NewInput(strings.NewReader(""), &terminal{interactive: true, err: errTyping}).Hash()
	require.ErrorIs(t, err, errTyping)
}

// TestConsole covers the process's terminal over a file. A file is not a
// terminal. Reading from it fails and still ends the prompt's line.
func TestConsole(t *testing.T) {
	t.Parallel()

	file, err := os.Create(filepath.Join(t.TempDir(), "input"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, file.Close()) })

	var prompts bytes.Buffer

	console := NewConsole(file, &prompts)
	assert.False(t, console.Interactive())

	_, err = console.ReadSecret("Password: ")
	require.Error(t, err)
	assert.Equal(t, "Password: \n", prompts.String())
}

// TestWriteHash covers writing a hash on its own line.
func TestWriteHash(t *testing.T) {
	t.Parallel()

	hash, err := Parse(referenceHash)
	require.NoError(t, err)

	var out bytes.Buffer
	require.NoError(t, WriteHash(&out, hash))
	assert.Equal(t, referenceHash+"\n", out.String())
}
