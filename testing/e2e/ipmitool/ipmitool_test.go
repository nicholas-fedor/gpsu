// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build e2e

// Package ipmitool_test runs ipmitool, an independent IPMI implementation,
// against the fake BMC.
//
// The lanplus client and the fake BMC share the rmcpplus package, so their
// own tests cannot catch a bug in it that both sides share. ipmitool can: if
// it completes the RMCP+ handshake and its commands reach the fake BMC intact,
// the fake BMC follows the spec, and so does the client that talks to it.
//
// The tests run ipmitool in a container on the host network and need Docker.
package ipmitool_test

import (
	"bytes"
	"context"
	"net"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
)

// image is the container ipmitool runs in. ipmitool is installed from the
// Alpine package repository when the container starts.
const image = "alpine:3.24.2@sha256:294b683cb724975bec92580e1e685676bd4b50bda910ddb8c51d4cabeaec77e6"

// Credentials of the fake BMC's administrator.
const (
	// username is the administrator's user name.
	username = "gpsu"

	// password is the administrator's password.
	password = "calvin"
)

// TestIpmitool covers ipmitool's lanplus interface against the fake BMC, for
// both cipher suites: Get Device ID through "mc info", the Dell manual fan
// command through "raw", a wrong password, and a closed session afterwards.
func TestIpmitool(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is not installed")
	}

	for _, suite := range []string{"3", "17"} {
		t.Run("cipher suite "+suite, func(t *testing.T) {
			var handled []ipmi.Request

			server, err := fakebmc.Start(fakebmc.Config{
				Handler: func(req ipmi.Request, privilege ipmi.Privilege) ipmi.Response {
					handled = append(handled, req)
					if req.NetFn == ipmi.NetFnOEM {
						return ipmi.Response{Data: nil, Code: ipmi.CompletionOK}
					}

					return fakebmc.DefaultHandler(req, privilege)
				},
				ListenAddress:   "127.0.0.1:0",
				BMCKey:          "",
				Users:           []fakebmc.User{{Name: username, Password: password, Privilege: ipmi.PrivilegeAdministrator}},
				Suites:          nil,
				GUID:            [16]byte{1, 2, 3, 4},
				DisableRMCPPlus: false,
			})
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, server.Close()) })

			_, port, err := net.SplitHostPort(server.Addr())
			require.NoError(t, err)

			output, err := runIpmitool(t, port, suite, password,
				"mc info",
				"raw 0x30 0x30 0x01 0x00",
			)
			require.NoError(t, err, output)

			assert.Contains(t, output, "Firmware Revision         : 2.86")
			assert.Contains(t, output, "Manufacturer ID           : 674")
			assert.Contains(t, output, "IPMI Version              : 2.0")

			// ipmitool also probes for PICMG and VITA support on every run, so
			// only the last request is pinned: the Dell command, byte for byte.
			require.NotEmpty(t, handled, output)
			assert.Equal(t,
				ipmi.Request{Data: []byte{0x01, 0x00}, NetFn: ipmi.NetFnOEM, Command: 0x30},
				handled[len(handled)-1])
			assert.Zero(t, server.ActiveSessions(), "ipmitool closes its sessions")

			output, err = runIpmitool(t, port, suite, "wrong", "mc info")
			require.Error(t, err, output)
			assert.Equal(t, 2, server.Opened(), "a wrong password opens no session")
		})
	}
}

// runIpmitool runs each command as its own ipmitool invocation in one
// container.
//
// Parameters:
//   - t: the test.
//   - port: the fake BMC's UDP port.
//   - suite: the cipher suite ID.
//   - secret: the password to log in with.
//   - commands: the ipmitool commands.
//
// Returns:
//   - string: the combined output.
//   - error: the container's failure, such as a failed ipmitool command.
func runIpmitool(t *testing.T, port, suite, secret string, commands ...string) (string, error) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()

	base := "ipmitool -I lanplus -H 127.0.0.1 -p " + port + " -U " + username + " -P " + secret +
		" -C " + suite + " -N 1 -R 2 "

	steps := make([]string, 0, len(commands)+2)
	steps = append(steps, "set -e", "apk add --no-cache ipmitool >/dev/null")

	for _, command := range commands {
		steps = append(steps, base+command)
	}

	script := strings.Join(steps, "; ")

	var output bytes.Buffer

	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--network", "host", image, "sh", "-c", script)
	cmd.Stdout = &output
	cmd.Stderr = &output

	err := cmd.Run()

	return strings.TrimSpace(output.String()), err
}
