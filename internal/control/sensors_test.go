// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// powerCutoff cuts off each request for a power reading.
type powerCutoff struct {
	ipmi.Sender

	// cancel runs at each request for a power reading.
	cancel context.CancelFunc

	// err is the error of each request for a power reading.
	err error
}

// Send passes a request on. It fails instead for a power reading.
//
// Parameters:
//   - ctx: cancellation for the request.
//   - req: the request.
//
// Returns:
//   - ipmi.Response: the response.
//   - error: the error for a power reading, or the sender's error.
func (p *powerCutoff) Send(ctx context.Context, req ipmi.Request) (ipmi.Response, error) {
	if req.NetFn == ipmi.NetFnGroupExtension && req.Command == dcmi.CmdGetPowerReading {
		p.cancel()

		return ipmi.Response{}, p.err
	}

	return p.Sender.Send(ctx, req)
}

// TestDiscoverPower covers the check for power readings. A BMC without DCMI has
// none, and neither does one whose check fails. A check cut off by its context
// fails the discovery, so a later one checks again. The request can report the
// deadline before the context does.
func TestDiscoverPower(t *testing.T) {
	t.Parallel()

	without := fakebmc.New(fakebmc.Config{Sensors: fakebmc.R730xdSensors()})

	found, err := discover(t.Context(), without, DefaultSensors())
	require.NoError(t, err)
	assert.False(t, found.hasPower)

	with := fakebmc.New(fakebmc.Config{Sensors: fakebmc.R730xdSensors(), Power: fakebmc.R730xdPowerReading()})

	found, err = discover(t.Context(), with, DefaultSensors())
	require.NoError(t, err)
	assert.True(t, found.hasPower)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	_, err = discover(ctx, &powerCutoff{Sender: with, cancel: cancel, err: assert.AnError}, DefaultSensors())
	require.ErrorIs(t, err, context.Canceled)

	for _, cutoff := range []error{context.DeadlineExceeded, context.Canceled} {
		early := &powerCutoff{Sender: with, cancel: func() {}, err: fmt.Errorf("lanplus: %w", cutoff)}

		_, err = discover(t.Context(), early, DefaultSensors())
		require.ErrorIs(t, err, cutoff)
	}

	failing := &powerCutoff{Sender: with, cancel: func() {}, err: assert.AnError}

	found, err = discover(t.Context(), failing, DefaultSensors())
	require.NoError(t, err)
	assert.False(t, found.hasPower)
}

// TestSelectorMatches covers each field and their combination.
func TestSelectorMatches(t *testing.T) {
	t.Parallel()

	sensor := sdr.FullSensor{Name: "Temp", Number: 0x0E, Entity: sdr.EntityProcessor, EntityInstance: 1}
	number, entity, one, two := uint8(0x0E), uint8(3), uint8(1), uint8(2)

	assert.True(t, Selector{Number: &number}.Matches(sensor))
	assert.True(t, Selector{Entity: &entity, Instance: &one}.Matches(sensor))
	assert.True(t, Selector{Name: "Temp"}.Matches(sensor))
	assert.False(t, Selector{Entity: &entity, Instance: &two}.Matches(sensor))
	assert.False(t, Selector{Name: "Inlet Temp"}.Matches(sensor))
	assert.False(t, Selector{}.Matches(sensor), "a zero selector matches nothing")
}

// TestSensorsValidate covers the defaults and each rejection.
func TestSensorsValidate(t *testing.T) {
	t.Parallel()

	require.NoError(t, DefaultSensors().Validate())

	for want, sensors := range map[string]Sensors{
		"Pick at least one CPU sensor.":                                   {},
		"CPU sensor 1 needs a number, an entity, an instance, or a name.": {CPUs: []Selector{{}}},
	} {
		err := sensors.Validate()
		require.ErrorIs(t, err, ErrSelector, want)
		assert.Equal(t, want, refusal.Sentence(err))
	}
}

// TestSensorsRoles covers the role each sensor gets. Only temperatures get
// one. The first inlet and exhaust matches win. A CPU selector may match
// several sensors.
func TestSensorsRoles(t *testing.T) {
	t.Parallel()

	temperature := func(name string, number uint8, entity sdr.EntityID) sdr.FullSensor {
		return sdr.FullSensor{Name: name, Number: number, Entity: entity, Type: sdr.SensorTemperature}
	}

	sensors := []sdr.FullSensor{
		temperature("Inlet Temp", 0x04, sdr.EntitySystemBoard),
		temperature("Inlet Temp", 0x05, sdr.EntitySystemBoard),
		temperature("Temp", 0x0E, sdr.EntityProcessor),
		temperature("Temp", 0x0F, sdr.EntityProcessor),
		temperature("Exhaust Temp", 0x01, sdr.EntitySystemBoard),
		{Name: "Fan1 RPM", Number: 0x30, Entity: sdr.EntityFan, Type: sdr.SensorFan},
		{Name: "Temp", Number: 0x10, Entity: sdr.EntityProcessor, Type: sdr.SensorVoltage},
	}

	assert.Equal(t, []Role{RoleInlet, "", RoleCPU, RoleCPU, RoleExhaust, "", ""}, DefaultSensors().Roles(sensors))
}

// TestParseSelector covers each field and their combination. A name may hold
// commas. The text round trips through String. Hex numbers read too.
func TestParseSelector(t *testing.T) {
	t.Parallel()

	four, three, one := uint8(4), uint8(3), uint8(1)

	for text, want := range map[string]Selector{
		"number=4":                {Number: &four},
		"number=0x04":             {Number: &four},
		"entity=3, instance=1":    {Entity: &three, Instance: &one},
		"name=Inlet Temp":         {Name: "Inlet Temp"},
		"entity=3,name=Temp, CPU": {Entity: &three, Name: "Temp, CPU"},
	} {
		selector, err := ParseSelector(text)
		require.NoError(t, err, text)
		assert.Equal(t, want, selector, text)

		again, err := ParseSelector(selector.String())
		require.NoError(t, err, text)
		assert.Equal(t, selector, again, text)
	}

	assert.Empty(t, Selector{}.String())

	for _, text := range []string{"", "  ", "number", "number=256", "number=x", "color=red", "name="} {
		_, err := ParseSelector(text)
		require.ErrorIs(t, err, ErrSelector, text)
	}
}
