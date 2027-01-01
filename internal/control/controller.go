// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/dell"
	"github.com/nicholas-fedor/gpsu/internal/forecast"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/dcmi"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// Session carries a controller's requests to one BMC and closes when the
// controller stops. A reconnecting lanplus client implements it.
type Session interface {
	ipmi.Sender

	// Close ends the session.
	//
	// Parameters:
	//   - ctx: cancellation for the Close Session request.
	//
	// Returns:
	//   - error: a failure to close.
	Close(ctx context.Context) error
}

// Logger records what a controller does. Messages are static. The args are
// key-value pairs.
type Logger interface {
	// Debug records detail useful when diagnosing a problem.
	//
	// Parameters:
	//   - ctx: the request scope.
	//   - msg: the static message.
	//   - args: key-value pairs.
	Debug(ctx context.Context, msg string, args ...any)

	// Info records a change worth knowing about such as a mode change.
	//
	// Parameters:
	//   - ctx: the request scope.
	//   - msg: the static message.
	//   - args: key-value pairs.
	Info(ctx context.Context, msg string, args ...any)

	// Warn records a failure the controller recovers from.
	//
	// Parameters:
	//   - ctx: the request scope.
	//   - msg: the static message.
	//   - args: key-value pairs.
	Warn(ctx context.Context, msg string, args ...any)
}

// Recorder receives every tick's sample for uses such as metrics.
type Recorder interface {
	// Record takes one sample. It must not keep the pointer.
	//
	// Parameters:
	//   - server: the server's name.
	//   - sample: the tick's sample.
	Record(server string, sample *Sample)
}

// Config is one server's controller configuration.
type Config struct {
	// Name identifies the server in logs and metrics.
	Name string

	// PCIeCooling is what the controller does with the iDRAC's cooling
	// response to third-party PCIe cards.
	PCIeCooling PCIeCooling

	// Sensors select the temperatures the policy reads.
	Sensors Sensors

	// InletHold keeps the inlet the inlet offsets read until a new reading
	// lasts.
	InletHold InletHold

	// Anticipation ramps the fans shortly before load a forecast expects.
	Anticipation Anticipation

	// Policy decides the fan speed.
	Policy Policy

	// Limits are the hard limits.
	Limits Limits

	// Interval is the time between ticks.
	Interval time.Duration

	// Passive decides and records without sending any fan command.
	Passive bool
}

// Sample is what one tick saw and did.
type Sample struct {
	// Time is when the tick ran.
	Time time.Time

	// ReadErr is the read failure, or nil.
	ReadErr error

	// SendErr is the failure to send the command, or nil.
	SendErr error

	// Power is the DCMI power reading, or nil.
	Power *dcmi.PowerReading

	// Override is the override applied, or nil.
	Override *Override

	// Expired is the override that ran out since the last tick that read the
	// sensors, or nil. One cleared before it ran out isn't kept here.
	Expired *Override

	// Trial is the policy's speed with every running trial applied, or nil
	// when no trial runs or the policy handed off.
	Trial *float64

	// Ramp is how many points anticipation added to the policy's speed. It is
	// nil when anticipation doesn't run or the policy handed off.
	Ramp *float64

	// Expected is how many points anticipation would add for expected load,
	// whether it added them or not. It is zero outside expected load and nil
	// when anticipation doesn't run or the policy handed off.
	Expected *float64

	// Mode is the mode in effect after the tick. In passive mode, it is the
	// mode gpsu would have set.
	Mode Mode

	// Command is the governor's command.
	Command Command

	// Fans are the fan speeds that read.
	Fans []Fan

	// Temperatures are the selected temperatures that read.
	Temperatures []Temperature

	// Misses are the selected temperatures whose first read gave no value.
	Misses []Miss

	// Readings are the temperatures.
	Readings Readings

	// Decision is the decision gpsu acted on. It is about the same temperature
	// as the command.
	Decision Decision

	// ReadDuration is how long reading the sensors took.
	ReadDuration time.Duration

	// Sent reports that the command reached the BMC.
	Sent bool

	// Passive reports a tick that sent nothing by design.
	Passive bool

	// Unsettled reports that a failed command may have changed the fans. Mode
	// and Percent are then the last ones the iDRAC confirmed. It lasts until a
	// command reaches the iDRAC.
	Unsettled bool

	// Percent is the manual speed in effect after the tick. It is zero unless
	// Mode is [ModeManual].
	Percent uint8
}

