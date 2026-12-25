// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"fmt"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/fleet"
)

// noticeTest is one notice and the text it must have.
type noticeTest struct {
	// said is the notice.
	said notice

	// title is its title.
	title string

	// message is its message.
	message string

	// severity is its severity.
	severity Severity
}

// check runs a table of notices. Each message must name the server. Some
// services show no title.
//
// Parameters:
//   - t: the test.
//   - tests: the notices by scenario.
func check(t *testing.T, tests map[string]noticeTest) {
	t.Helper()

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, notice{title: test.title, message: test.message, severity: test.severity}, test.said)
			assert.Contains(t, test.said.message, "r730xd", "the message must make sense without its title")
		})
	}
}

// at returns the time some seconds into a test.
//
// Parameters:
//   - seconds: the seconds.
//
// Returns:
//   - time.Time: the time.
func at(seconds int64) time.Time { return time.Unix(seconds, 0) }

// clockAt returns a ticker whose next sample comes at a time.
//
// Parameters:
//   - seconds: the time in seconds.
//
// Returns:
//   - *ticker: the ticker.
func clockAt(seconds int64) *ticker { return &ticker{at: at(seconds - 10)} }

// changed applies a change to a sample.
//
// Parameters:
//   - sample: the sample.
//   - change: the change.
//
// Returns:
//   - *control.Sample: the same sample.
func changed(sample *control.Sample, change func(sample *control.Sample)) *control.Sample {
	change(sample)

	return sample
}

// passively makes a sample one of passive mode.
//
// Parameters:
//   - sample: the sample.
func passively(sample *control.Sample) { sample.Passive = true }

// blind makes a sample one without a CPU temperature.
//
// Parameters:
//   - sample: the sample.
func blind(sample *control.Sample) {
	sample.Decision = control.Decision{Reason: control.ReasonNoCPU, Handoff: true}
	sample.Command.Reason = control.ReasonNoCPU
}

