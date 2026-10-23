// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package sdr_test

import (
	"context"
	"testing"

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
// reservations: the walk stops instead of looping forever.
func TestReadRepositoryReservationLimit(t *testing.T) {
	t.Parallel()

	sess, _ := session(t, fakebmc.Config{Sensors: fakebmc.R730xdSensors(), ReservationCancels: 100})

	_, err := sdr.ReadRepository(t.Context(), sess)
	require.ErrorIs(t, err, sdr.ErrRepository)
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
