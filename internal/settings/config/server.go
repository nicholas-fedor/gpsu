// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/util"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// StoreSettings configure the database of samples and events. Fields left
// empty take their defaults.
type StoreSettings struct {
	// URIVault names the PostgreSQL connection URI's key in Vault. It takes
	// the place of URIFile.
	URIVault *VaultSecret

	// Driver is "sqlite" for a local database file or "postgres" for a remote
	// database. The default is "sqlite".
	Driver string

	// URIFile is a file holding the PostgreSQL connection URI. One example is
	// the uri key of a CloudNativePG application secret.
	URIFile string

	// Path is the SQLite database file. It must be on local block storage.
	// SQLite's write-ahead log does not work on network file systems.
	Path string
}

// Server is one server's settings. gpsu keeps them in its database. Fields
// left out take their defaults. They never hold a password.
type Server struct {
	// Limits override the default hard limits field by field.
	Limits LimitOverrides `json:"limits"`

	// Timeout bounds one attempt of one exchange with the BMC.
	Timeout *time.Duration `json:"timeout,omitempty"`

	// Sensors select the temperatures. When set, it replaces the defaults
	// as a whole.
	Sensors *control.Sensors `json:"sensors,omitempty"`

	// Interval is the time between control ticks.
	Interval *time.Duration `json:"interval,omitempty"`

	// Hysteresis overrides the template's [control.Policy.Hysteresis].
	Hysteresis *float64 `json:"hysteresis,omitempty"`

	// Anticipation ramps the fans ahead of load that recurs at the same time
	// each day. It is off unless set.
	Anticipation AnticipationSettings `json:"anticipation,omitzero"`

	// InletHold makes a new inlet reading last before the inlet offsets read
	// it. It is off unless set.
	InletHold InletHoldSettings `json:"inletHold,omitzero"`

	// PasswordVault names the BMC password's key in Vault. Without it, gpsu
	// keeps the password sealed in its database.
	PasswordVault *VaultSecret `json:"passwordVault,omitempty"`

	// Name identifies the server for its whole life.
	Name string `json:"name"`

	// Host is the BMC's address with an optional port.
	Host string `json:"host"`

	// Username is the BMC user name.
	Username string `json:"username"`

	// Template names the built-in policy the server starts from.
	Template string `json:"template"`

	// Privilege is the session privilege level. It is "user", "operator", or
	// "administrator". The default is "administrator". Fan commands need
	// administrator. A lower level suits only a server in passive mode.
	Privilege string `json:"privilege,omitempty"`

	// PCIeCooling is what the controller does with the iDRAC's cooling
	// response to third-party PCIe cards. It is "enabled" or "disabled". It
	// is empty to leave the iDRAC's setting alone.
	//
	//nolint:tagliatelle // "PCIe" is one word.
	PCIeCooling string `json:"pcieCooling,omitempty"`

	// CipherSuites are the cipher suites to propose. The most preferred comes
	// first.
	CipherSuites []uint8 `json:"cipherSuites,omitempty"`

	// Passive decides and records without sending any fan command.
	Passive bool `json:"passive"`
}

// LimitOverrides override the default hard limits field by field.
type LimitOverrides struct {
	// ReassertEvery overrides [control.Limits.ReassertEvery].
	ReassertEvery *time.Duration `json:"reassertEvery,omitempty"`

	// HandoffHold overrides [control.Limits.HandoffHold].
	HandoffHold *time.Duration `json:"handoffHold,omitempty"`

	// HandoffAfter overrides [control.Limits.HandoffAfter].
	HandoffAfter *time.Duration `json:"handoffAfter,omitempty"`

	// MinPercent overrides [control.Limits.MinPercent].
	MinPercent *float64 `json:"minPercent,omitempty"`

	// MaxPercent overrides [control.Limits.MaxPercent].
	MaxPercent *float64 `json:"maxPercent,omitempty"`

	// MaxFallPerMinute overrides [control.Limits.MaxFallPerMinute].
	MaxFallPerMinute *float64 `json:"maxFallPerMinute,omitempty"`

	// ReturnMargin overrides [control.Limits.ReturnMargin].
	ReturnMargin *float64 `json:"returnMargin,omitempty"`
}

