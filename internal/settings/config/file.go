// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// File is the configuration file of the serve command.
type File struct {
	// Metrics configures the metrics and health listener.
	Metrics Metrics `json:"metrics" yaml:"metrics"`

	// Store configures the database of samples and events.
	Store StoreSettings `json:"store" yaml:"store"`

	// API configures the API and sign-in. Without it, gpsu serves no API.
	API *APISettings `json:"api,omitempty" yaml:"api,omitempty"`

	// Backups configures the backups.
	Backups BackupSettings `json:"backups" yaml:"backups"`

	// Overrides configures the overrides users set.
	Overrides OverrideSettings `json:"overrides" yaml:"overrides"`

	// Learning configures how learning proposes curves.
	Learning LearningSettings `json:"learning" yaml:"learning"`

	// Profiling serves Go's profiler, pprof. It stays off unless set.
	Profiling Profiling `json:"profiling" yaml:"profiling"`

	// Servers are the servers to control.
	Servers []Server `json:"servers" yaml:"servers"`
}

// Metrics configures the metrics and health listener.
type Metrics struct {
	// Listen is the address to listen on, such as ":9465".
	Listen string `json:"listen" yaml:"listen"`
}

// StoreSettings configure the database of samples and events. Fields left out
// take their defaults.
type StoreSettings struct {
	// RawRetention is how long every tick's sample is kept.
	RawRetention *time.Duration `json:"rawRetention,omitempty" yaml:"rawRetention,omitempty"`

	// RollupRetention is how long the five-minute summaries are kept.
	RollupRetention *time.Duration `json:"rollupRetention,omitempty" yaml:"rollupRetention,omitempty"`

	// Driver is "sqlite" for a local database file, or "postgres" for a remote
	// database. The default is "sqlite".
	Driver string `json:"driver,omitempty" yaml:"driver,omitempty"`

	// Path is the SQLite database file. It must be on local block storage,
	// since SQLite's write-ahead log does not work on network file systems.
	Path string `json:"path,omitempty" yaml:"path,omitempty"`

	// URIFile is the file holding the PostgreSQL connection URI, such as the
	// uri key of a CloudNativePG application secret.
	URIFile string `json:"uriFile,omitempty" yaml:"uriFile,omitempty"`
}

// Server is one server's entry in the configuration file. Fields left out take
// their defaults.
type Server struct {
	// Limits override the default hard limits field by field.
	Limits LimitOverrides `json:"limits" yaml:"limits"`

	// Timeout bounds one attempt of one exchange with the BMC.
	Timeout *time.Duration `json:"timeout,omitempty" yaml:"timeout,omitempty"`

	// Policy is a custom policy, in place of a template.
	Policy *control.Policy `json:"policy,omitempty" yaml:"policy,omitempty"`

	// Sensors select the temperatures. When set, it replaces the defaults
	// as a whole.
	Sensors *control.Sensors `json:"sensors,omitempty" yaml:"sensors,omitempty"`

	// Interval is the time between control ticks.
	Interval *time.Duration `json:"interval,omitempty" yaml:"interval,omitempty"`

	// Name identifies the server in logs and metrics.
	Name string `json:"name" yaml:"name"`

	// Host is the BMC's address, with an optional port.
	Host string `json:"host" yaml:"host"`

	// Username is the BMC user name.
	Username string `json:"username" yaml:"username"`

	// PasswordFile is the file holding the BMC password.
	PasswordFile string `json:"passwordFile" yaml:"passwordFile"`

	// Template names a built-in policy, in place of a custom one.
	Template string `json:"template,omitempty" yaml:"template,omitempty"`

	// Privilege is the session privilege level: "user", "operator", or
	// "administrator", the default. Fan commands need administrator, so a
	// lower level suits only a server in observe mode.
	Privilege string `json:"privilege,omitempty" yaml:"privilege,omitempty"`

	// CipherSuites are the cipher suites to propose, most preferred first.
	CipherSuites []uint8 `json:"cipherSuites,omitempty" yaml:"cipherSuites,omitempty"`

	// Observe decides and records without sending any fan command.
	Observe bool `json:"observe" yaml:"observe"`
}