// Controller runs one server's control loop.
type Controller struct {
	// session carries requests to the BMC.
	session Session

	// log records what the controller does.
	log Logger

	// recorder receives every sample.
	recorder Recorder

	// released is the failure to hand fan control back on stop, or nil.
	released error

	// governor applies the hard limits.
	governor *Governor

	// sensors are the discovered sensors, or nil until discovery succeeds.
	sensors *discovery

	// power reads the system power.
	power powerMeter

	// override is the active override, or nil.
	override atomic.Pointer[Override]

	// curve is the curve set in place of the template curve, or nil for none.
	curve atomic.Pointer[curve.Curve]

	// expected is the load a forecast expects, or nil before one arrives.
	expected atomic.Pointer[forecast.Forecast]

	// pcie is the PCIe cooling response as last read or set, or nil.
	pcie atomic.Pointer[bool]

	// trials keep the hysteresis and the trials' state between ticks.
	trials trials

	// gap keeps the last speed through a short gap in CPU readings.
	gap cpuGap

	// cfg is the configuration.
	cfg Config

	// pcieDone reports that the PCIe cooling response was read and is as
	// configured.
	pcieDone bool

	// pcieWarned reports that a failure to set it was logged.
	pcieWarned bool

	// unread reports that the last tick failed to read the sensors.
	unread bool

	// sentSpeed reports that a fan speed was sent since the iDRAC last took the
	// fans. The iDRAC may not have confirmed it. One that rejected the command
	// doesn't count.
	sentSpeed bool

	// speedGUID is the GUID of the iDRAC that speed was sent to.
	speedGUID ipmi.GUID

	// lostGUID is the GUID of an iDRAC that had such a speed when another one answered.
	// It is zeros for none.
	lostGUID ipmi.GUID

	// commanded is the GUID of the iDRAC that answered the last fan command.
	commanded ipmi.GUID
}

// recipient passes one fan command's requests on. It notes which iDRAC each one went to.
// Other requests on the session can reach another iDRAC right after it.
type recipient struct {
	ipmi.Sender

	// guid is the GUID of the iDRAC the last request went to.
	guid ipmi.GUID

	// answered reports that the iDRAC answered that request.
	answered bool
}

// Log keys.
const (
	keyServer  = "server"
	keyMode    = "mode"
	keyPercent = "percent"
	keyReason  = "reason"
	keyControl = "control_temp"
	keyError   = "error"
	keyPassive = "passive"
	keyActor   = "actor"
	keyTemps   = "temps"
	keyFans    = "fans"
	keyWatts   = "watts"
	keyPolicy  = "policy_percent"
	keySend    = "send"
	keySent    = "sent"
	keyRead    = "read_ms"
	keyHandoff = "handoff"
	keySensor  = "sensor"
	keyNumber  = "number"
	keyScan    = "scanning"
	keyUnavail = "unavailable"
)

// Time limits.
const (
	// releaseTimeout bounds a handoff and closing the session after it.
	releaseTimeout = 10 * time.Second

	// overdueTimeout bounds a read while the last handoff failed. That includes
	// finding the sensors. A request it cuts off takes up to another second,
	// because the session then closes. The next try of the handoff therefore
	// starts within about 9 s.
	// An R730xd's iDRAC needs about 5 s at most unless another client reads its
	// sensor list at the same time.
	overdueTimeout = 8 * time.Second
)

// Controller errors.
var (
	// ErrConfig reports a controller configuration that cannot run.
	ErrConfig = errors.New("control: invalid configuration")

	// ErrCurve reports a curve the policy cannot run.
	ErrCurve = errors.New("control: invalid curve")
)