// Default hard limits.
const (
	// defaultReassertEvery resends the current command every minute.
	defaultReassertEvery = time.Minute

	// defaultHandoffHold keeps control with the iDRAC for two minutes after a
	// handoff.
	defaultHandoffHold = 2 * time.Minute

	// defaultHandoffAfter runs the fans at their maximum for a minute before
	// a temperature that keeps rising hands off. The fans reach their speed
	// within a few seconds.
	defaultHandoffAfter = time.Minute

	// defaultMinPercent is the lowest fan speed gpsu sets.
	defaultMinPercent = 10

	// defaultMaxPercent is the highest fan speed gpsu sets.
	defaultMaxPercent = 100

	// defaultMaxFallPerMinute is the most the fan speed falls in a minute.
	defaultMaxFallPerMinute = 30

	// defaultReturnMargin is how many degrees below the handoff temperature
	// control returns.
	defaultReturnMargin = 3
)

// serverName is what a server's name may be. It shows in links. It starts
// with a lowercase letter or a digit. Dots, dashes, and underscores may
// follow. It holds at most 63 characters.
var serverName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

// Serve configuration errors.
var (

	// errServerName reports a server name gpsu cannot use.
	errServerName = errors.New("use lowercase letters, digits, dots, dashes, and underscores")

	// errQueryInPath reports a database path with a "?". The "?" would start
	// the driver's connection parameters.
	errQueryInPath = errors.New("path must not contain \"?\"")

	// errEmptyFile reports a file that holds nothing.
	errEmptyFile = errors.New("file is empty")

	// errOtherDriver reports a store setting that belongs to the driver not
	// selected.
	errOtherDriver = errors.New("set for the other driver")

	// errNoInletSensor reports a policy that requires an inlet sensor the
	// selectors cannot find.
	errNoInletSensor = errors.New("the policy requires an inlet temperature, but no inlet sensor is selected")
)

// DefaultLimits returns the hard limits a server has unless its configuration
// overrides them.
//
// Returns:
//   - control.Limits: the limits.
func DefaultLimits() control.Limits {
	return control.Limits{
		ReassertEvery:    defaultReassertEvery,
		HandoffHold:      defaultHandoffHold,
		HandoffAfter:     defaultHandoffAfter,
		MinPercent:       defaultMinPercent,
		MaxPercent:       defaultMaxPercent,
		MaxFallPerMinute: defaultMaxFallPerMinute,
		ReturnMargin:     defaultReturnMargin,
	}
}

// Resolve applies the defaults to the store settings and validates them. It
// also reads the PostgreSQL URI from its file. A URI in Vault is left for
// gpsu to read when it starts.
//
// Parameters:
//   - readFile: reads the URI file.
//   - secrets: reaches Vault, or nil without Vault.
//
// Returns:
//   - Store: the store settings.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s StoreSettings) Resolve(readFile ReadFile, secrets *vault.Config) (Store, error) {
	resolved := Store{
		Driver: store.Driver(s.Driver), Path: s.Path, URI: "", URIRef: nil,
	}

	var err error

	switch resolved.Driver {
	case "", store.DriverSQLite:
		resolved.Driver = store.DriverSQLite
		resolved.Path, err = sqlitePath(s.Path, s.uri())
	case store.DriverPostgres:
		resolved.URI, resolved.URIRef, err = postgresURI(s.Path, s.uri(), readFile, secrets)
	default:
		err = fmt.Errorf("%s: %w %q, want sqlite or postgres", envStoreDriver, errUnknownValue, s.Driver)
	}

	if err != nil {
		return Store{}, refusal.Newf(ErrInvalidSetting, "%w", err)
	}

	return resolved, nil
}

