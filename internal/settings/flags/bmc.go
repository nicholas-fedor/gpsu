// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package flags

import (
	"fmt"
	"time"

	"github.com/spf13/pflag"

	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// BMC holds the BMC flags of one command execution.
type BMC struct {
	// set is the flag set the flags were bound to, used to tell which flags
	// the user passed.
	set *pflag.FlagSet

	// Host is the --host value.
	Host string

	// Username is the --username value.
	Username string

	// PasswordFile is the --password-file value.
	PasswordFile string

	// CipherSuites is the --cipher-suites value.
	CipherSuites string

	// Timeout is the --timeout value.
	Timeout time.Duration
}

// BMC flag names.
const (
	// FlagHost is the BMC host flag.
	FlagHost = "host"

	// FlagUsername is the BMC user name flag.
	FlagUsername = "username"

	// FlagPasswordFile is the password file flag.
	FlagPasswordFile = "password-file"

	// FlagCipherSuites is the cipher suites flag.
	FlagCipherSuites = "cipher-suites"

	// FlagTimeout is the per-attempt timeout flag.
	FlagTimeout = "timeout"
)

// Bind registers the BMC flags on a flag set.
//
// Parameters:
//   - set: the command's flag set.
func (b *BMC) Bind(set *pflag.FlagSet) {
	b.set = set

	set.StringVar(&b.Host, FlagHost, "", "BMC host, with an optional port ($"+config.EnvBMCHost+")")
	set.StringVar(&b.Username, FlagUsername, "", "BMC user name ($"+config.EnvBMCUsername+")")
	set.StringVar(&b.PasswordFile, FlagPasswordFile, "",
		"file holding the BMC password ($"+config.EnvBMCPasswordFile+", or the password itself in $"+
			config.EnvBMCPassword+")")
	set.StringVar(&b.CipherSuites, FlagCipherSuites, config.DefaultCipherSuites,
		"cipher suites to propose, most preferred first: 17, 3 ($"+config.EnvBMCCipherSuites+")")
	set.DurationVar(&b.Timeout, FlagTimeout, config.DefaultTimeout,
		"timeout for one attempt of one exchange ($"+config.EnvBMCTimeout+")")
}

// Resolve loads the BMC settings from the environment and applies the flags the
// user passed. It returns the validated session configuration.
//
// Parameters:
//   - lookupEnv: reads environment variables.
//   - readFile: reads the password file.
//
// Returns:
//   - lanplus.Config: the session configuration.
//   - error: [config.ErrInvalidSetting] for a missing or invalid value.
func (b *BMC) Resolve(lookupEnv config.LookupEnv, readFile config.ReadFile) (lanplus.Config, error) {
	bmc, err := config.LoadBMC(lookupEnv)
	if err != nil {
		return lanplus.Config{}, fmt.Errorf("load BMC settings: %w", err)
	}

	err = b.apply(&bmc)
	if err != nil {
		return lanplus.Config{}, err
	}

	cfg, err := bmc.Session(readFile)
	if err != nil {
		return lanplus.Config{}, fmt.Errorf("BMC settings: %w", err)
	}

	return cfg, nil
}

// apply overwrites each setting whose flag the user passed.
//
// Parameters:
//   - bmc: the settings to update.
//
// Returns:
//   - error: [config.ErrInvalidSetting] for a flag value that does not parse.
func (b *BMC) apply(bmc *config.BMC) error {
	if b.passed(FlagHost) {
		bmc.Host = b.Host
	}

	if b.passed(FlagUsername) {
		bmc.Username = b.Username
	}

	if b.passed(FlagPasswordFile) {
		bmc.PasswordFile = b.PasswordFile
	}

	if b.passed(FlagCipherSuites) {
		suites, err := config.ParseCipherSuites(b.CipherSuites)
		if err != nil {
			return fmt.Errorf("--%s: %w", FlagCipherSuites, err)
		}

		bmc.CipherSuites = suites
	}

	if b.passed(FlagTimeout) {
		if b.Timeout <= 0 {
			return fmt.Errorf("%w: --%s: %w: %s",
				config.ErrInvalidSetting, FlagTimeout, util.ErrNotPositiveDuration, b.Timeout)
		}

		bmc.Timeout = b.Timeout
	}

	return nil
}

// passed reports whether the user passed a flag.
//
// Parameters:
//   - flag: the flag name.
//
// Returns:
//   - bool: true when the flag was set on the command line.
func (b *BMC) passed(flag string) bool {
	return b.set != nil && b.set.Changed(flag)
}