// New returns a controller for one server.
//
// Parameters:
//   - cfg: the server's configuration. The controller keeps a copy.
//   - session: the session to the server's BMC.
//   - log: records what the controller does.
//   - recorder: receives every sample.
//
// Returns:
//   - *Controller: the controller.
//   - error: [ErrConfig] for an invalid configuration.
func New(cfg *Config, session Session, log Logger, recorder Recorder) (*Controller, error) {
	err := cfg.Validate()
	if err != nil {
		return nil, err
	}

	return &Controller{
		pcieDone: false, pcieWarned: false, unread: false, sentSpeed: false,
		speedGUID: ipmi.GUID{}, lostGUID: ipmi.GUID{}, commanded: ipmi.GUID{},
		pcie:     atomic.Pointer[bool]{},
		override: atomic.Pointer[Override]{},
		curve:    atomic.Pointer[curve.Curve]{},
		expected: atomic.Pointer[forecast.Forecast]{},
		session:  session,
		log:      log,
		recorder: recorder,
		governor: NewGovernor(cfg.Limits, cfg.Policy.HandoffControlTemp),
		trials:   trials{},
		gap:      cpuGap{},
		sensors:  nil,
		power:    powerMeter{askAt: time.Time{}, wait: 0},
		released: nil,
		cfg:      *cfg,
	}, nil
}

// Validate checks a controller configuration. Each part must be usable. A
// policy that requires an inlet reading needs an inlet sensor.
//
// Returns:
//   - error: [ErrConfig] naming the server and each part's first problem.
func (c *Config) Validate() error {
	var interval, inlet error

	if c.Interval <= 0 {
		interval = refusal.Newf(ErrConfig, "the reading interval must be longer than zero")
	}

	if c.Policy.RequireInlet && c.Sensors.Inlet.IsZero() {
		inlet = refusal.Newf(ErrConfig, "this template needs an inlet sensor. Pick one")
	}

	err := errors.Join(c.Policy.Validate(), interval, c.Limits.Validate(), c.Sensors.Validate(), inlet,
		c.PCIeCooling.Validate(), c.Anticipation.Validate(), c.InletHold.Validate())
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrConfig, c.Name, err)
	}

	return nil
}

// InEffect reports whether the fans are surely under the tick's command. No
// command is in effect while the tick is [Sample.Unsettled]. In passive mode
// it says so of the command gpsu would have sent.
//
// Returns:
//   - bool: true when the iDRAC confirmed the command's mode and speed.
func (s *Sample) InEffect() bool {
	return s.Mode == s.Command.Mode && s.Percent == s.Command.Percent && !s.Unsettled
}

// ManualPercent returns the fan speed gpsu last set while it controls the
// fans. A failed command leaves it unchanged. In passive mode it is the speed
// gpsu would have set.
//
// Returns:
//   - uint8: the speed in percent.
//   - bool: false when gpsu doesn't control the fans.
func (s *Sample) ManualPercent() (uint8, bool) {
	return s.Percent, s.Mode == ModeManual
}

// Commanded returns the managed system GUID of the iDRAC that answered the last fan
// command. One that rejected the command counts. Call it from the recorder, after
// [Controller.Release], or once Run has returned.
//
// Returns:
//   - ipmi.GUID: the GUID as the iDRAC sent it. It is zeros when none answered and
//     before any command.
func (c *Controller) Commanded() ipmi.GUID {
	return c.commanded
}

// Curve returns the curve the controller runs.
//
// Returns:
//   - curve.Curve: a copy of the curve set or of the template curve.
func (c *Controller) Curve() curve.Curve {
	if active := c.curve.Load(); active != nil {
		return slices.Clone(*active)
	}

	return slices.Clone(c.cfg.Policy.Curve)
}

// Override returns the active override.
//
// Returns:
//   - *Override: a copy of the override, or nil for none.
func (c *Controller) Override() *Override {
	override := c.override.Load()
	if override == nil {
		return nil
	}

	copied := *override

	return &copied
}