// TestLimitReached covers a temperature at its limit or a missing one. The
// message says what gpsu did about it.
func TestLimitReached(t *testing.T) {
	t.Parallel()

	const inlet = "r730xd's inlet temperature reached 39 °C. Its limit is 38 °C."

	full := changed(clockAt(100).hot(control.ModeManual), func(sample *control.Sample) {
		sample.Command.Percent, sample.Percent = 100, 100
		sample.Decision.Reason, sample.Decision.Temp, sample.Decision.Limit = control.ReasonExhaust, 61, 60
	})
	overridden := changed(clockAt(100).hot(control.ModeAuto), func(sample *control.Sample) {
		sample.Override = &control.Override{Kind: control.OverrideAuto}
	})

	check(t, map[string]noticeTest{
		"maximum": {
			said:  limitReached("r730xd", &serverState{}, clockAt(100).hot(control.ModeManual)),
			title: "r730xd is too hot", message: inlet + " gpsu set the fans to their 80% maximum.",
			severity: SeverityCritical,
		},
		"maximum of 100%": {
			said: limitReached("r730xd", &serverState{}, full), title: "r730xd is too hot",
			message:  "r730xd's exhaust temperature reached 61 °C. Its limit is 60 °C. gpsu set the fans to 100%.",
			severity: SeverityCritical,
		},
		"handoff": {
			said:  limitReached("r730xd", &serverState{}, clockAt(100).hot(control.ModeAuto)),
			title: "r730xd handed off to the iDRAC", message: inlet + " The iDRAC runs the fans until the server cools.",
			severity: SeverityCritical,
		},
		"handoff after the maximum": {
			said:  limitReached("r730xd", &serverState{limitSince: at(40)}, clockAt(100).hot(control.ModeAuto)),
			title: "r730xd handed off to the iDRAC", severity: SeverityCritical,
			message: "r730xd's inlet temperature kept rising with the fans at their maximum. It is now 39 °C. " +
				"Its limit is 38 °C. The iDRAC runs the fans until the server cools.",
		},
		"handoff while the iDRAC has the fans": {
			said: limitReached("r730xd", &serverState{limitSince: at(40), autoSince: at(80)},
				clockAt(100).hot(control.ModeAuto)),
			title: "r730xd handed off to the iDRAC", message: inlet + " The iDRAC runs the fans until the server cools.",
			severity: SeverityCritical,
		},
		"handoff without a CPU temperature": {
			said:  limitReached("r730xd", &serverState{}, changed(clockAt(100).hot(control.ModeAuto), blind)),
			title: "r730xd handed off to the iDRAC", severity: SeverityCritical,
			message: "r730xd's iDRAC reports no CPU temperature. gpsu can't set a safe fan speed without it. " +
				"The iDRAC runs the fans until it returns.",
		},
		"override to iDRAC auto": {
			said:  limitReached("r730xd", &serverState{mode: control.ModeAuto}, overridden),
			title: "r730xd is too hot", severity: SeverityCritical,
			message: inlet + " An override already keeps the fans on iDRAC auto.",
		},
		"override to iDRAC auto set at the maximum": {
			said:  limitReached("r730xd", &serverState{mode: control.ModeManual, limitSince: at(40)}, overridden),
			title: "r730xd handed off to the iDRAC", severity: SeverityCritical,
			message: "r730xd's inlet temperature kept rising with the fans at their maximum. It is now 39 °C. " +
				"Its limit is 38 °C. The iDRAC runs the fans until the server cools.",
		},
		"passive maximum": {
			said:  limitReached("r730xd", &serverState{}, changed(clockAt(100).hot(control.ModeManual), passively)),
			title: "r730xd is too hot", severity: SeverityWarning,
			message: inlet + " gpsu would have set the fans to their 80% maximum. Passive mode sent no command.",
		},
		"passive handoff": {
			said:  limitReached("r730xd", &serverState{}, changed(clockAt(100).hot(control.ModeAuto), passively)),
			title: "r730xd would hand off to the iDRAC", message: inlet + " Passive mode sent no command.",
			severity: SeverityWarning,
		},
	})
}

// TestFansStuck covers fans that ignore a command that protects the server.
// The message never claims that the command worked.
func TestFansStuck(t *testing.T) {
	t.Parallel()

	const (
		wontHandOff = "gpsu can't read r730xd's sensors or hand off to its iDRAC. The iDRAC isn't answering. " +
			"Check its network connection."
		inlet = "r730xd's inlet temperature reached 39 °C. Its limit is 38 °C."
	)

	unset := func(sample *control.Sample) { sample.Mode, sample.Percent = control.ModeUnknown, 0 }

	check(t, map[string]noticeTest{
		"no readings": {
			said:  fansStuck("r730xd", unsent(clockAt(100).unread())),
			title: "r730xd's fans are stuck at 11%", severity: SeverityCritical,
			message: wontHandOff + " The fans were last set to 11% and may not speed up if the server heats up.",
		},
		"no readings since the start": {
			said:  fansStuck("r730xd", changed(unsent(clockAt(100).unread()), unset)),
			title: "gpsu can't control r730xd's fans", severity: SeverityCritical,
			message: wontHandOff + " gpsu hasn't set the fans since it started.",
		},
		"no readings after the fans were half taken": {
			said: fansStuck("r730xd", changed(unsent(clockAt(100).unread()), func(sample *control.Sample) {
				sample.Mode, sample.Percent = control.ModeAuto, 0
			})),
			title: "gpsu can't control r730xd's fans", severity: SeverityCritical,
			message: wontHandOff + " The fans may still run at a fixed speed.",
		},
		"hot": {
			said:  fansStuck("r730xd", unsent(clockAt(100).hot(control.ModeManual))),
			title: "r730xd is too hot and its fans are stuck at 11%", severity: SeverityCritical,
			message: inlet + " gpsu couldn't set the fans to 80%. The iDRAC isn't answering. Check the server now.",
		},
		"hot since the start": {
			said:  fansStuck("r730xd", changed(unsent(clockAt(100).hot(control.ModeAuto)), unset)),
			title: "r730xd is too hot and gpsu can't control its fans", severity: SeverityCritical,
			message: inlet + " gpsu couldn't hand off to the iDRAC. The iDRAC isn't answering. Check the server now.",
		},
		"no CPU temperature": {
			said:  fansStuck("r730xd", unsent(changed(clockAt(100).hot(control.ModeAuto), blind))),
			title: "r730xd's fans are stuck at 11%", severity: SeverityCritical,
			message: "r730xd's iDRAC reports no CPU temperature. gpsu couldn't hand off to the iDRAC. " +
				"The iDRAC isn't answering. Check its network connection. " +
				"The fans were last set to 11% and may not speed up if the server heats up.",
		},
	})
}

