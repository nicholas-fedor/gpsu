// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package options

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// BMC is how to reach and log in to one BMC, resolved from flags and the
// environment.
type BMC struct {
	// Address is the BMC's host, with an optional port.
	Address string

	// Username is the BMC user name.
	Username string

	// Password is the user's password.
	Password secret.Secret

	// CipherSuites are the cipher suite IDs to propose, most preferred first.
	CipherSuites []uint8

	// Timeout bounds one attempt of one exchange.
	Timeout time.Duration
}

// BMCFlags holds the BMC flag values of one command execution.
type BMCFlags struct {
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

// LookupEnv reads an environment variable, like [os.LookupEnv].
type LookupEnv = func(key string) (string, bool)

// ReadFile reads a whole file, like [os.ReadFile].
type ReadFile = func(name string) ([]byte, error)

// Environment variables for the BMC settings.
const (
	// EnvBMCHost is the BMC host.
	EnvBMCHost = "GPSU_BMC_HOST"

	// EnvBMCUsername is the BMC user name.
	EnvBMCUsername = "GPSU_BMC_USERNAME"

	// EnvBMCPassword is the BMC password itself. There is no flag for it, so
	// it never shows in a process listing.
	EnvBMCPassword = "GPSU_BMC_PASSWORD"

	// EnvBMCPasswordFile is a file holding the BMC password.
	EnvBMCPasswordFile = "GPSU_BMC_PASSWORD_FILE"

	// EnvBMCCipherSuites is the comma-separated cipher suite IDs.
	EnvBMCCipherSuites = "GPSU_BMC_CIPHER_SUITES"

	// EnvBMCTimeout is the per-attempt timeout.
	EnvBMCTimeout = "GPSU_BMC_TIMEOUT"
)

// BMC flag names and defaults.
const (
	// flagHost is the BMC host flag.
	flagHost = "host"

	// flagUsername is the BMC user name flag.
	flagUsername = "username"

	// flagPasswordFile is the password file flag.
	flagPasswordFile = "password-file"

	// flagCipherSuites is the cipher suites flag.
	flagCipherSuites = "cipher-suites"

	// flagTimeout is the per-attempt timeout flag.
	flagTimeout = "timeout"

	// defaultCipherSuites prefers suite 17 and falls back to suite 3.
	defaultCipherSuites = "17,3"

	// defaultTimeout bounds one attempt of one exchange.
	defaultTimeout = 2 * time.Second
)

// supportedSuites are the cipher suite IDs gpsu implements.
var supportedSuites = []uint8{3, 17}

// Setting errors, wrapped in [ErrInvalidSetting] with the setting's source.
var (
	// errMissing reports a required setting with no value.
	errMissing = errors.New("missing")

	// errUnsupportedSuite reports a cipher suite ID gpsu does not implement.
	errUnsupportedSuite = errors.New("cipher suite is not one of 3 or 17")
)

// BindBMC registers the BMC flags.
//
// Parameters:
//   - command: the command that talks to a BMC.
//   - flags: the destination for the flag values.
func BindBMC(command *cobra.Command, flags *BMCFlags) {
	set := command.Flags()
	set.StringVar(&flags.Host, flagHost, "", "BMC host, with an optional port ($"+EnvBMCHost+")")
	set.StringVar(&flags.Username, flagUsername, "", "BMC user name ($"+EnvBMCUsername+")")
	set.StringVar(&flags.PasswordFile, flagPasswordFile, "",
		"file holding the BMC password ($"+EnvBMCPasswordFile+", or the password itself in $"+EnvBMCPassword+")")
	set.StringVar(&flags.CipherSuites, flagCipherSuites, defaultCipherSuites,
		"cipher suites to propose, most preferred first: 17, 3 ($"+EnvBMCCipherSuites+")")
	set.DurationVar(&flags.Timeout, flagTimeout, defaultTimeout,
		"timeout for one attempt of one exchange ($"+EnvBMCTimeout+")")
}

// ResolveBMC resolves the BMC settings: a flag wins over its environment
// variable, which wins over the default.
//
// Parameters:
//   - flags: the command's parsed flags.
//   - lookupEnv: reads environment variables.
//   - readFile: reads the password file.
//
// Returns:
//   - BMC: the validated settings.
//   - error: [ErrInvalidSetting] for a missing or invalid value.
func ResolveBMC(flags *pflag.FlagSet, lookupEnv LookupEnv, readFile ReadFile) (BMC, error) {
	host, _ := pick(flags, lookupEnv, flagHost, EnvBMCHost)
	if host == "" {
		return BMC{}, fmt.Errorf("%w: BMC host: %w (--%s or $%s)", ErrInvalidSetting, errMissing, flagHost, EnvBMCHost)
	}

	username, _ := pick(flags, lookupEnv, flagUsername, EnvBMCUsername)
	if username == "" {
		return BMC{}, fmt.Errorf("%w: BMC user name: %w (--%s or $%s)",
			ErrInvalidSetting, errMissing, flagUsername, EnvBMCUsername)
	}

	password, err := resolvePassword(flags, lookupEnv, readFile)
	if err != nil {
		return BMC{}, err
	}

	suiteList, suitesSource := pick(flags, lookupEnv, flagCipherSuites, EnvBMCCipherSuites)

	suites, err := parseSuites(suiteList)
	if err != nil {
		return BMC{}, fmt.Errorf("%w: %s: %w", ErrInvalidSetting, suitesSource, err)
	}

	timeoutText, timeoutSource := pick(flags, lookupEnv, flagTimeout, EnvBMCTimeout)

	timeout, err := time.ParseDuration(timeoutText)
	if err != nil || timeout <= 0 {
		return BMC{}, fmt.Errorf("%w: %s: %q is not a positive duration", ErrInvalidSetting, timeoutSource, timeoutText)
	}

	return BMC{Address: host, Username: username, Password: password, CipherSuites: suites, Timeout: timeout}, nil
}

// resolvePassword reads the password from the password file, or from the
// password variable when no file is named. Naming both is an error.
//
// Parameters:
//   - flags: the command's parsed flags.
//   - lookupEnv: reads environment variables.
//   - readFile: reads the password file.
//
// Returns:
//   - secret.Secret: the password, without a trailing line break.
//   - error: [ErrInvalidSetting] for no password, two sources, or an
//     unreadable or empty file.
func resolvePassword(flags *pflag.FlagSet, lookupEnv LookupEnv, readFile ReadFile) (secret.Secret, error) {
	path, source := pick(flags, lookupEnv, flagPasswordFile, EnvBMCPasswordFile)
	direct, hasDirect := lookupEnv(EnvBMCPassword)

	switch {
	case path != "" && hasDirect:
		return "", fmt.Errorf("%w: both %s and $%s name a password", ErrInvalidSetting, source, EnvBMCPassword)
	case path == "" && direct == "":
		return "", fmt.Errorf("%w: BMC password: %w (--%s, $%s, or $%s)",
			ErrInvalidSetting, errMissing, flagPasswordFile, EnvBMCPasswordFile, EnvBMCPassword)
	case path == "":
		return secret.Secret(direct), nil
	default:
	}

	contents, err := readFile(path)
	if err != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrInvalidSetting, source, err)
	}

	password := strings.TrimRight(string(contents), "\r\n")
	if password == "" {
		return "", fmt.Errorf("%w: %s: %s is empty", ErrInvalidSetting, source, path)
	}

	return secret.Secret(password), nil
}