// Release hands the fans to the iDRAC and closes the session. It waits at most
// 10 seconds for the iDRAC to take them. [Controller.Run] does so itself when it
// stops. Never call Release while a controller in active mode runs. One in
// passive mode opens a new session for its next request.
//
// Parameters:
//   - ctx: cancellation. The session closes even after it ends.
//
// Returns:
//   - error: the failure. The fans then stay as they were.
func (c *Controller) Release(ctx context.Context) error {
	closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer cancel()
	defer c.closeSession(closeCtx)

	releaseCtx, cancelRelease := context.WithTimeout(ctx, releaseTimeout)
	defer cancelRelease()

	return c.send(releaseCtx, Command{Reason: "", Mode: ModeAuto, Percent: 0, Send: true})
}

// ReleaseErr returns the failure to hand fan control back when the controller
// stopped. Read it once Run has returned. The iDRAC may have had the fans
// already. [Controller.SentSpeed] tells whether this controller set them since.
//
// Returns:
//   - error: the failure, or nil when the iDRAC took the fans. It is always nil in
//     passive mode.
func (c *Controller) ReleaseErr() error {
	return c.released
}

// Run ticks until ctx ends. It then gives fan control back to the iDRAC and
// closes the session. A panic during a tick also gives control back before the
// panic continues.
//
// Parameters:
//   - ctx: cancellation for the loop.
func (c *Controller) Run(ctx context.Context) {
	defer func() {
		recovered := recover()

		c.stop(ctx)

		if recovered != nil {
			panic(recovered)
		}
	}()

	ticker := time.NewTicker(c.cfg.Interval)
	defer ticker.Stop()

	for {
		c.Tick(ctx)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// SentSpeed reports whether the controller sent a fan speed since the iDRAC last
// took the fans from it. The iDRAC may not have confirmed the speed. Read it once
// Run has returned.
//
// Returns:
//   - ipmi.GUID: the GUID of the iDRAC the last speed was sent to.
//   - bool: false for a controller that never took the fans. That includes one
//     whose iDRAC rejected every try.
func (c *Controller) SentSpeed() (ipmi.GUID, bool) {
	return c.speedGUID, c.sentSpeed
}

// SetCurve replaces the curve. The new curve takes effect at the next tick.
// The hard limits still govern every speed it gives.
//
// Parameters:
//   - replacement: the curve, or nil for the template curve.
//
// Returns:
//   - error: [ErrCurve] for a curve the policy cannot run.
func (c *Controller) SetCurve(replacement curve.Curve) error {
	if replacement == nil {
		c.curve.Store(nil)

		return nil
	}

	policy := c.cfg.Policy

	policy.Curve = slices.Clone(replacement)

	err := policy.Validate()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCurve, err)
	}

	c.curve.Store(&policy.Curve)

	return nil
}

// SetForecast replaces the load the controller expects. Anticipation ramps
// for it from the next tick.
//
// Parameters:
//   - expected: the forecast, or nil for none.
func (c *Controller) SetForecast(expected *forecast.Forecast) {
	c.expected.Store(expected)
}

// SetOverride replaces the override. The new override takes effect at the
// next tick.
//
// Parameters:
//   - override: the override, or nil to clear it.
//
// Returns:
//   - error: [ErrOverride] for an override that cannot be applied.
func (c *Controller) SetOverride(override *Override) error {
	if override == nil {
		c.override.Store(nil)

		return nil
	}

	err := override.Validate()
	if err != nil {
		return err
	}

	copied := *override
	c.override.Store(&copied)

	return nil
}

// SpeedLost reports whether another iDRAC answered at the address while an earlier one
// still had a speed from this controller. The controller can't hand that one off
// anymore. It says so once. Call it from the recorder or once Run has returned.
//
// Returns:
//   - ipmi.GUID: the GUID of the earlier iDRAC.
//   - bool: true at the first call after it happened.
func (c *Controller) SpeedLost() (ipmi.GUID, bool) {
	lost := c.lostGUID

	c.lostGUID = ipmi.GUID{}

	return lost, lost != ipmi.GUID{}
}