// TestFansFreed covers stuck fans that take the command. The message says
// which problem still lasts.
func TestFansFreed(t *testing.T) {
	t.Parallel()

	stuck := &serverState{stuckSince: at(10), percent: 11}

	check(t, map[string]noticeTest{
		"handoff during an outage": {
			said: fansFreed("r730xd", &serverState{stuckSince: at(10), percent: 11, unreadableSent: true},
				clockAt(100).unread()),
			title: "r730xd handed off to the iDRAC", severity: SeverityWarning,
			message: "r730xd's fans were stuck at 11% for 1m 30s. The iDRAC runs them now. " +
				"gpsu still can't read the server's sensors.",
		},
		"never controlled": {
			said:  fansFreed("r730xd", &serverState{stuckSince: at(10)}, clockAt(100).unread()),
			title: "r730xd handed off to the iDRAC", severity: SeverityWarning,
			message: "gpsu couldn't control r730xd's fans for 1m 30s. The iDRAC runs them now.",
		},
		"maximum": {
			said:  fansFreed("r730xd", stuck, clockAt(100).hot(control.ModeManual)),
			title: "r730xd's fans are no longer stuck", severity: SeverityWarning,
			message: "r730xd's fans were stuck at 11% for 1m 30s. They run at 80% now. " +
				"r730xd's inlet temperature reached 39 °C. Its limit is 38 °C.",
		},
	})
}

