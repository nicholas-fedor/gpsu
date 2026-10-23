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
	"github.com/nicholas-fedor/gpsu/internal/vault"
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

	// Profiling serves the pprof profiler. It stays off unless set.
	Profiling Profiling `json:"profiling" yaml:"profiling"`

	// Vault says how to reach Vault or OpenBao for the secrets that name it.
	Vault *VaultSettings `json:"vault,omitempty" yaml:"vault,omitempty"`

	// Notifications say where gpsu sends notifications.
	Notifications *NotificationSettings `json:"notifications,omitempty" yaml:"notifications,omitempty"`

	// Seal names the key that seals the secrets gpsu keeps in its database.
	Seal *SealSettings `json:"seal,omitempty" yaml:"seal,omitempty"`

	// Servers are the servers to control.
	Servers []Server `json:"servers" yaml:"servers"`
}

// Metrics configures the metrics and health listener.
type Metrics struct {
	// Listen is the address to listen on. One example is ":9465".
	Listen string `json:"listen" yaml:"listen"`
}

// StoreSettings configure the database of samples and events. Fields left out
// take their defaults.
type StoreSettings struct {
	// RawRetention is how long every tick's sample is kept.
	RawRetention *time.Duration `json:"rawRetention,omitempty" yaml:"rawRetention,omitempty"`

	// RollupRetention is how long the five-minute summaries are kept.
	RollupRetention *time.Duration `json:"rollupRetention,omitempty" yaml:"rollupRetention,omitempty"`

	// URIVault names the PostgreSQL connection URI's key in Vault. It takes
	// the place of URIFile.
	URIVault *VaultSecret `json:"uriVault,omitempty" yaml:"uriVault,omitempty"`

	// Driver is "sqlite" for a local database file or "postgres" for a remote
	// database. The default is "sqlite".
	Driver string `json:"driver,omitempty" yaml:"driver,omitempty"`

	// URIFile is a file holding the PostgreSQL connection URI. One example is
	// the uri key of a CloudNativePG application secret.
	URIFile string `json:"uriFile,omitempty" yaml:"uriFile,omitempty"`

	// Path is the SQLite database file. It must be on local block storage.
	// SQLite's write-ahead log does not work on network file systems.
	Path string `json:"path,omitempty" yaml:"path,omitempty"`
}