// Tick runs one control step. It reads the sensors and decides a speed. It
// then governs the command and sends it.
//
// When ctx ends during the read, the tick stops there without sending or
// recording anything. The controller is stopping. The failed read is not a
// reason to hand off.
//
// Parameters:
//   - ctx: cancellation and deadline.
//
// Returns:
//   - Sample: what the tick saw and did.
func (c *Controller) Tick(ctx context.Context) Sample {
	sample := Sample{
		Time: time.Now(), ReadErr: nil, SendErr: nil, Power: nil, ReadDuration: 0, Fans: nil, Temperatures: nil,
		Misses:   nil,
		Readings: Readings{}, Decision: Decision{}, Command: Command{}, Mode: ModeUnknown, Override: nil, Trial: nil,
		Ramp: nil, Expected: nil, Expired: nil,
		Sent: false, Passive: c.cfg.Passive, Unsettled: false, Percent: 0,
	}

	sample.ReadErr = c.read(ctx, &sample)
	sample.ReadDuration = time.Since(sample.Time)
	c.logMisses(ctx, sample.Misses)

	if ctx.Err() != nil {
		return sample
	}

	c.logUnread(ctx, sample.ReadErr)

	if sample.ReadErr != nil {
		sample.Command = c.governor.ReadFailed(sample.Time)
	} else {
		policy := c.policy()

		decision, holds := c.gap.apply(&policy, sample.Readings, sample.Time, policy.Decide(sample.Readings))
		if holds {
			c.log.Info(ctx, "CPU readings missing. The last fan speed holds", keyServer, c.cfg.Name)
		}

		c.trials.apply(&c.cfg, &policy, c.expected.Load(), &sample, decision)

		sample.Override, sample.Expired = c.activeOverride(ctx, sample.Time)
		if sample.Override != nil {
			sample.Decision = sample.Override.apply(sample.Decision)
		}

		sample.Command = c.governor.Govern(sample.Decision, sample.Time)
		sample.Decision = sample.Decision.about(sample.Command.Reason)
	}

	c.act(ctx, &sample)

	// The fans come first, because an iDRAC that ignores these requests takes
	// several seconds over each. One that ignored the fan command gets its next
	// try sooner without them.
	if sample.ReadErr == nil && (sample.SendErr == nil || dell.Rejected(sample.SendErr)) {
		c.syncPCIeCooling(ctx)
	}

	sample.Mode, sample.Percent = c.governor.Mode(), c.governor.Percent()
	sample.Unsettled = c.governor.Unsettled()
	c.recorder.Record(c.cfg.Name, &sample)
	c.debugTick(ctx, &sample)

	return sample
}

// act sends a due command. In passive mode it only records it.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sample: the sample whose command to send.
func (c *Controller) act(ctx context.Context, sample *Sample) {
	command := sample.Command
	if !command.Send {
		return
	}

	changed := command.Mode != c.governor.Mode()

	if !c.cfg.Passive {
		sample.SendErr = c.send(ctx, command)
	}

	if sample.SendErr != nil {
		c.governor.Failed(command)
		c.log.Warn(ctx, "Fan command failed",
			keyServer, c.cfg.Name, keyMode, string(command.Mode), keyError, sample.SendErr)

		return
	}

	c.governor.Sent(command, sample.Time)

	sample.Sent = !c.cfg.Passive

	if changed {
		c.log.Info(ctx, "Fan control changed", keyServer, c.cfg.Name, keyMode, string(command.Mode),
			keyPercent, command.Percent, keyReason, string(command.Reason), keyControl, sample.Decision.ControlTemp,
			keyPassive, c.cfg.Passive)
	}
}

// activeOverride returns the override in effect. It clears one that has
// expired.
//
// Parameters:
//   - ctx: for logging.
//   - now: the tick's time.
//
// Returns:
//   - active: the override, or nil for none.
//   - expired: the override this call cleared, or nil for none.
//
//nolint:nonamedreturns // Same-type returns need names.
func (c *Controller) activeOverride(ctx context.Context, now time.Time) (active, expired *Override) {
	override := c.override.Load()
	if override == nil {
		return nil, nil
	}

	if now.Before(override.Expires) {
		return override, nil
	}

	if !c.override.CompareAndSwap(override, nil) {
		return nil, nil
	}

	c.log.Info(ctx, "Override expired", keyServer, c.cfg.Name, keyActor, override.Actor)

	return nil, override
}