// TestReturned covers a server back to normal. The message says for how long
// the fans ran at their maximum, on iDRAC auto, or stuck. In passive mode it
// says how long they would have.
func TestReturned(t *testing.T) {
	t.Parallel()

	const (
		below = "r730xd's inlet temperature is below its limit again."
		curve = " r730xd follows its curve again. Its fans run at 11% now."
	)

	fixed := changed(clockAt(100).follows(), func(sample *control.Sample) {
		sample.Override = &control.Override{Kind: control.OverrideFixed, Percent: 11}
	})

	check(t, map[string]noticeTest{
		"maximum": {
			said: returned("r730xd", &serverState{reason: control.ReasonInlet, limitSince: at(40)},
				clockAt(100).follows()),
			title: "r730xd is back on its curve", severity: SeverityInfo,
			message: below + " The fans ran at their maximum for 1m 0s." + curve,
		},
		"handoff": {
			said: returned("r730xd", &serverState{reason: control.ReasonNoCPU, limitSince: at(40), autoSince: at(40)},
				clockAt(100).follows()),
			title: "r730xd is back on its curve", severity: SeverityInfo,
			message: "r730xd's iDRAC reports the CPU temperature again. The iDRAC ran the fans for 1m 0s." + curve,
		},
		"handoff after the maximum": {
			said: returned("r730xd", &serverState{reason: control.ReasonInlet, limitSince: at(40), autoSince: at(70)},
				clockAt(100).follows()),
			title: "r730xd is back on its curve", severity: SeverityInfo,
			message: below + " The iDRAC ran the fans for 30s." + curve,
		},
		"handoff that a failed command put in doubt": {
			said: returned("r730xd", &serverState{
				reason: control.ReasonInlet, limitSince: at(40), autoSince: at(40), unsettledSince: at(90),
			}, clockAt(100).follows()),
			title: "r730xd is back on its curve", severity: SeverityInfo,
			message: below + " The iDRAC ran the fans for 50s." + curve,
		},
		"stuck": {
			said: returned("r730xd", &serverState{
				reason: control.ReasonInlet, limitSince: at(40), stuckSince: at(40), percent: 11, stuckSent: true,
			}, clockAt(100).follows()),
			title: "r730xd is back on its curve", severity: SeverityInfo,
			message: below + " r730xd's fans were stuck at 11% for 1m 0s." + curve,
		},
		"no inlet reading": {
			said: returned("r730xd", &serverState{reason: control.ReasonInlet, limitSince: at(40)},
				changed(clockAt(100).follows(), func(sample *control.Sample) { sample.Readings.HasInlet = false })),
			title: "r730xd is back on its curve", severity: SeverityInfo,
			message: "r730xd's iDRAC reports no inlet temperature. It was at its limit before." +
				" The fans ran at their maximum for 1m 0s." + curve,
		},
		"no exhaust reading": {
			said: returned("r730xd", &serverState{reason: control.ReasonExhaust, limitSince: at(40)},
				changed(clockAt(100).follows(), func(sample *control.Sample) { sample.Readings.HasExhaust = false })),
			title: "r730xd is back on its curve", severity: SeverityInfo,
			message: "r730xd's iDRAC reports no exhaust temperature. It was at its limit before." +
				" The fans ran at their maximum for 1m 0s." + curve,
		},
		"override": {
			said:  returned("r730xd", &serverState{reason: control.ReasonInlet, limitSince: at(40)}, fixed),
			title: "r730xd is back on its override", severity: SeverityInfo,
			message: below + " The fans ran at their maximum for 1m 0s. r730xd follows its 11% override again.",
		},
		"passive maximum": {
			said: returned("r730xd", &serverState{reason: control.ReasonInlet, limitSince: at(40)},
				changed(clockAt(100).follows(), passively)),
			title: "r730xd would be back on its curve", severity: SeverityInfo,
			message: below + " The fans would have run at their maximum for 1m 0s. Passive mode sent no command.",
		},
		"passive handoff": {
			said: returned("r730xd", &serverState{reason: control.ReasonInlet, limitSince: at(40), autoSince: at(40)},
				changed(clockAt(100).follows(), passively)),
			title: "r730xd would be back on its curve", severity: SeverityInfo,
			message: below + " The iDRAC would have run the fans for 1m 0s. Passive mode sent no command.",
		},
	})
}

// TestUnreadable covers an outage of the sensors and its end.
func TestUnreadable(t *testing.T) {
	t.Parallel()

	const problem = "gpsu can't read r730xd's sensors. The iDRAC isn't answering. Check its network connection."

	check(t, map[string]noticeTest{
		"handed off": {
			said: unreadable("r730xd", clockAt(100).unread()), title: "gpsu can't read r730xd",
			message: problem + " The fans stay on iDRAC auto until readings return.", severity: SeverityWarning,
		},
		"passive": {
			said:  unreadable("r730xd", changed(clockAt(100).unread(), passively)),
			title: "gpsu can't read r730xd", message: problem, severity: SeverityWarning,
		},
		"over": {
			said:  readable("r730xd", &serverState{unreadableSince: at(10)}, clockAt(100).follows()),
			title: "gpsu can read r730xd again", severity: SeverityInfo,
			message: "gpsu couldn't read r730xd's sensors for 1m 30s. r730xd follows its curve again. " +
				"Its fans run at 11% now.",
		},
	})
}