// Server is one server's entry in the configuration file. Fields left out take
// their defaults.
type Server struct {
	// Limits override the default hard limits field by field.
	Limits LimitOverrides `json:"limits" yaml:"limits"`

	// Timeout bounds one attempt of one exchange with the BMC.
	Timeout *time.Duration `json:"timeout,omitempty" yaml:"timeout,omitempty"`

	// Policy is a custom policy used in place of a template.
	Policy *control.Policy `json:"policy,omitempty" yaml:"policy,omitempty"`

	// Sensors select the temperatures. When set, it replaces the defaults
	// as a whole.
	Sensors *control.Sensors `json:"sensors,omitempty" yaml:"sensors,omitempty"`

	// Interval is the time between control ticks.
	Interval *time.Duration `json:"interval,omitempty" yaml:"interval,omitempty"`

	// Hysteresis overrides the template's or the policy's
	// [control.Policy.Hysteresis].
	Hysteresis *float64 `json:"hysteresis,omitempty" yaml:"hysteresis,omitempty"`

	// Name identifies the server in logs and metrics.
	Name string `json:"name" yaml:"name"`

	// Host is the BMC's address with an optional port.
	Host string `json:"host" yaml:"host"`

	// Username is the BMC user name.
	Username string `json:"username" yaml:"username"`

	// PasswordFile is a file holding the BMC password. One example is a
	// mounted Docker or Kubernetes secret.
	PasswordFile string `json:"passwordFile,omitempty" yaml:"passwordFile,omitempty"`

	// PasswordVault names the BMC password's key in Vault. It takes the place
	// of PasswordFile.
	PasswordVault *VaultSecret `json:"passwordVault,omitempty" yaml:"passwordVault,omitempty"`

	// Template names a built-in policy used in place of a custom one.
	Template string `json:"template,omitempty" yaml:"template,omitempty"`

	// Privilege is the session privilege level. It is "user", "operator", or
	// "administrator". The default is "administrator". Fan commands need
	// administrator. A lower level suits only a server in observe mode.
	Privilege string `json:"privilege,omitempty" yaml:"privilege,omitempty"`

	// CipherSuites are the cipher suites to propose. The most preferred comes
	// first.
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

	// HandoffAfter overrides [control.Limits.HandoffAfter].
	HandoffAfter *time.Duration `json:"handoffAfter,omitempty" yaml:"handoffAfter,omitempty"`

	// MinPercent overrides [control.Limits.MinPercent].
	MinPercent *float64 `json:"minPercent,omitempty" yaml:"minPercent,omitempty"`

	// MaxPercent overrides [control.Limits.MaxPercent].
	MaxPercent *float64 `json:"maxPercent,omitempty" yaml:"maxPercent,omitempty"`

	// MaxFallPerMinute overrides [control.Limits.MaxFallPerMinute].
	MaxFallPerMinute *float64 `json:"maxFallPerMinute,omitempty" yaml:"maxFallPerMinute,omitempty"`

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

// Serve configuration errors.
var (
	// errNoServers reports a configuration with nothing to control.
	errNoServers = errors.New("no servers configured")

	// errDuplicateName reports two servers with the same name.
	errDuplicateName = errors.New("server name is used twice")

	// errPolicyChoice reports a server with both or neither of a template and
	// a policy.
	errPolicyChoice = errors.New("set exactly one of template and policy")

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

// Resolve applies the defaults and validates every server. It also reads the
// password files.
//
// Parameters:
//   - readFile: reads the password files.
//
// Returns:
//   - Serve: the resolved configuration.
//   - error: [ErrInvalidSetting] describing the first problem.
func (f *File) Resolve(readFile ReadFile) (Serve, error) {
	if len(f.Servers) == 0 {
		return Serve{}, fmt.Errorf("%w: %w", ErrInvalidSetting, errNoServers)
	}

	secrets, err := f.Vault.Resolve(readFile)
	if err != nil {
		return Serve{}, err
	}

	storeSettings, err := f.Store.Resolve(readFile, secrets)
	if err != nil {
		return Serve{}, err
	}

	var api *API

	if f.API != nil {
		api, err = f.API.Resolve(readFile, secrets)
		if err != nil {
			return Serve{}, err
		}
	}

	beside, err := f.resolveBeside(storeSettings.RawRetention, api)
	if err != nil {
		return Serve{}, err
	}

	targets, err := f.resolveTargets(readFile, secrets)
	if err != nil {
		return Serve{}, err
	}

	notifications, keys, err := f.resolveSecrets(readFile, secrets)
	if err != nil {
		return Serve{}, err
	}

	serve := Serve{
		MetricsListen: f.Metrics.Listen, Store: storeSettings, API: api, Targets: targets, Vault: secrets,
		Notifications: notifications, Seal: keys,
		Backups: beside.backups, LongestOverride: beside.longest, Learning: beside.learning, Source: "",
		Profiling: beside.profiling,
	}
	if serve.MetricsListen == "" {
		serve.MetricsListen = DefaultMetricsListen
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
func (f *File) resolveBeside(rawRetention time.Duration, api *API) (besideSettings, error) {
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

// resolveSecrets resolves the notifications and the seal keys.
//
// Parameters:
//   - readFile: reads the files that hold secrets.
//   - secrets: reaches Vault, or nil without a vault block.
//
// Returns:
//   - *Notifications: the notifications, or nil without a notifications block.
//   - []Secret: the seal keys, or nil without a key.
//   - error: [ErrInvalidSetting] describing the first problem.
func (f *File) resolveSecrets(readFile ReadFile, secrets *vault.Config) (*Notifications, []Secret, error) {
	notifications, err := f.Notifications.Resolve(readFile, secrets)
	if err != nil {
		return nil, nil, err
	}

	keys, err := f.Seal.Resolve(readFile, secrets)
	if err != nil {
		return nil, nil, err
	}

	return notifications, keys, nil
}

// resolveTargets resolves every server. Each needs a name of its own.
//
// Parameters:
//   - readFile: reads the password files.
//   - secrets: the vault block, or nil when there is none.
//
// Returns:
//   - []Target: the servers to control.
//   - error: [ErrInvalidSetting] describing the first problem.
func (f *File) resolveTargets(readFile ReadFile, secrets *vault.Config) ([]Target, error) {
	targets := make([]Target, 0, len(f.Servers))
	names := make([]string, 0, len(f.Servers))

	for i, server := range f.Servers {
		if slices.Contains(names, server.Name) {
			return nil, fmt.Errorf("%w: servers[%d]: %w: %q", ErrInvalidSetting, i, errDuplicateName, server.Name)
		}

		names = append(names, server.Name)

		target, err := server.Resolve(readFile, secrets)
		if err != nil {
			return nil, fmt.Errorf("servers[%d] %q: %w", i, server.Name, err)
		}

		targets = append(targets, target)
	}

	return targets, nil
}

// Resolve applies the defaults to the store settings and validates them. It
// also reads the PostgreSQL URI from its file. A URI in Vault is left for
// gpsu to read when it starts.
//
// Parameters:
//   - readFile: reads the URI file.
//   - secrets: the vault block, or nil when there is none.
//
// Returns:
//   - Store: the store settings.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s StoreSettings) Resolve(readFile ReadFile, secrets *vault.Config) (Store, error) {
	resolved := Store{
		Driver: store.Driver(s.Driver), Path: s.Path, URI: "", URIRef: nil,
		RawRetention: DefaultRawRetention, RollupRetention: DefaultRollupRetention,
	}

	var err error

	switch resolved.Driver {
	case "", store.DriverSQLite:
		resolved.Driver = store.DriverSQLite
		resolved.Path, err = sqlitePath(s.Path, s.uri())
	case store.DriverPostgres:
		resolved.URI, resolved.URIRef, err = postgresURI(s.Path, s.uri(), readFile, secrets)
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
//   - secrets: the vault block, or nil when there is none.
//
// Returns:
//   - Target: the server to control.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s *Server) Resolve(readFile ReadFile, secrets *vault.Config) (Target, error) {
	if s.Name == "" {
		return Target{}, fmt.Errorf("%w: name: %w", ErrInvalidSetting, errMissing)
	}

	session, passwordRef, err := s.session(readFile, secrets)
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

	return Target{Session: session, Control: cfg, PasswordRef: passwordRef}, nil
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
			return nil, 0, fmt.Errorf("%w: cipherSuites: %w: %d", ErrInvalidSetting, errUnsupportedSuite, suite)
		}
	}

	timeout := DefaultTimeout
	if s.Timeout != nil {
		timeout = *s.Timeout
	}

	if timeout <= 0 {
		return nil, 0, fmt.Errorf("%w: timeout: %w: %s", ErrInvalidSetting, util.ErrNotPositiveDuration, timeout)
	}

	return suites, timeout, nil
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

	var policy control.Policy

	if s.Policy != nil {
		policy = *s.Policy
	} else {
		var err error

		policy, err = control.Template(s.Template)
		if err != nil {
			return control.Policy{}, fmt.Errorf("%w: template: %w", ErrInvalidSetting, err)
		}
	}

	if s.Hysteresis != nil {
		policy.Hysteresis = *s.Hysteresis
	}

	err := policy.Validate()
	if err != nil {
		return control.Policy{}, fmt.Errorf("%w: policy: %w", ErrInvalidSetting, err)
	}

	return policy, nil
}

// session resolves how to log in to the server's BMC. A password in a file
// is read now. A password in Vault is left for gpsu to read when it starts.
//
// Parameters:
//   - readFile: reads the password file.
//   - secrets: the vault block, or nil when there is none.
//
// Returns:
//   - lanplus.Config: the session configuration. It has no password when the
//     password is in Vault.
//   - *vault.Ref: the password's key in Vault, or nil for a file.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s *Server) session(readFile ReadFile, secrets *vault.Config) (lanplus.Config, *vault.Ref, error) {
	suites, timeout, err := s.exchange()
	if err != nil {
		return lanplus.Config{}, nil, err
	}

	for _, required := range []struct {
		key   string
		value string
	}{
		{key: "host", value: s.Host},
		{key: "username", value: s.Username},
	} {
		if required.value == "" {
			return lanplus.Config{}, nil, fmt.Errorf("%w: %s: %w", ErrInvalidSetting, required.key, errMissing)
		}
	}

	privilege, err := sessionPrivilege(s.Privilege)
	if err != nil {
		return lanplus.Config{}, nil, err
	}

	password, err := newSecretRef("password", s.PasswordFile, s.PasswordVault).source(secrets)
	if err != nil {
		return lanplus.Config{}, nil, err
	}

	if password.ref != nil {
		return lanplus.Config{
			Address: s.Host, Username: s.Username, Password: nil, BMCKey: "", CipherSuites: suites,
			Timeout: timeout, Retries: 0, Privilege: privilege,
		}, password.ref, nil
	}

	bmc := BMC{
		Host: s.Host, Username: s.Username, Password: "", PasswordFile: password.file, CipherSuites: suites,
		Timeout: timeout,
	}

	cfg, err := bmc.Session(readFile)

	cfg.Privilege = privilege

	return cfg, nil, err
}

// postgresURI finds the PostgreSQL connection URI. It reads the URI from its
// file or names its key in Vault.
//
// Parameters:
//   - path: the SQLite path. It must not be set.
//   - uri: where the URI comes from.
//   - readFile: reads the file.
//   - secrets: the vault block, or nil when there is none.
//
// Returns:
//   - secret.Secret: the URI, or "" when it is in Vault.
//   - *vault.Ref: the URI's key in Vault, or nil for a file.
//   - error: a problem with the settings or the file.
func postgresURI(path string, uri secretRef, readFile ReadFile, secrets *vault.Config) (
	secret.Secret, *vault.Ref, error,
) {
	if path != "" {
		return "", nil, fmt.Errorf("store.path: %w", errOtherDriver)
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
		return "", fmt.Errorf("store.uriFile or store.uriVault: %w", errOtherDriver)
	case path == "":
		return DefaultStorePath, nil
	case strings.ContainsRune(path, '?'):
		return "", fmt.Errorf("store.path: %w: %q", errQueryInPath, path)
	default:
		return path, nil
	}
}

// uri names where the PostgreSQL connection URI comes from.
//
// Returns:
//   - secretRef: the URI's file or key in Vault.
func (s StoreSettings) uri() secretRef {
	return newSecretRef("store.uri", s.URIFile, s.URIVault)
}