// checkReplaced notes which iDRAC a request of a fan command went to. It forgets the last
// speed sent when another iDRAC got that one.
//
// Parameters:
//   - link: carried the request.
func (c *Controller) checkReplaced(link *recipient) {
	if link.answered {
		c.commanded = link.guid
	}

	// A different GUID comes from a login after the last speed, even without an answer.
	if c.speedGUID.Differs(link.guid) {
		c.sentSpeed, c.lostGUID, c.speedGUID = false, c.speedGUID, ipmi.GUID{}
	}
}

// closeSession closes the session with the BMC. A failure is logged.
//
// Parameters:
//   - ctx: cancellation and deadline.
func (c *Controller) closeSession(ctx context.Context) {
	err := c.session.Close(ctx)
	if err != nil {
		c.log.Warn(ctx, "Closing the session failed", keyServer, c.cfg.Name, keyError, err)
	}
}

// debugTick records what a tick read and decided. The record helps diagnose
// the control loop. Each reading is keyed by its sensor's name and number.
// Sensors can share a name. It holds no secret. The governed percent beside
// the policy's shows where a hard limit clamped the speed.
//
// Parameters:
//   - ctx: the request scope.
//   - sample: the tick's sample.
func (c *Controller) debugTick(ctx context.Context, sample *Sample) {
	temps := make(map[string]float64, len(sample.Temperatures))
	for _, temperature := range sample.Temperatures {
		temps[sensorKey(temperature.Name, temperature.Number)] = temperature.Celsius
	}

	fans := make(map[string]float64, len(sample.Fans))
	for _, fan := range sample.Fans {
		fans[sensorKey(fan.Name, fan.Number)] = fan.RPM
	}

	args := []any{
		keyServer, c.cfg.Name, keyTemps, temps, keyFans, fans,
		keyControl, sample.Decision.ControlTemp, keyPolicy, sample.Decision.Percent,
		keyHandoff, sample.Decision.Handoff, keyPercent, sample.Command.Percent, keyMode, string(sample.Command.Mode),
		keyReason, string(sample.Command.Reason), keySend, sample.Command.Send, keySent, sample.Sent,
		keyPassive, sample.Passive, keyRead, sample.ReadDuration.Milliseconds(),
	}

	if sample.Power != nil {
		args = append(args, keyWatts, sample.Power.Current)
	}

	if sample.ReadErr != nil {
		args = append(args, keyError, sample.ReadErr)
	}

	c.log.Debug(ctx, "Tick", args...)
}

// logMisses records each temperature whose first read gave no value. One
// that read again is recorded as information. One still missing is a
// warning. The BMC's status bits say why it gave no value.
//
// Parameters:
//   - ctx: the tick's context. Its values are kept.
//   - misses: the misses.
func (c *Controller) logMisses(ctx context.Context, misses []Miss) {
	for _, miss := range misses {
		args := []any{
			keyServer, c.cfg.Name, keySensor, miss.Name, keyNumber, miss.Number, keyScan, miss.Scanning,
			keyUnavail, miss.Unavailable,
		}

		if miss.Recovered {
			c.log.Info(ctx, "Temperature read again after a miss", args...)
		} else {
			c.log.Warn(ctx, "Temperature reading unavailable", args...)
		}
	}
}

// logUnread records a read that failed. It records only the first of several
// in a row.
//
// Parameters:
//   - ctx: the tick's context. Its values are kept.
//   - err: the read failure, or nil.
func (c *Controller) logUnread(ctx context.Context, err error) {
	if err != nil && !c.unread {
		c.log.Warn(ctx, "Reading the sensors failed", keyServer, c.cfg.Name, keyError, err)
	}

	c.unread = err != nil
}

// policy returns the policy with the curve the controller runs.
//
// Returns:
//   - Policy: the policy.
func (c *Controller) policy() Policy {
	policy := c.cfg.Policy
	if active := c.curve.Load(); active != nil {
		policy.Curve = *active
	}

	return policy
}