// TestSilent covers a server without readings and its return.
func TestSilent(t *testing.T) {
	t.Parallel()

	const checks = " Check that the iDRAC answers. Restart gpsu if it does."

	check(t, map[string]noticeTest{
		"fans at a speed": {
			said:  silent("r730xd", &serverState{mode: control.ModeManual, percent: 11}, 45*time.Second),
			title: "r730xd's fan control stopped", severity: SeverityCritical,
			message: "gpsu has had no reading from r730xd for 45s. The fans were last set to 11%." + checks,
		},
		"fans on iDRAC auto": {
			said:  silent("r730xd", &serverState{mode: control.ModeAuto}, 45*time.Second),
			title: "r730xd's fan control stopped", severity: SeverityCritical,
			message: "gpsu has had no reading from r730xd for 45s. The fans were last on iDRAC auto." + checks,
		},
		"passive": {
			said: silent("r730xd", &serverState{mode: control.ModeManual, percent: 11, passive: true},
				45*time.Second),
			title: "r730xd's fan control stopped", severity: SeverityCritical,
			message: "gpsu has had no reading from r730xd for 45s." + checks,
		},
		"never read": {
			said:  silent("r730xd", &serverState{}, 45*time.Second),
			title: "r730xd's fan control stopped", severity: SeverityCritical,
			message: "gpsu has had no reading from r730xd for 45s." + checks,
		},
		"runs again": {
			said:  runsAgain("r730xd", &serverState{silentSince: at(10)}, clockAt(100).follows()),
			title: "r730xd's fan control runs again", severity: SeverityInfo,
			message: "gpsu had no regular readings from r730xd for 1m 30s. r730xd follows its curve again. " +
				"Its fans run at 11% now.",
		},
	})
}

// TestOverrideEnded covers an override that ran out. It names the local user
// who set it. An identity provider's subject is an ID. It is left out.
func TestOverrideEnded(t *testing.T) {
	t.Parallel()

	const curve = " r730xd follows its curve again. Its fans run at 11% now."

	// after returns a sample of the tick that found an override had run out.
	after := func(expired *control.Override) *control.Sample {
		return changed(clockAt(100).follows(), func(sample *control.Sample) { sample.Expired = expired })
	}

	check(t, map[string]noticeTest{
		"fixed speed": {
			said: overrideEnded("r730xd",
				after(&control.Override{Kind: control.OverrideFixed, Percent: 40, Actor: "local:sam"})),
			title: "r730xd's override ended", severity: SeverityInfo,
			message: "r730xd's 40% override ended. It was set by sam." + curve,
		},
		"iDRAC auto": {
			said: overrideEnded("r730xd",
				after(&control.Override{Kind: control.OverrideAuto, Actor: "8f3c1f0e-2b9a-4c57-9d5e-7a1f0c2b6d44"})),
			title: "r730xd's override ended", severity: SeverityInfo,
			message: "r730xd's override to iDRAC auto ended." + curve,
		},
	})
}

// TestRunningNow covers what runs the fans at the moment a notice is sent.
func TestRunningNow(t *testing.T) {
	t.Parallel()

	overridden := func(kind control.OverrideKind, mode control.Mode) *control.Sample {
		return changed(clockAt(100).follows(), func(sample *control.Sample) {
			sample.Override = &control.Override{Kind: kind, Percent: 11}
			sample.Command.Reason, sample.Command.Mode, sample.Mode = control.ReasonOverride, mode, mode
		})
	}

	tests := map[string]struct {
		// sample is the tick's sample.
		sample *control.Sample

		// want is the sentence.
		want string
	}{
		"curve":       {clockAt(100).follows(), "r730xd follows its curve again. Its fans run at 11% now."},
		"passive":     {changed(clockAt(100).follows(), passively), "The server is in passive mode."},
		"stuck":       {unsent(clockAt(100).hot(control.ModeManual)), "gpsu can't control its fans right now."},
		"no readings": {clockAt(100).unread(), "The fans stay on iDRAC auto until readings return."},
		"handed off":  {clockAt(100).hot(control.ModeAuto), "The iDRAC runs the fans for now."},
		"maximum":     {clockAt(100).hot(control.ModeManual), "The fans run at their 80% maximum for now."},
		"after an override to iDRAC auto": {
			changed(overridden(control.OverrideAuto, control.ModeAuto), func(sample *control.Sample) {
				sample.Override = nil
			}), "The iDRAC runs the fans for now.",
		},
		"hot under an override": {
			changed(clockAt(100).hot(control.ModeManual), func(sample *control.Sample) {
				sample.Override = &control.Override{Kind: control.OverrideFixed, Percent: 20}
			}), "The fans run at their 80% maximum for now.",
		},
		"fixed override": {
			overridden(control.OverrideFixed, control.ModeManual), "r730xd follows its 11% override again.",
		},
		"fixed override while the fans still fall to its speed": {
			changed(overridden(control.OverrideFixed, control.ModeManual), func(sample *control.Sample) {
				sample.Percent, sample.Command.Percent = 75, 75
			}), "r730xd follows its 11% override again. Its fans run at 75% now.",
		},
		"fixed override while the iDRAC keeps the fans": {
			overridden(control.OverrideFixed, control.ModeAuto), "The iDRAC runs the fans for now.",
		},
		"override to iDRAC auto": {overridden(control.OverrideAuto, control.ModeAuto), "r730xd follows its override to iDRAC auto again."},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, test.want, runningNow("r730xd", test.sample))
		})
	}
}

