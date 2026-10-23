// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// BMC is how to reach and log in to one BMC. It is not yet validated.
type BMC struct {
	// Host is the BMC's host with an optional port.
	Host string

	// Username is the BMC user name.
	Username string

	// Password is the password itself. It comes from [EnvBMCPassword].
	Password secret.Secret

	// PasswordFile is a file holding the password.
	PasswordFile string

	// CipherSuites are the cipher suite IDs to propose. The most preferred
	// comes first.
	CipherSuites []uint8

	// Timeout bounds one attempt of one exchange.
	Timeout time.Duration
}

// LookupEnv reads an environment variable like [os.LookupEnv] does.
type LookupEnv = func(key string) (string, bool)

// ReadFile reads a whole file like [os.ReadFile] does.
type ReadFile = func(name string) ([]byte, error)

// Environment variables for the BMC settings.
const (
	// EnvBMCHost is the BMC host.
	EnvBMCHost = "GPSU_BMC_HOST"

	// EnvBMCUsername is the BMC user name.
	EnvBMCUsername = "GPSU_BMC_USERNAME"

	// EnvBMCPassword is the BMC password itself. No flag sets it. That way it
	// never shows in a process listing.
	EnvBMCPassword = "GPSU_BMC_PASSWORD"

	// EnvBMCPasswordFile is a file holding the BMC password.
	EnvBMCPasswordFile = "GPSU_BMC_PASSWORD_FILE"

	// EnvBMCCipherSuites is the comma-separated cipher suite IDs.
	EnvBMCCipherSuites = "GPSU_BMC_CIPHER_SUITES"

	// EnvBMCTimeout is the per-attempt timeout.
	EnvBMCTimeout = "GPSU_BMC_TIMEOUT"
)

// Defaults of the BMC settings.
const (
	// DefaultCipherSuites prefers suite 17 and falls back to suite 3.
	DefaultCipherSuites = "17,3"

	// DefaultTimeout bounds one attempt of one exchange.
	DefaultTimeout = 2 * time.Second
)

// Setting errors.
var (
	// ErrInvalidSetting is wrapped by every invalid setting. The process exits
	// with code 2 for it.
	ErrInvalidSetting = errors.New("invalid setting")

	// errMissing reports a required setting with no value.
	errMissing = errors.New("missing")

	// errUnsupportedSuite reports a cipher suite ID gpsu does not implement.
	errUnsupportedSuite = errors.New("cipher suite is not one of 3 or 17")

	// errUnknownPrivilege reports a privilege level gpsu does not request.
	errUnknownPrivilege = errors.New("privilege is not one of user, operator, or administrator")
)

// defaultSuites are the cipher suites [DefaultCipherSuites] lists.
var defaultSuites = []uint8{17, 3}

// supportedSuites are the cipher suite IDs gpsu implements.
var supportedSuites = []uint8{3, 17}

// LoadBMC returns the BMC settings from their defaults and the environment.
//
// Parameters:
//   - lookupEnv: reads environment variables.
//
// Returns:
//   - BMC: the settings. They are not yet validated.
//   - error: [ErrInvalidSetting] for a variable that does not parse.
func LoadBMC(lookupEnv LookupEnv) (BMC, error) {
	suites, err := ParseCipherSuites(DefaultCipherSuites)
	if err != nil {
		return BMC{}, err
	}

	bmc := BMC{
		Host: "", Username: "", Password: "", PasswordFile: "", CipherSuites: suites, Timeout: DefaultTimeout,
	}

	for env, target := range map[string]*string{
		EnvBMCHost: &bmc.Host, EnvBMCUsername: &bmc.Username, EnvBMCPasswordFile: &bmc.PasswordFile,
	} {
		if value, ok := lookupEnv(env); ok {
			*target = value
		}
	}

	if value, ok := lookupEnv(EnvBMCPassword); ok {
		bmc.Password = secret.Secret(value)
	}

	if value, ok := lookupEnv(EnvBMCCipherSuites); ok {
		bmc.CipherSuites, err = ParseCipherSuites(value)
		if err != nil {
			return BMC{}, fmt.Errorf("$%s: %w", EnvBMCCipherSuites, err)
		}
	}

	if value, ok := lookupEnv(EnvBMCTimeout); ok {
		bmc.Timeout, err = util.ParsePositiveDuration(value)
		if err != nil {
			return BMC{}, fmt.Errorf("%w: $%s: %w", ErrInvalidSetting, EnvBMCTimeout, err)
		}
	}

	return bmc, nil
}