// read discovers the sensors when needed and reads them and the power into the
// sample. After a failure, the next tick discovers the sensors again. A read
// takes at most 9 s while the last handoff hasn't worked, so the next try isn't
// held up.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - sample: the sample to fill.
//
// Returns:
//   - error: a discovery or read failure.
func (c *Controller) read(ctx context.Context, sample *Sample) error {
	if c.governor.Unsettled() {
		limited, cancel := context.WithTimeout(ctx, overdueTimeout)
		defer cancel()

		ctx = limited
	}

	if c.sensors == nil {
		sensors, err := discover(ctx, c.session, c.cfg.Sensors)
		if err != nil {
			return err
		}

		c.sensors = sensors
	}

	err := c.sensors.read(ctx, c.session, sample)
	if err != nil {
		c.sensors = nil

		return err
	}

	sample.Power = c.power.read(ctx, c.session)

	return nil
}

// send gives fan control to the iDRAC or takes it and sets the speed.
// Taking control is sent with every speed. That way a BMC that reset is taken
// over again.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - command: the command.
//
// Returns:
//   - error: a send or completion code error.
func (c *Controller) send(ctx context.Context, command Command) error {
	link := &recipient{Sender: c.session, guid: ipmi.GUID{}, answered: false}

	c.commanded = ipmi.GUID{}

	if command.Mode == ModeAuto {
		err := dell.SetAuto(ctx, link)

		c.checkReplaced(link)

		if err != nil {
			return fmt.Errorf("set auto mode: %w", err)
		}

		c.sentSpeed, c.speedGUID = false, ipmi.GUID{}

		return nil
	}

	err := dell.SetManual(ctx, link)

	c.tookFans(link, err)

	if err != nil {
		return fmt.Errorf("set manual mode: %w", err)
	}

	err = dell.SetSpeed(ctx, link, command.Percent)

	c.tookFans(link, err)

	if err != nil {
		return fmt.Errorf("set fan speed: %w", err)
	}

	return nil
}

// stop gives fan control back to the iDRAC unless in passive mode. It then
// closes the session. A failure is no warning when the controller's last command
// already gave the iDRAC the fans.
//
// Parameters:
//   - ctx: the loop's context. It has usually ended. Its values are kept.
func (c *Controller) stop(ctx context.Context) {
	ctx = context.WithoutCancel(ctx)

	if c.cfg.Passive {
		closeCtx, cancel := context.WithTimeout(ctx, releaseTimeout)
		defer cancel()

		c.closeSession(closeCtx)

		return
	}

	c.released = c.Release(ctx)

	switch {
	case c.released == nil:
		c.log.Info(ctx, "Fan control handed back on stop", keyServer, c.cfg.Name)
	case c.governor.Mode() == ModeAuto && !c.governor.Unsettled():
		c.log.Info(ctx, "The iDRAC already had the fans on stop", keyServer, c.cfg.Name, keyError, c.released)
	default:
		c.log.Warn(ctx, "Handing fan control back on stop failed", keyServer, c.cfg.Name, keyError, c.released)
	}
}

// tookFans notes that an iDRAC may have the controller's speed after a request that takes
// the fans or sets their speed. One that rejects the request stays as it was. A failed
// login leaves the earlier speed where it was.
//
// Parameters:
//   - link: carried the request.
//   - err: the request's error, or nil.
func (c *Controller) tookFans(link *recipient, err error) {
	c.checkReplaced(link)

	if !dell.Rejected(err) {
		c.sentSpeed, c.speedGUID = true, link.guid.Or(c.speedGUID)
	}
}

// Send passes a request on and notes which iDRAC it went to.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - req: the request.
//
// Returns:
//   - ipmi.Response: the response for any completion code.
//   - error: a failed login or exchange.
func (r *recipient) Send(ctx context.Context, req ipmi.Request) (ipmi.Response, error) {
	resp, err := r.Sender.Send(ctx, req)

	r.guid, r.answered = resp.GUID, err == nil

	return resp, err //nolint:wrapcheck // The session's own error reaches the caller.
}

// sensorKey names a sensor by its name and number such as "Temp #14".
//
// Parameters:
//   - name: the sensor's name.
//   - number: the sensor's number.
//
// Returns:
//   - string: the key.
func sensorKey(name string, number uint8) string {
	return name + " #" + strconv.Itoa(int(number))
}