// TestLimitText covers the control temperature. It isn't a sensor's own
// reading. The hottest CPU follows it when the two differ.
func TestLimitText(t *testing.T) {
	t.Parallel()

	sample := clockAt(100).hot(control.ModeManual)
	sample.Decision.Reason, sample.Decision.Temp, sample.Decision.Limit = control.ReasonControlTemp, 76.54, 75

	const limit = "r730xd's control temperature reached 76.5 °C. Its limit is 75 °C."

	assert.Equal(t, limit, limitText("r730xd", sample, justReached), "no CPU was read")

	sample.Readings.CPUs = []float64{70, 76.52}
	assert.Equal(t, limit, limitText("r730xd", sample, justReached), "the two read the same")

	sample.Readings.CPUs = []float64{70, 72}
	assert.Equal(t, limit+" The hottest CPU is at 72 °C.", limitText("r730xd", sample, justReached))

	assert.Empty(t, limitText("r730xd", clockAt(100).follows(), justReached), "no limit was reached")
}

// TestLeftStuck covers a server gpsu stopped controlling without a handoff. The
// speed kept for a passive server is one gpsu never set. A restart doesn't help
// with an iDRAC the server doesn't use now. The message then gives its address
// and leaves out what the server's new iDRAC does.
func TestLeftStuck(t *testing.T) {
	t.Parallel()

	const (
		problem = "gpsu stopped before it could hand off r730xd to its iDRAC. The iDRAC isn't answering."
		fix     = " Start gpsu again or run \"gpsu handoff\"."
		gone    = "gpsu stopped before it could hand off r730xd to the iDRAC at r730xd.example. The iDRAC isn't " +
			"answering. The fans may still run at a fixed speed. Run \"gpsu handoff\" against it."
	)

	used := &fleet.HandoffError{Err: errSilentBMC, Server: "r730xd", Address: "r730xd.example", Users: []string{"r730xd"}}
	unused := &fleet.HandoffError{Err: errSilentBMC, Server: "r730xd", Address: "r730xd.example", Users: nil}

	check(t, map[string]noticeTest{
		"fans at a speed": {
			said:  leftStuck(used, &serverState{mode: control.ModeManual, percent: 11}),
			title: "r730xd's fans are stuck at 11%", severity: SeverityCritical,
			message: problem + " The fans were last set to 11% and may not speed up if the server heats up." + fix,
		},
		"unknown": {
			said:  leftStuck(used, &serverState{}),
			title: "r730xd's fans may be stuck", severity: SeverityCritical,
			message: problem + " The fans may still run at a fixed speed." + fix,
		},
		"passive": {
			said:  leftStuck(used, &serverState{passive: true, mode: control.ModeManual, percent: 11}),
			title: "r730xd's fans may be stuck", severity: SeverityCritical,
			message: problem + " The fans may still run at a fixed speed." + fix,
		},
		"removed": {
			said:  leftStuck(unused, nil),
			title: "r730xd's fans may be stuck", severity: SeverityCritical, message: gone,
		},
		"moved": {
			said:  leftStuck(unused, &serverState{mode: control.ModeManual, percent: 11}),
			title: "r730xd's fans may be stuck", severity: SeverityCritical, message: gone,
		},
	})
}