// Resolve applies the defaults to a server and validates it.
//
// Parameters:
//   - password: resolves the BMC password at each login.
//   - passive: puts the server in passive mode whatever its own setting says.
//
// Returns:
//   - Target: the server to control.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s *Server) Resolve(password lanplus.Credential, passive bool) (Target, error) {
	if !serverName.MatchString(s.Name) {
		return Target{}, refusal.Newf(ErrInvalidSetting, "name: %w: %q", errServerName, s.Name)
	}

	session, err := s.session(password)
	if err != nil {
		return Target{}, err
	}

	policy, err := s.policy()
	if err != nil {
		return Target{}, err
	}

	cfg, err := s.control(policy)
	if err != nil {
		return Target{}, err
	}

	cfg.Passive = cfg.Passive || passive

	if session.Privilege < ipmi.PrivilegeAdministrator && !cfg.Passive {
		return Target{}, refusal.Newf(ErrInvalidSetting, "privilege: %w", errPassivePrivilege)
	}

	return Target{Session: session, Control: cfg}, nil
}

// Apply overrides limits with every field that is set.
//
// Parameters:
//   - limits: the limits to override.
//
// Returns:
//   - control.Limits: the overridden limits.
func (o LimitOverrides) Apply(limits control.Limits) control.Limits {
	for _, duration := range []struct {
		override *time.Duration
		target   *time.Duration
	}{
		{override: o.ReassertEvery, target: &limits.ReassertEvery},
		{override: o.HandoffHold, target: &limits.HandoffHold},
		{override: o.HandoffAfter, target: &limits.HandoffAfter},
	} {
		if duration.override != nil {
			*duration.target = *duration.override
		}
	}

	for _, value := range []struct {
		override *float64
		target   *float64
	}{
		{override: o.MinPercent, target: &limits.MinPercent},
		{override: o.MaxPercent, target: &limits.MaxPercent},
		{override: o.MaxFallPerMinute, target: &limits.MaxFallPerMinute},
		{override: o.ReturnMargin, target: &limits.ReturnMargin},
	} {
		if value.override != nil {
			*value.target = *value.override
		}
	}

	return limits
}

// control resolves the controller configuration around a policy.
//
// Parameters:
//   - policy: the server's policy.
//
// Returns:
//   - control.Config: the controller configuration.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s *Server) control(policy control.Policy) (control.Config, error) {
	sensors := control.DefaultSensors()
	if s.Sensors != nil {
		sensors = *s.Sensors
	}

	if policy.RequireInlet && sensors.Inlet.IsZero() {
		return control.Config{}, refusal.Newf(ErrInvalidSetting, "sensors: %w", errNoInletSensor)
	}

	interval := DefaultInterval
	if s.Interval != nil {
		interval = *s.Interval
	}

	cfg := control.Config{
		Name: s.Name, Sensors: sensors, Policy: policy, Limits: s.Limits.Apply(DefaultLimits()),
		Interval: interval, Passive: s.Passive, PCIeCooling: control.PCIeCooling(s.PCIeCooling),
		Anticipation: s.Anticipation.resolve(), InletHold: s.InletHold.resolve(),
	}

	err := errors.Join(cfg.Sensors.Validate(), cfg.Limits.Validate(), cfg.PCIeCooling.Validate(),
		cfg.Anticipation.Validate(), cfg.InletHold.Validate())
	if err == nil && cfg.Interval <= 0 {
		err = fmt.Errorf("interval: %w: %s", util.ErrNotPositiveDuration, cfg.Interval)
	}

	if err != nil {
		return control.Config{}, refusal.Newf(ErrInvalidSetting, "%w", err)
	}

	return cfg, nil
}

// exchange resolves how the server's exchanges run.
//
// Returns:
//   - []uint8: the cipher suites to propose.
//   - [time.Duration]: the timeout of one exchange.
//   - error: [ErrInvalidSetting] for an unsupported suite or a timeout that
//     is not positive.
func (s *Server) exchange() ([]uint8, time.Duration, error) {
	suites := s.CipherSuites
	if suites == nil {
		suites = slices.Clone(defaultSuites)
	}

	for _, suite := range suites {
		if !slices.Contains(supportedSuites, suite) {
			return nil, 0, refusal.Newf(ErrInvalidSetting, "cipherSuites: %w: %d", errUnsupportedSuite, suite)
		}
	}

	timeout := DefaultTimeout
	if s.Timeout != nil {
		timeout = *s.Timeout
	}

	if timeout <= 0 {
		return nil, 0, refusal.Newf(ErrInvalidSetting, "timeout: %w: %s", util.ErrNotPositiveDuration, timeout)
	}

	return suites, timeout, nil
}

