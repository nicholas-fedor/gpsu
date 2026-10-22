// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package main is the gpsu process entrypoint.
//
// It owns the only process exit. Signal cancellation is passed to app.Run.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	_ "time/tzdata" // The image has no zoneinfo, and users' time zones are checked against it.

	"github.com/nicholas-fedor/gpsu/internal/app"
)

// main runs gpsu and exits with the status from app.Run.
//
// The process context is canceled on interrupt or SIGTERM. stop runs before
// [os.Exit] so the signal registration is released.
func main() {
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)

	code := app.Run(ctx)

	stop()
	os.Exit(code)
}