// besideSettings are the resolved settings of what runs beside the controllers.
type besideSettings struct {
	// profiling is where pprof is served.
	profiling Profiling

	// backups are the backups.
	backups Backups

	// learning is how learning proposes curves.
	learning Learning

	// longest is the longest an override may last.
	longest time.Duration
}

// LimitOverrides override the default hard limits field by field.
type LimitOverrides struct {
	// ReassertEvery overrides [control.Limits.ReassertEvery].
	ReassertEvery *time.Duration `json:"reassertEvery,omitempty" yaml:"reassertEvery,omitempty"`

	// HandoffHold overrides [control.Limits.HandoffHold].
	HandoffHold *time.Duration `json:"handoffHold,omitempty" yaml:"handoffHold,omitempty"`

	// MinPercent overrides [control.Limits.MinPercent].
	MinPercent *float64 `json:"minPercent,omitempty" yaml:"minPercent,omitempty"`

	// MaxPercent overrides [control.Limits.MaxPercent].
	MaxPercent *float64 `json:"maxPercent,omitempty" yaml:"maxPercent,omitempty"`

	// MaxStepDown overrides [control.Limits.MaxStepDown].
	MaxStepDown *float64 `json:"maxStepDown,omitempty" yaml:"maxStepDown,omitempty"`

	// ReturnMargin overrides [control.Limits.ReturnMargin].
	ReturnMargin *float64 `json:"returnMargin,omitempty" yaml:"returnMargin,omitempty"`
}

// Default hard limits.
const (
	// defaultReassertEvery resends the current command every minute.
	defaultReassertEvery = time.Minute

	// defaultHandoffHold keeps control with the iDRAC for two minutes after a
	// handoff.
	defaultHandoffHold = 2 * time.Minute

	// defaultMinPercent is the lowest fan speed gpsu sets.
	defaultMinPercent = 10

	// defaultMaxPercent is the highest fan speed gpsu sets.
	defaultMaxPercent = 100

	// defaultMaxStepDown is the most the fan speed falls in one step.
	defaultMaxStepDown = 5

	// defaultReturnMargin is how far below the handoff temperature control
	// returns, in degrees.
	defaultReturnMargin = 3
)

// Serve configuration errors.
var (
	// errNoServers reports a configuration with nothing to control.
	errNoServers = errors.New("no servers configured")

	// errDuplicateName reports two servers with the same name.
	errDuplicateName = errors.New("server name is used twice")

	// errPolicyChoice reports a server with both or neither of a template and
	// a policy.
	errPolicyChoice = errors.New("set exactly one of template and policy")

	// errQueryInPath reports a database path with a "?", which would start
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
		ReassertEvery: defaultReassertEvery,
		HandoffHold:   defaultHandoffHold,
		MinPercent:    defaultMinPercent,
		MaxPercent:    defaultMaxPercent,
		MaxStepDown:   defaultMaxStepDown,
		ReturnMargin:  defaultReturnMargin,
	}
}

// Resolve applies the defaults and validates every server. It also reads the
// password files.
//
// Parameters:
//   - readFile: reads the password files.
//
// Returns:
//   - Serve: the resolved configuration.
//   - error: [ErrInvalidSetting] describing the first problem.
func (f File) Resolve(readFile ReadFile) (Serve, error) {
	if len(f.Servers) == 0 {
		return Serve{}, fmt.Errorf("%w: %w", ErrInvalidSetting, errNoServers)
	}

	storeSettings, err := f.Store.Resolve(readFile)
	if err != nil {
		return Serve{}, err
	}

	var api *API

	if f.API != nil {
		api, err = f.API.Resolve(readFile)
		if err != nil {
			return Serve{}, err
		}
	}

	beside, err := f.resolveBeside(storeSettings.RawRetention, api)
	if err != nil {
		return Serve{}, err
	}

	serve := Serve{
		MetricsListen: f.Metrics.Listen, Store: storeSettings, API: api, Targets: make([]Target, 0, len(f.Servers)),
		Backups: beside.backups, LongestOverride: beside.longest, Learning: beside.learning, Source: "",
		Profiling: beside.profiling,
	}
	if serve.MetricsListen == "" {
		serve.MetricsListen = DefaultMetricsListen
	}

	names := make([]string, 0, len(f.Servers))

	for i, server := range f.Servers {
		if slices.Contains(names, server.Name) {
			return Serve{}, fmt.Errorf("%w: servers[%d]: %w: %q", ErrInvalidSetting, i, errDuplicateName, server.Name)
		}

		names = append(names, server.Name)

		target, err := server.Resolve(readFile)
		if err != nil {
			return Serve{}, fmt.Errorf("servers[%d] %q: %w", i, server.Name, err)
		}

		serve.Targets = append(serve.Targets, target)
	}

	return serve, nil
}