// policy resolves the server's template with its hysteresis.
//
// Returns:
//   - control.Policy: the policy.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s *Server) policy() (control.Policy, error) {
	if s.Template == "" {
		return control.Policy{}, refusal.Newf(ErrInvalidSetting, "template: %w", errMissing)
	}

	policy, err := control.Template(s.Template)
	if err != nil {
		return control.Policy{}, refusal.Newf(ErrInvalidSetting, "template: %w", err)
	}

	if s.Hysteresis != nil {
		policy.Hysteresis = *s.Hysteresis
	}

	err = policy.Validate()
	if err != nil {
		return control.Policy{}, refusal.Newf(ErrInvalidSetting, "policy: %w", err)
	}

	return policy, nil
}

// session resolves how to log in to the server's BMC.
//
// Parameters:
//   - password: resolves the BMC password at each login.
//
// Returns:
//   - lanplus.Config: the session configuration.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s *Server) session(password lanplus.Credential) (lanplus.Config, error) {
	suites, timeout, err := s.exchange()
	if err != nil {
		return lanplus.Config{}, err
	}

	for _, required := range []struct {
		key   string
		value string
	}{
		{key: "host", value: s.Host},
		{key: "username", value: s.Username},
	} {
		if required.value == "" {
			return lanplus.Config{}, refusal.Newf(ErrInvalidSetting, "%s: %w", required.key, errMissing)
		}
	}

	if s.PasswordVault != nil {
		err = s.PasswordVault.Ref().Validate()
		if err != nil {
			return lanplus.Config{}, refusal.Newf(ErrInvalidSetting, "passwordVault: %w", err)
		}
	}

	privilege, err := sessionPrivilege(s.Privilege)
	if err != nil {
		return lanplus.Config{}, err
	}

	return lanplus.Config{
		Address: s.Host, Username: s.Username, Password: password, BMCKey: "", CipherSuites: suites,
		Timeout: timeout, Retries: 0, Privilege: privilege,
	}, nil
}

// postgresURI finds the PostgreSQL connection URI. It reads the URI from its
// file or names its key in Vault.
//
// Parameters:
//   - path: the SQLite path. It must not be set.
//   - uri: where the URI comes from.
//   - readFile: reads the file.
//   - secrets: reaches Vault, or nil without Vault.
//
// Returns:
//   - secret.Secret: the URI, or "" when it is in Vault.
//   - *vault.Ref: the URI's key in Vault, or nil for a file.
//   - error: a problem with the settings or the file.
func postgresURI(path string, uri secretRef, readFile ReadFile, secrets *vault.Config) (
	secret.Secret, *vault.Ref, error,
) {
	if path != "" {
		return "", nil, fmt.Errorf("%s: %w", envStorePath, errOtherDriver)
	}

	resolved, err := uri.read(readFile, secrets)
	if err != nil {
		return "", nil, err
	}

	return resolved.value, resolved.ref, nil
}

// sqlitePath resolves the SQLite database file.
//
// Parameters:
//   - path: the file, or "" for the default.
//   - uri: the PostgreSQL URI. It must not be set.
//
// Returns:
//   - string: the file.
//   - error: a path with a "?", or a URI.
func sqlitePath(path string, uri secretRef) (string, error) {
	switch {
	case uri.set():
		return "", fmt.Errorf("%s or %s: %w", envStoreURIFile, envStoreURIVault, errOtherDriver)
	case path == "":
		return DefaultStorePath, nil
	case strings.ContainsRune(path, '?'):
		return "", fmt.Errorf("%s: %w: %q", envStorePath, errQueryInPath, path)
	default:
		return path, nil
	}
}

// uri names where the PostgreSQL connection URI comes from.
//
// Returns:
//   - secretRef: the URI's file or key in Vault.
func (s StoreSettings) uri() secretRef {
	return newSecretRef("GPSU_STORE_URI", s.URIFile, s.URIVault)
}
