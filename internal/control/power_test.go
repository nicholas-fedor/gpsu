// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
)

// powerSender counts the requests for a power reading and can fail them.
type powerSender struct {
	ipmi.Sender

	// err fails each request for a power reading. Nil passes it on.
	err error

	// delay is how long each request for a power reading takes.
	delay time.Duration

	// asked is how many power readings were requested.
	asked int
}

// Send passes a request on. It fails a power reading when told to.
//
// Parameters:
//   - ctx: cancellation for the request.
//   - req: the request.
//
// Returns:
//   - ipmi.Response: the response.
//   - error: the error for a power reading, or the sender's error.
func (p *powerSender) Send(ctx context.Context, req ipmi.Request) (ipmi.Response, error) {
	if req.NetFn == ipmi.NetFnGroupExtension && req.Command == dcmi.CmdGetPowerReading {
		p.asked++

		time.Sleep(p.delay)

		if p.err != nil {
			return ipmi.Response{}, p.err
		}
	}

	return p.Sender.Send(ctx, req)
}

// TestPowerMeterRead covers failures at ticks 5 s apart. The first failure has no
// wait. The next ones wait 1 s, 2 s, 4 s, and 8 s, so only the fifth skips a tick.
// An answer ends the waiting.
func TestPowerMeterRead(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		bmc := fakebmc.New(fakebmc.Config{Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading()})
		sender := &powerSender{Sender: bmc, err: nil, delay: 0, asked: 0}
		meter := powerMeter{}

		for _, step := range []struct {
			name  string
			err   error
			asked int
			reads bool
		}{
			{name: "the first failure", err: assert.AnError, asked: 1, reads: false},
			{name: "the second failure", err: assert.AnError, asked: 2, reads: false},
			{name: "the third failure", err: assert.AnError, asked: 3, reads: false},
			{name: "the fourth failure", err: assert.AnError, asked: 4, reads: false},
			{name: "the fifth failure", err: assert.AnError, asked: 5, reads: false},
			{name: "the meter waits", err: nil, asked: 5, reads: false},
			{name: "the BMC answers", err: nil, asked: 6, reads: true},
			{name: "a later failure", err: assert.AnError, asked: 7, reads: false},
			{name: "the next tick reads again", err: nil, asked: 8, reads: true},
		} {
			sender.err = step.err

			power := meter.read(t.Context(), sender)
			assert.Equal(t, step.reads, power != nil, step.name)
			assert.Equal(t, step.asked, sender.asked, step.name)

			time.Sleep(5 * time.Second)
		}
	})
}

// TestPowerMeterReadSlow covers a BMC that leaves each request without an answer for
// 6 s. The wait after the second failure starts when that request fails.
func TestPowerMeterReadSlow(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		sender := &powerSender{
			Sender: fakebmc.New(fakebmc.Config{Sensors: fakebmc.R730xdSensors()}), err: assert.AnError,
			delay: 6 * time.Second, asked: 0,
		}
		meter := powerMeter{}

		for _, step := range []struct {
			name  string
			after time.Duration
			asked int
		}{
			{name: "the first failure", after: 0, asked: 1},
			{name: "the second failure", after: 0, asked: 2},
			{name: "the wait begins", after: 0, asked: 2},
			{name: "the wait has not passed", after: 999 * time.Millisecond, asked: 2},
			{name: "the wait has passed", after: time.Millisecond, asked: 3},
		} {
			time.Sleep(step.after)

			assert.Nil(t, meter.read(t.Context(), sender), step.name)
			assert.Equal(t, step.asked, sender.asked, step.name)
		}
	})
}

// TestPowerMeterReadUnsupported covers a BMC without DCMI. The wait grows to an
// hour, so a day of readings asks it 36 times.
func TestPowerMeterReadUnsupported(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		sender := &powerSender{
			Sender: fakebmc.New(fakebmc.Config{Sensors: fakebmc.R730xdSensors()}), err: nil, delay: 0, asked: 0,
		}
		meter, start := powerMeter{}, time.Now()

		for time.Since(start) <= 24*time.Hour {
			assert.Nil(t, meter.read(t.Context(), sender))

			time.Sleep(5 * time.Second)
		}

		assert.Equal(t, 36, sender.asked)
	})
}

// TestPowerMeterReadInactive covers a BMC that answers without a measurement.
// It gives no reading, and the meter doesn't wait.
func TestPowerMeterReadInactive(t *testing.T) {
	t.Parallel()

	inactive := fakebmc.R730xdPowerReading()
	inactive.Active = false

	bmc := fakebmc.New(fakebmc.Config{Sensors: fakebmc.R730xdSensors(), Power: inactive})
	sender := &powerSender{Sender: bmc, err: nil, delay: 0, asked: 0}
	meter := powerMeter{}

	assert.Nil(t, meter.read(t.Context(), sender))
	assert.Nil(t, meter.read(t.Context(), sender))
	assert.Equal(t, 2, sender.asked)
}