// TestHandoffLostNotice covers an iDRAC whose address another one took over. The message
// names both the server and the address.
func TestHandoffLostNotice(t *testing.T) {
	t.Parallel()

	check(t, map[string]noticeTest{
		"lost": {
			said: handoffLost("r730xd", "bmc.example"), title: "r730xd's fans may be stuck", severity: SeverityCritical,
			message: "Another iDRAC took over bmc.example before gpsu could hand off r730xd. The fans may still run at " +
				"a fixed speed. Run \"gpsu handoff\" against the new address of r730xd's iDRAC.",
		},
	})
}

// TestStartedStopped covers gpsu's own start and stop. Each names one server
// or counts several.
func TestStartedStopped(t *testing.T) {
	t.Parallel()

	one, several := []string{"r730xd"}, []string{"r620", "r720", "r730xd"}

	tests := map[string]struct {
		// said is the notice.
		said notice

		// want is its message.
		want string
	}{
		"start without servers": {started(nil, nil), "Fan control isn't running for any server."},
		"start with one":        {started(one, nil), "Fan control is starting for r730xd."},
		"start with both modes": {
			started(several, one), "Fan control is starting for 3 servers. r730xd is in passive mode.",
		},
		"start in passive mode": {started(nil, several), "3 servers are in passive mode."},
		"stop without servers":  {stopped(nil, nil, 0), "Fan control wasn't running for any server."},
		"stop with one":         {stopped(one, nil, 0), "gpsu handed off r730xd to its iDRAC."},
		"stop with several":     {stopped(several, nil, 0), "gpsu handed off 3 servers to their iDRACs."},
		"stop that fails for each": {
			stopped(one, several, 1), "gpsu couldn't hand off r730xd to its iDRAC. 3 servers were in passive mode.",
		},
		"stop that fails for one": {
			stopped(several, one, 1), "gpsu handed off 2 of 3 servers to their iDRACs. r730xd was in passive mode.",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, test.want, test.said.message)
			assert.Equal(t, SeverityInfo, test.said.severity)
		})
	}
}

// TestBackupFailed covers a scheduled backup that failed. Its message says
// why. The error's own text stays in the log.
func TestBackupFailed(t *testing.T) {
	t.Parallel()

	watch, sent := watchOf()

	watch.BackupFailed(fmt.Errorf("backup: write: %w", syscall.ENOSPC), at(100))

	assert.Equal(t, events{{
		id: "", Time: at(100), Server: "", Title: "Scheduled backup failed", Link: "", Severity: SeverityWarning,
		Message: "gpsu couldn't save today's backup. The disk is full. gpsu tries again tomorrow.",
	}}, *sent)
}

// TestTested covers a test notification. It names the local user who sent it.
func TestTested(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "gpsu can send notifications to this target. This test was sent by sam.",
		tested("local:sam").message)
	assert.Equal(t, "gpsu can send notifications to this target.", tested("8f3c1f0e").message)
}

// TestSpan covers lengths of time in their two largest units.
func TestSpan(t *testing.T) {
	t.Parallel()

	for length, want := range map[time.Duration]string{
		400 * time.Millisecond: "0s", 45 * time.Second: "45s", 59900 * time.Millisecond: "1m 0s",
		90 * time.Second: "1m 30s", 2*time.Hour + 5*time.Minute + 9*time.Second: "2h 5m",
	} {
		assert.Equal(t, want, span(length))
	}
}
