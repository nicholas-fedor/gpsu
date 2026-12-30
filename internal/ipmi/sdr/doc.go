// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package sdr reads a BMC's Sensor Data Record (SDR) repository and its
// sensors.
//
// [ReadRepository] walks the repository with Reserve SDR Repository and
// partial Get SDR reads (IPMI v2.0 rev 1.1 §33.11 and §33.12). It shrinks the
// read size when the BMC cannot return as many bytes. It waits and reserves
// again when a reservation is canceled.
//
// [ParseFullSensor] decodes the Full Sensor Records (§43.1, Table 43-1) that
// describe analog sensors such as temperatures and fan speeds.
// [Factors.Convert] turns a raw reading from [GetSensorReading] (§35.14) into
// units with the formula of §36.3.
package sdr
