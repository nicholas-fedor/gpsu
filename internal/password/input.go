// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package password

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// Hasher hashes a password the user enters. The password hash command uses it.
type Hasher interface {
	// Hash reads a password and hashes it.
	//
	// Returns:
	//   - Hash: the hash.
	//   - error: a failed read, passwords that differ, or a password
	//     [Check] refuses.
	Hash() (Hash, error)
}

// Terminal reads a password typed at a terminal.
type Terminal interface {
	// Interactive reports whether input comes from a terminal.
	//
	// Returns:
	//   - bool: true at a terminal.
	Interactive() bool

	// ReadSecret shows a prompt and reads a line without echoing it.
	//
	// Parameters:
	//   - prompt: the prompt.
	//
	// Returns:
	//   - secret.Secret: the line.
	//   - error: a failed read.
	ReadSecret(prompt string) (secret.Secret, error)
}

// Input hashes a password typed at a terminal or piped in.
type Input struct {
	// piped is read when input is not a terminal.
	piped io.Reader

	// terminal reads a password typed at a terminal.
	terminal Terminal
}

// Console is the process's terminal.
type Console struct {
	// in is standard input.
	in *os.File

	// prompts receives the prompts.
	prompts io.Writer
}

// maxPiped is the most bytes read from piped input.
const maxPiped = 4096

// Input errors.
var (
	// ErrMismatch reports two typed passwords that differ.
	ErrMismatch = errors.New("password: the passwords differ")

	// ErrEmpty reports piped input with no password.
	ErrEmpty = errors.New("password: no password on standard input")
)

// Compile-time checks.
var (
	_ Hasher   = (*Input)(nil)
	_ Terminal = (*Console)(nil)
)

// NewInput returns a hasher of what the user enters.
//
// Parameters:
//   - piped: read when input is not a terminal. Its first line is the
//     password.
//   - terminal: reads a password typed at a terminal.
//
// Returns:
//   - *Input: the hasher.
func NewInput(piped io.Reader, terminal Terminal) *Input {
	return &Input{piped: piped, terminal: terminal}
}

// NewConsole returns the process's terminal.
//
// Parameters:
//   - in: standard input.
//   - prompts: the writer for prompts such as standard error.
//
// Returns:
//   - *Console: the terminal.
func NewConsole(in *os.File, prompts io.Writer) *Console {
	return &Console{in: in, prompts: prompts}
}

// Hash reads a password and hashes it. At a terminal, it asks twice and
// compares. Piped input is read once. Its line ending is dropped.
//
// Returns:
//   - Hash: the hash.
//   - error: a failed read, [ErrMismatch], [ErrEmpty], or a password
//     [Check] refuses.
func (i *Input) Hash() (Hash, error) {
	typed, err := i.Read()
	if err != nil {
		return Hash{}, err
	}

	return New(typed)
}

// Read reads a password without hashing it. At a terminal, it asks twice and
// compares. Piped input is read once. Its line ending is dropped.
//
// Returns:
//   - secret.Secret: the password.
//   - error: a failed read, [ErrMismatch], or [ErrEmpty].
func (i *Input) Read() (secret.Secret, error) {
	return i.ReadAs("Password")
}

// ReadAs reads a secret like [Input.Read]. A terminal's first prompt names
// what it asks for.
//
// Parameters:
//   - label: what it asks for such as "Client secret".
//
// Returns:
//   - secret.Secret: the secret.
//   - error: a failed read, [ErrMismatch], or [ErrEmpty].
func (i *Input) ReadAs(label string) (secret.Secret, error) {
	if !i.terminal.Interactive() {
		line, err := bufio.NewReader(io.LimitReader(i.piped, maxPiped)).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", fmt.Errorf("password: read standard input: %w", err)
		}

		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			return "", ErrEmpty
		}

		return secret.Secret(line), nil
	}

	first, err := i.terminal.ReadSecret(label + ": ")
	if err != nil {
		return "", fmt.Errorf("password: %w", err)
	}

	second, err := i.terminal.ReadSecret("Again: ")
	if err != nil {
		return "", fmt.Errorf("password: %w", err)
	}

	if first.Reveal() != second.Reveal() {
		return "", ErrMismatch
	}

	return first, nil
}

// Interactive reports whether standard input is a terminal.
//
// Returns:
//   - bool: true at a terminal.
func (c *Console) Interactive() bool {
	return term.IsTerminal(int(c.in.Fd()))
}

// ReadSecret shows a prompt and reads a line without echoing it.
//
// Parameters:
//   - prompt: the prompt.
//
// Returns:
//   - secret.Secret: the line.
//   - error: a failed read.
func (c *Console) ReadSecret(prompt string) (secret.Secret, error) {
	_, err := io.WriteString(c.prompts, prompt)
	if err != nil {
		return "", fmt.Errorf("password: show the prompt: %w", err)
	}

	line, err := term.ReadPassword(int(c.in.Fd()))

	// The terminal echoed no line ending. Writing one starts the next output
	// on its own line.
	_, endErr := io.WriteString(c.prompts, "\n")

	if err != nil {
		return "", fmt.Errorf("password: read from the terminal: %w", err)
	}

	if endErr != nil {
		return "", fmt.Errorf("password: end the prompt: %w", endErr)
	}

	return secret.Secret(line), nil
}

// WriteHash writes a hash on its own line. That is how a hash file holds it.
//
// Parameters:
//   - w: where it goes.
//   - hash: the hash.
//
// Returns:
//   - error: a failed write.
func WriteHash(w io.Writer, hash Hash) error {
	_, err := fmt.Fprintln(w, hash.String())
	if err != nil {
		return fmt.Errorf("write hash: %w", err)
	}

	return nil
}