// resolveBeside resolves the settings of what runs beside the controllers.
// That is the backups, the longest override, learning, and profiling.
//
// Parameters:
//   - rawRetention: how long every tick is kept.
//   - api: the API, or nil when none is configured.
//
// Returns:
//   - besideSettings: the settings.
//   - error: [ErrInvalidSetting] describing the first problem.
func (f File) resolveBeside(rawRetention time.Duration, api *API) (besideSettings, error) {
	backups, err := f.Backups.Resolve()
	if err != nil {
		return besideSettings{}, err
	}

	longest, err := f.Overrides.Resolve()
	if err != nil {
		return besideSettings{}, err
	}

	learning, err := f.Learning.Resolve(rawRetention)
	if err != nil {
		return besideSettings{}, err
	}

	profiling, err := f.Profiling.Resolve(api)
	if err != nil {
		return besideSettings{}, err
	}

	return besideSettings{backups: backups, longest: longest, learning: learning, profiling: profiling}, nil
}

// Resolve applies the defaults to the store settings and validates them. It
// also reads the PostgreSQL URI file.
//
// Parameters:
//   - readFile: reads the URI file.
//
// Returns:
//   - Store: the store settings.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s StoreSettings) Resolve(readFile ReadFile) (Store, error) {
	resolved := Store{
		Driver: store.Driver(s.Driver), Path: s.Path, URI: "",
		RawRetention: DefaultRawRetention, RollupRetention: DefaultRollupRetention,
	}

	var err error

	switch resolved.Driver {
	case "", store.DriverSQLite:
		resolved.Driver = store.DriverSQLite
		resolved.Path, err = sqlitePath(s.Path, s.URIFile)
	case store.DriverPostgres:
		resolved.URI, err = postgresURI(s.Path, s.URIFile, readFile)
	default:
		err = fmt.Errorf("store.driver: %w %q, want sqlite or postgres", errUnknownValue, s.Driver)
	}

	if err != nil {
		return Store{}, fmt.Errorf("%w: %w", ErrInvalidSetting, err)
	}

	for _, retention := range []struct {
		override *time.Duration
		target   *time.Duration
		key      string
	}{
		{override: s.RawRetention, target: &resolved.RawRetention, key: "rawRetention"},
		{override: s.RollupRetention, target: &resolved.RollupRetention, key: "rollupRetention"},
	} {
		if retention.override == nil {
			continue
		}

		if *retention.override <= 0 {
			return Store{}, fmt.Errorf("%w: store.%s: %w: %s",
				ErrInvalidSetting, retention.key, util.ErrNotPositiveDuration, *retention.override)
		}

		*retention.target = *retention.override
	}

	return resolved, nil
}

// Resolve applies the defaults to one server and validates it. It also reads
// its password file.
//
// Parameters:
//   - readFile: reads the password file.
//
// Returns:
//   - Target: the server to control.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s *Server) Resolve(readFile ReadFile) (Target, error) {
	if s.Name == "" {
		return Target{}, fmt.Errorf("%w: name: %w", ErrInvalidSetting, errMissing)
	}

	session, err := s.session(readFile)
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
		{override: o.MaxStepDown, target: &limits.MaxStepDown},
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
		return control.Config{}, fmt.Errorf("%w: sensors: %w", ErrInvalidSetting, errNoInletSensor)
	}

	interval := DefaultInterval
	if s.Interval != nil {
		interval = *s.Interval
	}

	cfg := control.Config{
		Name: s.Name, Sensors: sensors, Policy: policy, Limits: s.Limits.Apply(DefaultLimits()),
		Interval: interval, Observe: s.Observe,
	}

	err := errors.Join(cfg.Sensors.Validate(), cfg.Limits.Validate())
	if err == nil && cfg.Interval <= 0 {
		err = fmt.Errorf("interval: %w: %s", util.ErrNotPositiveDuration, cfg.Interval)
	}

	if err != nil {
		return control.Config{}, fmt.Errorf("%w: %w", ErrInvalidSetting, err)
	}

	return cfg, nil
}

