// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"context"
	"testing"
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

		if p.err != nil {
			return ipmi.Response{}, p.err
		}
	}

	return p.Sender.Send(ctx, req)
}

// TestPowerMeterRead covers failures at ticks 5 s apart. The waits are 1 s, 2 s,
// 4 s, and 8 s, so only the fourth failure skips a tick. An answer ends the
// waiting, so the next failure waits 1 s.
func TestPowerMeterRead(t *testing.T) {
	t.Parallel()

	bmc := fakebmc.New(fakebmc.Config{Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading()})
	sender := &powerSender{Sender: bmc, err: nil, asked: 0}
	meter, start := powerMeter{}, time.Now()

	for _, step := range []struct {
		name  string
		err   error
		after time.Duration
		asked int
		reads bool
	}{
		{name: "the first failure", err: assert.AnError, after: 0, asked: 1, reads: false},
		{name: "the second failure", err: assert.AnError, after: 5 * time.Second, asked: 2, reads: false},
		{name: "the third failure", err: assert.AnError, after: 10 * time.Second, asked: 3, reads: false},
		{name: "the fourth failure", err: assert.AnError, after: 15 * time.Second, asked: 4, reads: false},
		{name: "the meter waits", err: nil, after: 20 * time.Second, asked: 4, reads: false},
		{name: "the BMC answers", err: nil, after: 25 * time.Second, asked: 5, reads: true},
		{name: "a later failure", err: assert.AnError, after: 30 * time.Second, asked: 6, reads: false},
		{name: "the next tick reads again", err: nil, after: 35 * time.Second, asked: 7, reads: true},
	} {
		sender.err = step.err

		power := meter.read(t.Context(), sender, start.Add(step.after))
		assert.Equal(t, step.reads, power != nil, step.name)
		assert.Equal(t, step.asked, sender.asked, step.name)
	}
}

// TestPowerMeterReadUnsupported covers a BMC without DCMI. The wait grows to an
// hour, so a day of readings asks it 35 times.
func TestPowerMeterReadUnsupported(t *testing.T) {
	t.Parallel()

	sender := &powerSender{Sender: fakebmc.New(fakebmc.Config{Sensors: fakebmc.R730xdSensors()}), err: nil, asked: 0}
	meter, start := powerMeter{}, time.Now()

	for after := time.Duration(0); after <= 24*time.Hour; after += 5 * time.Second {
		assert.Nil(t, meter.read(t.Context(), sender, start.Add(after)))
	}

	assert.Equal(t, 35, sender.asked)
}

// TestPowerMeterReadInactive covers a BMC that answers without a measurement.
// It gives no reading, and the meter doesn't wait.
func TestPowerMeterReadInactive(t *testing.T) {
	t.Parallel()

	inactive := fakebmc.R730xdPowerReading()
	inactive.Active = false

	bmc := fakebmc.New(fakebmc.Config{Sensors: fakebmc.R730xdSensors(), Power: inactive})
	sender := &powerSender{Sender: bmc, err: nil, asked: 0}
	meter, now := powerMeter{}, time.Now()

	assert.Nil(t, meter.read(t.Context(), sender, now))
	assert.Nil(t, meter.read(t.Context(), sender, now))
	assert.Equal(t, 2, sender.asked)
}
