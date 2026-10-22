// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package login

import (
	"fmt"
	"io"

	"golang.org/x/oauth2"
)

// WriteSignedIn says who signed in where.
//
// Parameters:
//   - out: where it goes.
//   - session: who signed in.
//
// Returns:
//   - error: a failure to write.
func WriteSignedIn(out io.Writer, session Session) error {
	_, err := fmt.Fprintf(out, "Signed in to %s as %s (%s).\n", session.Server, session.Name, session.Role)
	if err != nil {
		return fmt.Errorf("write sign-in: %w", err)
	}

	return nil
}

// WriteSignedOut says which server was signed out of.
//
// Parameters:
//   - out: where it goes.
//   - server: the server, or "" when none was signed in.
//
// Returns:
//   - error: a failure to write.
func WriteSignedOut(out io.Writer, server string) error {
	text := "Signed out of " + server + ".\n"
	if server == "" {
		text = "Not signed in.\n"
	}

	_, err := io.WriteString(out, text)
	if err != nil {
		return fmt.Errorf("write sign-out: %w", err)
	}

	return nil
}

// writePrompt tells the user what to open and enter. A link with the code
// already in it comes first when the provider gives one.
//
// Parameters:
//   - out: where it goes.
//   - started: the device sign-in.
//
// Returns:
//   - error: a failure to write.
func writePrompt(out io.Writer, started *oauth2.DeviceAuthResponse) error {
	text := fmt.Sprintf("Open %s and enter the code %s.\n", started.VerificationURI, started.UserCode)
	if started.VerificationURIComplete != "" {
		text = fmt.Sprintf("Open %s to approve the sign-in.\nOr open %s and enter the code %s.\n",
			started.VerificationURIComplete, started.VerificationURI, started.UserCode)
	}

	_, err := io.WriteString(out, text+"Waiting for you to approve it.\n")
	if err != nil {
		return fmt.Errorf("login: tell the user: %w", err)
	}

	return nil
}