// policy resolves the server's template or custom policy.
//
// Returns:
//   - control.Policy: the policy.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s *Server) policy() (control.Policy, error) {
	if (s.Template == "") == (s.Policy == nil) {
		return control.Policy{}, fmt.Errorf("%w: %w", ErrInvalidSetting, errPolicyChoice)
	}

	if s.Policy != nil {
		err := s.Policy.Validate()
		if err != nil {
			return control.Policy{}, fmt.Errorf("%w: policy: %w", ErrInvalidSetting, err)
		}

		return *s.Policy, nil
	}

	policy, err := control.Template(s.Template)
	if err != nil {
		return control.Policy{}, fmt.Errorf("%w: template: %w", ErrInvalidSetting, err)
	}

	return policy, nil
}

// session resolves how to log in to the server's BMC.
//
// Parameters:
//   - readFile: reads the password file.
//
// Returns:
//   - lanplus.Config: the session configuration.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s *Server) session(readFile ReadFile) (lanplus.Config, error) {
	suites := s.CipherSuites
	if suites == nil {
		suites = slices.Clone(defaultSuites)
	}

	for _, suite := range suites {
		if !slices.Contains(supportedSuites, suite) {
			return lanplus.Config{}, fmt.Errorf("%w: cipherSuites: %w: %d",
				ErrInvalidSetting, errUnsupportedSuite, suite)
		}
	}

	timeout := DefaultTimeout
	if s.Timeout != nil {
		timeout = *s.Timeout
	}

	if timeout <= 0 {
		return lanplus.Config{}, fmt.Errorf("%w: timeout: %w: %s",
			ErrInvalidSetting, util.ErrNotPositiveDuration, timeout)
	}

	for _, required := range []struct {
		key   string
		value string
	}{
		{key: "host", value: s.Host},
		{key: "username", value: s.Username},
		{key: "passwordFile", value: s.PasswordFile},
	} {
		if required.value == "" {
			return lanplus.Config{}, fmt.Errorf("%w: %s: %w", ErrInvalidSetting, required.key, errMissing)
		}
	}

	privilege, err := sessionPrivilege(s.Privilege)
	if err != nil {
		return lanplus.Config{}, err
	}

	bmc := BMC{
		Host: s.Host, Username: s.Username, Password: "", PasswordFile: s.PasswordFile,
		CipherSuites: suites, Timeout: timeout,
	}

	cfg, err := bmc.Session(readFile)

	cfg.Privilege = privilege

	return cfg, err
}

// postgresURI reads the PostgreSQL connection URI.
//
// Parameters:
//   - path: the SQLite path, which must not be set.
//   - uriFile: the file holding the URI.
//   - readFile: reads the file.
//
// Returns:
//   - secret.Secret: the URI.
//   - error: a file that is missing, unreadable, or empty. A SQLite path is
//     also an error.
func postgresURI(path, uriFile string, readFile ReadFile) (secret.Secret, error) {
	switch {
	case path != "":
		return "", fmt.Errorf("store.path: %w", errOtherDriver)
	case uriFile == "":
		return "", fmt.Errorf("store.uriFile: %w", errMissing)
	default:
	}

	contents, err := readFile(uriFile)
	if err != nil {
		return "", fmt.Errorf("store.uriFile: %w", err)
	}

	uri := strings.TrimSpace(string(contents))
	if uri == "" {
		return "", fmt.Errorf("store.uriFile: %w: %s", errEmptyFile, uriFile)
	}

	return secret.Secret(uri), nil
}

// sqlitePath resolves the SQLite database file.
//
// Parameters:
//   - path: the file, or "" for the default.
//   - uriFile: the PostgreSQL URI file, which must not be set.
//
// Returns:
//   - string: the file.
//   - error: a path with a "?", or a URI file.
func sqlitePath(path, uriFile string) (string, error) {
	switch {
	case uriFile != "":
		return "", fmt.Errorf("store.uriFile: %w", errOtherDriver)
	case path == "":
		return DefaultStorePath, nil
	case strings.ContainsRune(path, '?'):
		return "", fmt.Errorf("store.path: %w: %q", errQueryInPath, path)
	default:
		return path, nil
	}
}
