// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"os"

	"github.com/nicholas-fedor/gpsu/internal/client/credentials"
	"github.com/nicholas-fedor/gpsu/internal/client/curve"
	"github.com/nicholas-fedor/gpsu/internal/client/login"
	"github.com/nicholas-fedor/gpsu/internal/client/mode"
	providerClient "github.com/nicholas-fedor/gpsu/internal/client/provider"
	serverClient "github.com/nicholas-fedor/gpsu/internal/client/server"
	"github.com/nicholas-fedor/gpsu/internal/client/status"
	"github.com/nicholas-fedor/gpsu/internal/cmd"
	"github.com/nicholas-fedor/gpsu/internal/handoff"
	"github.com/nicholas-fedor/gpsu/internal/password"
	"github.com/nicholas-fedor/gpsu/internal/probe"
	"github.com/nicholas-fedor/gpsu/internal/serve"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

const (
	// exitOK is a successful command.
	exitOK = 0

	// exitFailure is a usage or runtime failure.
	exitFailure = 1

	// exitInvalidSetting is a setting that failed validation.
	exitInvalidSetting = 2
)

// Run executes one gpsu invocation with the process arguments.
//
// Parameters:
//   - ctx: cancellation and deadline including signal shutdown.
//
// Returns:
//   - int: process status code.
func Run(ctx context.Context) int {
	return execute(ctx, os.Args[1:], stdStreams(), os.LookupEnv)
}

// execute runs one gpsu invocation with explicit arguments and streams.
//
// Run passes the process values. Tests pass their own. That way the command
// tree never sees the test binary's flags.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - args: command-line arguments without the program name.
//   - out: process streams.
//   - lookupEnv: reads environment variables.
//
// Returns:
//   - int: 0 on success, 2 for an invalid setting, otherwise 1.
func execute(ctx context.Context, args []string, out Output, lookupEnv config.LookupEnv) int {
	logSettings, err := config.LoadLog(lookupEnv)
	if err != nil {
		writeDiagnostic(out.Stderr, err.Error()+"\n")

		return codeFor(err)
	}

	log := newLogger(out.Stderr, logSettings)
	defer func() { _ = log.Close() }()

	root := cmd.NewRoot(ctx, dependencies(out, lookupEnv, log))
	root.SetArgs(args)
	root.SetOut(out.Stdout)
	root.SetErr(out.Stderr)

	err = root.ExecuteContext(ctx)
	if err != nil {
		writeDiagnostic(out.Stderr, err.Error()+"\n")

		return codeFor(err)
	}

	return exitOK
}

// dependencies assembles the command tree inputs.
//
// Parameters:
//   - out: process streams.
//   - lookupEnv: reads environment variables.
//   - log: records what the daemon does.
//
// Returns:
//   - cmd.Dependencies: wired command inputs.
func dependencies(out Output, lookupEnv config.LookupEnv, log *logger) cmd.Dependencies {
	store := credentials.NewStore(credentials.DefaultPath())
	input := password.NewInput(os.Stdin, password.NewConsole(os.Stdin, out.Stderr))
	daemon := serve.New(log)

	return cmd.Dependencies{
		Stdout:      out.Stdout,
		Stderr:      out.Stderr,
		Prober:      probe.New(),
		Handoffer:   handoff.New(),
		Daemon:      daemon,
		Owner:       daemon,
		Providers:   providerClient.New(nil, input),
		Reporter:    status.New(nil),
		Credentials: store,
		Loginer:     login.New(store, nil),
		Changer:     mode.New(nil),
		Curves:      curve.New(nil, os.ReadFile),
		Servers:     serverClient.New(nil, input),
		Hasher:      input,
		LookupEnv:   lookupEnv,
		ReadFile:    os.ReadFile,
	}
}

// codeFor maps a command error to a process status.
//
// Parameters:
//   - err: error returned by the command tree.
//
// Returns:
//   - int: 2 for an invalid setting, otherwise 1.
func codeFor(err error) int {
	if errors.Is(err, config.ErrInvalidSetting) {
		return exitInvalidSetting
	}

	return exitFailure
}
