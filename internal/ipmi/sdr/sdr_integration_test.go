// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package sdr_test

import (
	"context"
	"encoding/binary"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/fakebmc"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/sdr"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// locator is a Management Controller Device Locator record (type 12h). The
// walk must read it and FullSensors must skip it. IPMI v2.0 rev 1.1 §43.9.
var locator = append([]byte{0, 0, 0x51, 0x12, 16, 0x20, 0, 0, 0x01, 0, 0, 0, 0x2E, 1, 0, 0xC5}, "iDRAC"...)

// slowSender answers each request after a delay.
type slowSender struct {
	// sender answers the requests.
	sender ipmi.Sender

	// delay is how long each request takes.
	delay time.Duration
}

// Send waits for the delay and passes the request on.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - req: the request.
//
// Returns:
//   - ipmi.Response: the response.
//   - error: a failure to send.
func (s *slowSender) Send(ctx context.Context, req ipmi.Request) (ipmi.Response, error) {
	time.Sleep(s.delay)

	return s.sender.Send(ctx, req)
}

// session opens a session with a fake BMC built from cfg and closes both when
// the test ends.
//
// Parameters:
//   - t: the test.
//   - cfg: the fake BMC's configuration. Users is filled in.
//
// Returns:
//   - *lanplus.Session: the session.
//   - *fakebmc.Server: the fake BMC.
func session(t *testing.T, cfg fakebmc.Config) (*lanplus.Session, *fakebmc.Server) {
	t.Helper()

	cfg.Users = []fakebmc.User{{Name: "gpsu", Password: "calvin", Privilege: ipmi.PrivilegeAdministrator}}

	server, err := fakebmc.Start(cfg)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, server.Close()) })

	sess, err := lanplus.Open(t.Context(), lanplus.Config{
		Address: server.Addr(), Username: "gpsu", Password: secret.Secret("calvin"), BMCKey: "",
		CipherSuites: nil, Timeout: 0, Retries: 0, Privilege: 0,
	})
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, sess.Close(context.WithoutCancel(t.Context()))) })

	return sess, server
}

// readImpatiently reads part of each record the way a tool that never waits
// does. It reserves again at once when its reservation is canceled.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sender: the session.
//   - records: how many records the repository holds.
//
// Returns:
//   - error: a failure to send, or a reservation error.
func readImpatiently(ctx context.Context, sender ipmi.Sender, records int) error {
	const parts = 3

	var reservation uint16

	for done := 0; done < parts*records; {
		data := binary.LittleEndian.AppendUint16(nil, reservation)
		data = binary.LittleEndian.AppendUint16(data, uint16(done/parts+1))

		resp, err := sender.Send(ctx, ipmi.Request{
			Data: append(data, sdr.HeaderLength, 1), NetFn: ipmi.NetFnStorage, Command: sdr.CmdGetSDR,
		})
		if err != nil {
			return err
		}

		if resp.Code == ipmi.CompletionOK {
			done++

			continue
		}

		reservation, err = sdr.Reserve(ctx, sender)
		if err != nil {
			return err
		}
	}

	return nil
}

// TestReadRepository covers the whole walk against a BMC that caps reads at
// 16 bytes and cancels two reservations mid-walk. The reader shrinks its reads
// and reserves again. Every record arrives intact.
func TestReadRepository(t *testing.T) {
	t.Parallel()

	sess, _ := session(t, fakebmc.Config{
		Sensors: fakebmc.R730xdSensors(), Records: [][]byte{locator}, MaxSDRRead: 16, ReservationCancels: 2,
	})

	records, err := sdr.ReadRepository(t.Context(), sess)
	require.NoError(t, err)
	require.Len(t, records, len(fakebmc.R730xdSensors())+1)
	assert.Equal(t, sdr.RecordType(0x12), records[len(records)-1].Header.Type)

	sensors, err := sdr.FullSensors(records)
	require.NoError(t, err)
	require.Len(t, sensors, len(fakebmc.R730xdSensors()))

	for i, want := range fakebmc.R730xdSensors() {
		want.Record.RecordID = uint16(i + 1)
		assert.Equal(t, want.Record, sensors[i])
	}
}