// pick returns a setting's value and where it came from: the flag when set,
// else its environment variable when set, else the flag's default.
//
// Parameters:
//   - flags: the command's parsed flags.
//   - lookupEnv: reads environment variables.
//   - flag: the flag name.
//   - env: the environment variable name.
//
// Returns:
//   - value: the setting's value.
//   - source: where it came from, such as "--host" or "$GPSU_BMC_HOST".
func pick(
	flags *pflag.FlagSet, lookupEnv LookupEnv, flag, env string,
) (value, source string) { //nolint:nonamedreturns // Same-type returns need names.
	if flags.Changed(flag) {
		return flags.Lookup(flag).Value.String(), "--" + flag
	}

	envValue, ok := lookupEnv(env)
	if ok {
		return envValue, "$" + env
	}

	return flags.Lookup(flag).DefValue, "--" + flag
}

// parseSuites parses a comma-separated list of cipher suite IDs.
//
// Parameters:
//   - list: such as "17,3".
//
// Returns:
//   - []uint8: the IDs, in order.
//   - error: an empty list, or an ID gpsu does not support.
func parseSuites(list string) ([]uint8, error) {
	var suites []uint8

	for field := range strings.SplitSeq(list, ",") {
		id, err := strconv.ParseUint(strings.TrimSpace(field), 10, 8)
		if err != nil || !slices.Contains(supportedSuites, uint8(id)) {
			return nil, fmt.Errorf("%w: %q", errUnsupportedSuite, strings.TrimSpace(field))
		}

		suites = append(suites, uint8(id))
	}

	return suites, nil
}