// Session validates the settings and returns the session configuration. It
// reads the password from its file when one is named.
//
// Parameters:
//   - readFile: reads the password file.
//
// Returns:
//   - lanplus.Config: the session configuration.
//   - error: [ErrInvalidSetting] for a missing host, user, or password. The
//     same error covers two password sources and a password file that is
//     unreadable or empty.
func (b BMC) Session(readFile ReadFile) (lanplus.Config, error) {
	if b.Host == "" {
		return lanplus.Config{}, fmt.Errorf("%w: BMC host: %w (--host or $%s)",
			ErrInvalidSetting, errMissing, EnvBMCHost)
	}

	if b.Username == "" {
		return lanplus.Config{}, fmt.Errorf("%w: BMC user name: %w (--username or $%s)",
			ErrInvalidSetting, errMissing, EnvBMCUsername)
	}

	password, err := b.password(readFile)
	if err != nil {
		return lanplus.Config{}, err
	}

	return lanplus.Config{
		Address:      b.Host,
		Username:     b.Username,
		Password:     password,
		BMCKey:       "",
		CipherSuites: b.CipherSuites,
		Timeout:      b.Timeout,
		Retries:      0,
		Privilege:    0,
	}, nil
}

// ParseCipherSuites parses a comma-separated list of cipher suite IDs.
//
// Parameters:
//   - list: the comma-separated IDs. One example is "17,3".
//
// Returns:
//   - []uint8: the IDs in order.
//   - error: [ErrInvalidSetting] for an empty list or an ID gpsu does not
//     support.
func ParseCipherSuites(list string) ([]uint8, error) {
	var suites []uint8

	for field := range strings.SplitSeq(list, ",") {
		id, err := strconv.ParseUint(strings.TrimSpace(field), 10, 8)
		if err != nil || !slices.Contains(supportedSuites, uint8(id)) {
			return nil, fmt.Errorf("%w: %w: %q", ErrInvalidSetting, errUnsupportedSuite, strings.TrimSpace(field))
		}

		suites = append(suites, uint8(id))
	}

	return suites, nil
}

// password returns the password's source. That is its file. It is
// [EnvBMCPassword] when no file is named. Naming both is an error. A file is
// read once here. A missing or empty one then fails at startup. Each login
// reads it again. A rotated password then needs no restart.
//
// Parameters:
//   - readFile: reads the password file.
//
// Returns:
//   - lanplus.Credential: the password's source.
//   - error: [ErrInvalidSetting] for no password, two sources, or an
//     unreadable or empty file.
//
//nolint:ireturn // The password is held in memory or read from a file, so its source varies.
func (b BMC) password(readFile ReadFile) (lanplus.Credential, error) {
	switch {
	case b.PasswordFile != "" && b.Password != "":
		return nil, fmt.Errorf("%w: both a password file and $%s name a password", ErrInvalidSetting, EnvBMCPassword)
	case b.PasswordFile == "" && b.Password == "":
		return nil, fmt.Errorf("%w: BMC password: %w (--password-file, $%s, or $%s)",
			ErrInvalidSetting, errMissing, EnvBMCPasswordFile, EnvBMCPassword)
	case b.PasswordFile == "":
		return b.Password, nil
	default:
	}

	file := secret.File{Read: readFile, Path: b.PasswordFile}

	_, err := file.Resolve(context.Background())
	if err != nil {
		return nil, fmt.Errorf("%w: password file: %w", ErrInvalidSetting, err)
	}

	return file, nil
}

// sessionPrivilege returns the privilege level a session requests.
//
// Parameters:
//   - name: "user", "operator", "administrator", or "" for administrator.
//
// Returns:
//   - ipmi.Privilege: the level.
//   - error: [ErrInvalidSetting] for any other name.
func sessionPrivilege(name string) (ipmi.Privilege, error) {
	switch strings.ToLower(name) {
	case "", "administrator":
		return ipmi.PrivilegeAdministrator, nil
	case "operator":
		return ipmi.PrivilegeOperator, nil
	case "user":
		return ipmi.PrivilegeUser, nil
	default:
		return 0, fmt.Errorf("%w: privilege: %w: %q", ErrInvalidSetting, errUnknownPrivilege, name)
	}
}