// TestReadingsConvert covers the sensors gpsu controls with: each reading
// converts to the expected value in its unit.
func TestReadingsConvert(t *testing.T) {
	t.Parallel()

	sess, server := session(t, fakebmc.Config{Sensors: fakebmc.R730xdSensors()})

	records, err := sdr.ReadRepository(t.Context(), sess)
	require.NoError(t, err)

	sensors, err := sdr.FullSensors(records)
	require.NoError(t, err)

	want := map[uint8]float64{
		fakebmc.R730xdCPU1: 40, fakebmc.R730xdCPU2: 42, fakebmc.R730xdInlet: 22,
		fakebmc.R730xdExhaust: 31, fakebmc.R730xdFan1: 3600, fakebmc.R730xdPower: 112,
	}

	for _, sensor := range sensors {
		expected, ok := want[sensor.Number]
		if !ok {
			continue
		}

		reading, readErr := sdr.GetSensorReading(t.Context(), sess, sensor.Number)
		require.NoError(t, readErr)

		value, valid := sensor.Value(reading)
		require.True(t, valid, sensor.Name)
		assert.InDelta(t, expected, value, 1e-9, sensor.Name)
	}

	server.SetReading(fakebmc.R730xdCPU1, 0, true)

	reading, err := sdr.GetSensorReading(t.Context(), sess, fakebmc.R730xdCPU1)
	require.NoError(t, err)
	assert.False(t, reading.Valid(), "an unavailable reading is not valid")

	_, err = sdr.GetSensorReading(t.Context(), sess, 0xEE)
	require.ErrorIs(t, err, ipmi.ErrCompletionCode)
}

// TestReadRepositoryGivesUp covers a BMC that refuses even the smallest read.
func TestReadRepositoryGivesUp(t *testing.T) {
	t.Parallel()

	sess, _ := session(t, fakebmc.Config{Sensors: fakebmc.R730xdSensors(), MaxSDRRead: 2})

	_, err := sdr.ReadRepository(t.Context(), sess)
	require.ErrorIs(t, err, sdr.ErrRepository)
}

// TestReadRepositoryReservationLimit covers a repository that keeps canceling
// reservations. The walk stops after waiting 5 to 10 s in all.
func TestReadRepositoryReservationLimit(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		start := time.Now()

		_, err := sdr.ReadRepository(t.Context(), fakebmc.New(fakebmc.Config{
			Sensors: fakebmc.R730xdSensors(), ReservationCancels: 100,
		}))
		require.ErrorIs(t, err, sdr.ErrRepository)
		assert.GreaterOrEqual(t, time.Since(start), 4875*time.Millisecond)
		assert.LessOrEqual(t, time.Since(start), 9750*time.Millisecond)
	})
}

// TestReadRepositoryStops covers a context that ends while the walk waits to
// reserve again. The walk ends at once.
func TestReadRepositoryStops(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		start := time.Now()

		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()

		_, err := sdr.ReadRepository(ctx, fakebmc.New(fakebmc.Config{
			Sensors: fakebmc.R730xdSensors(), ReservationCancels: 100,
		}))
		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Equal(t, 100*time.Millisecond, time.Since(start))
	})
}

// TestReadRepositoryShared covers a second client that reads the repository at
// the same moment. A walk alone takes about 4 s. Every walk still finishes,
// whether the other client waits the same way or reserves again at once.
func TestReadRepositoryShared(t *testing.T) {
	t.Parallel()

	const (
		delay = 120 * time.Millisecond
		runs  = 200
	)

	sensors := fakebmc.R730xdSensors()

	for name, other := range map[string]func(context.Context, ipmi.Sender) error{
		"another gpsu": func(ctx context.Context, sender ipmi.Sender) error {
			_, err := sdr.ReadRepository(ctx, sender)

			return err
		},
		"a tool that never waits": func(ctx context.Context, sender ipmi.Sender) error {
			return readImpatiently(ctx, sender, len(sensors))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for range runs {
				synctest.Test(t, func(t *testing.T) {
					sender := &slowSender{sender: fakebmc.New(fakebmc.Config{Sensors: sensors}), delay: delay}
					done := make(chan error, 1)

					go func() { done <- other(t.Context(), sender) }()

					records, err := sdr.ReadRepository(t.Context(), sender)
					require.NoError(t, err)
					assert.Len(t, records, len(sensors))
					require.NoError(t, <-done)
				})
			}
		})
	}
}

// TestEmptyRepository covers a BMC with no records: the first Get SDR fails
// with "not present".
func TestEmptyRepository(t *testing.T) {
	t.Parallel()

	sess, _ := session(t, fakebmc.Config{})

	_, err := sdr.ReadRepository(t.Context(), sess)
	require.ErrorIs(t, err, ipmi.ErrCompletionCode)
}

// TestReadRepositorySmallReads covers a BMC that returns at most 4 bytes per
// read. Even the 5-byte header then arrives in two pieces.
func TestReadRepositorySmallReads(t *testing.T) {
	t.Parallel()

	sess, _ := session(t, fakebmc.Config{Sensors: fakebmc.R730xdSensors(), MaxSDRRead: 4})

	records, err := sdr.ReadRepository(t.Context(), sess)
	require.NoError(t, err)

	sensors, err := sdr.FullSensors(records)
	require.NoError(t, err)
	assert.Len(t, sensors, len(fakebmc.R730xdSensors()))
}
