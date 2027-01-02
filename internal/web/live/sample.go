// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package live

import (
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// Sample is a control tick as the API shows it.
type Sample struct {
	// Time is when the tick ran.
	Time time.Time `json:"time"`

	// ControlTemp is the temperature the curve was read at. It is set when the
	// sensors read.
	ControlTemp *float64 `json:"controlTemp"`

	// PolicyPercent is the speed the policy asked for before the hard limits.
	// It includes anticipation's ramp.
	PolicyPercent *float64 `json:"policyPercent"`

	// CommandPercent is the speed gpsu last set while it controls the fans. A
	// failed command leaves it unchanged.
	CommandPercent *uint8 `json:"commandPercent"`

	// PowerWatts is the system power when the BMC reports it.
	PowerWatts *uint16 `json:"powerWatts"`

	// Server is the server's name.
	Server string `json:"server"`

	// Mode is who controls the fans. A failed command leaves it unchanged.
	Mode control.Mode `json:"mode"`

	// Reason explains a handoff to the iDRAC or a maximum speed. With a
	// SendError, it explains the command that failed.
	Reason control.Reason `json:"reason,omitempty"`

	// ReadError is why the sensors could not be read, or "".
	ReadError string `json:"readError,omitempty"`

	// SendError is why the fan command failed, or "".
	SendError string `json:"sendError,omitempty"`

	// Temperatures are the selected temperatures.
	Temperatures []Temperature `json:"temperatures"`

	// Fans are the fan speeds.
	Fans []Fan `json:"fans"`

	// Sent reports that a command reached the BMC in this tick.
	Sent bool `json:"sent"`

	// Passive reports a tick that sent nothing by design.
	Passive bool `json:"passive"`

	// Unsettled reports that a failed command may have changed the fans. It
	// lasts until a command reaches the BMC.
	Unsettled bool `json:"unsettled"`
}

// Temperature is one temperature reading.
type Temperature struct {
	// Name is the sensor's name.
	Name string `json:"name"`

	// Role is what the sensor measures.
	Role control.Role `json:"role"`

	// Celsius is the reading.
	Celsius float64 `json:"celsius"`

	// Number is the sensor number.
	Number uint8 `json:"number"`
}

// Fan is one fan's speed.
type Fan struct {
	// Name is the fan's name.
	Name string `json:"name"`

	// RPM is its speed.
	RPM float64 `json:"rpm"`
}

// lastPercent returns the fan speed gpsu last set.
//
// Returns:
//   - float64: the speed, or 0 while gpsu doesn't control the fans.
func (s *Sample) lastPercent() float64 {
	if s.CommandPercent == nil {
		return 0
	}

	return float64(*s.CommandPercent)
}

// AverageRPM returns the fans' average speed.
//
// Parameters:
//   - fans: the fans that read.
//
// Returns:
//   - float64: the average in RPM.
//   - bool: false without fans.
func AverageRPM(fans []Fan) (float64, bool) {
	if len(fans) == 0 {
		return 0, false
	}

	var sum float64

	for _, fan := range fans {
		sum += fan.RPM
	}

	return sum / float64(len(fans)), true
}

// sampleOf converts a controller's sample.
//
// Parameters:
//   - server: the server's name.
//   - sample: the sample.
//
// Returns:
//   - Sample: the sample as the API shows it.
func sampleOf(server string, sample *control.Sample) Sample {
	converted := Sample{
		Time: sample.Time, ControlTemp: nil, PolicyPercent: nil, CommandPercent: nil, PowerWatts: nil,
		Server: server, Mode: sample.Mode, Reason: sample.Command.Reason, ReadError: "", SendError: "",
		Temperatures: make([]Temperature, 0, len(sample.Temperatures)), Fans: make([]Fan, 0, len(sample.Fans)),
		Sent: sample.Sent, Passive: sample.Passive, Unsettled: sample.Unsettled,
	}

	if sample.ReadErr != nil {
		converted.ReadError = sample.ReadErr.Error()
	} else {
		converted.ControlTemp = new(sample.Decision.ControlTemp)
		converted.PolicyPercent = new(sample.Decision.Percent)
	}

	if sample.SendErr != nil {
		converted.SendError = sample.SendErr.Error()
	}

	if percent, manual := sample.ManualPercent(); manual {
		converted.CommandPercent = &percent
	}

	if sample.Power != nil {
		converted.PowerWatts = new(sample.Power.Current)
	}

	for _, temperature := range sample.Temperatures {
		converted.Temperatures = append(converted.Temperatures, Temperature{
			Name: temperature.Name, Role: temperature.Role, Celsius: temperature.Celsius, Number: temperature.Number,
		})
	}

	for _, fan := range sample.Fans {
		converted.Fans = append(converted.Fans, Fan{Name: fan.Name, RPM: fan.RPM})
	}

	return converted
}
