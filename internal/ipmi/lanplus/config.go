// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package lanplus

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/ipmi"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/rmcpplus"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// Credential resolves a secret at each login. A credential that reads a file
// or a secret manager therefore gives a rotated password to the next login.
type Credential interface {
	// Resolve returns the secret as it is now.
	//
	// Parameters:
	//   - ctx: cancellation for fetching the secret.
	//
	// Returns:
	//   - secret.Secret: the secret.
	//   - error: a failure to fetch it.
	Resolve(ctx context.Context) (secret.Secret, error)
}

// Config describes how to reach and log in to one BMC.
type Config struct {
	// Address is the BMC's host and optional port. The port defaults to
	// [DefaultPort].
	Address string

	// Username is the BMC user name. It holds up to 16 bytes.
	Username string

	// Password resolves the user's password at each login. The password holds
	// up to 20 bytes. A [secret.Secret] serves for a password held in memory.
	Password Credential

	// BMCKey is the BMC key (KG) for a two-key login. Leave it empty when the
	// BMC uses the default key. The password is then used in its place.
	BMCKey secret.Secret

	// CipherSuites are the cipher suite IDs to propose. The most preferred
	// comes first. Empty means [DefaultCipherSuites].
	CipherSuites []uint8

	// Timeout bounds one attempt of one exchange. Zero means
	// [DefaultTimeout].
	Timeout time.Duration

	// Retries is how many times an exchange is sent after the first attempt
	// times out. Zero means [DefaultRetries]. A negative value means none.
	Retries int

	// Privilege is the session privilege level to request and set. Zero means
	// [ipmi.PrivilegeAdministrator].
	Privilege ipmi.Privilege
}

// Defaults applied to a zero [Config] field.
const (
	// DefaultPort is the RMCP port. IPMI v2.0 rev 1.1 §13.1.2.
	DefaultPort = 623

	// DefaultTimeout bounds one attempt of one exchange. An iDRAC usually
	// answers in tens of milliseconds.
	DefaultTimeout = 2 * time.Second

	// DefaultRetries is how many times a timed-out exchange is sent again.
	DefaultRetries = 2
)

// DefaultCipherSuites prefers suite 17 (SHA-256) and falls back to suite 3
// (SHA-1).
var DefaultCipherSuites = []uint8{17, 3}

// ErrInvalidConfig reports a [Config] that cannot open a session.
var ErrInvalidConfig = errors.New("lanplus: invalid configuration")

// checkCredentials checks the user name and the BMC key fit their RAKP
// fields. The password is checked each time it is resolved.
//
// Returns:
//   - error: [ErrInvalidConfig] for a user name longer than 16 bytes, or a
//     BMC key longer than 20 bytes.
func (c Config) checkCredentials() error {
	if len(c.Username) > rmcpplus.MaxUsernameLength {
		return fmt.Errorf("%w: user name longer than %d bytes", ErrInvalidConfig, rmcpplus.MaxUsernameLength)
	}

	if len(c.BMCKey.Reveal()) > rmcpplus.KeyLength {
		return fmt.Errorf("%w: BMC key longer than %d bytes", ErrInvalidConfig, rmcpplus.KeyLength)
	}

	return nil
}

// CanonicalAddress returns one spelling for every way to write a BMC's address.
// A hostname's case and the default port don't change which BMC answers.
//
// Parameters:
//   - address: the address, with or without a port.
//
// Returns:
//   - string: the address in lowercase without the default port. An IPv6 zone
//     keeps its case.
func CanonicalAddress(address string) string {
	host, port, err := net.SplitHostPort(address)
	if err == nil && host != "" && port == strconv.Itoa(DefaultPort) {
		address = host
	}

	if strings.Contains(address, "%") {
		return address
	}

	return strings.ToLower(address)
}

// password resolves the password for one login.
//
// Parameters:
//   - ctx: cancellation for fetching the password.
//
// Returns:
//   - secret.Secret: the password.
//   - error: [ErrPassword] when it can't be fetched, or [ErrInvalidConfig] for
//     no password or one longer than 20 bytes.
func (c Config) password(ctx context.Context) (secret.Secret, error) {
	if c.Password == nil {
		return "", fmt.Errorf("%w: no password", ErrInvalidConfig)
	}

	password, err := c.Password.Resolve(ctx)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrPassword, err)
	}

	if len(password.Reveal()) > rmcpplus.KeyLength {
		return "", fmt.Errorf("%w: password longer than %d bytes", ErrInvalidConfig, rmcpplus.KeyLength)
	}

	return password, nil
}

// withDefaults returns the configuration with every zero field defaulted and
// the address given a port.
//
// Returns:
//   - Config: the completed configuration.
//   - []rmcpplus.CipherSuite: the suites to propose in order.
//   - error: [ErrInvalidConfig] for a missing address, an oversized user name
//     or key, or an unsupported cipher suite.
func (c Config) withDefaults() (Config, []rmcpplus.CipherSuite, error) {
	if c.Address == "" {
		return Config{}, nil, fmt.Errorf("%w: no BMC address", ErrInvalidConfig)
	}

	_, _, err := net.SplitHostPort(c.Address)
	if err != nil {
		c.Address = net.JoinHostPort(c.Address, strconv.Itoa(DefaultPort))
	}

	err = c.checkCredentials()
	if err != nil {
		return Config{}, nil, err
	}

	if len(c.CipherSuites) == 0 {
		c.CipherSuites = DefaultCipherSuites
	}

	suites, err := lookupSuites(c.CipherSuites)
	if err != nil {
		return Config{}, nil, err
	}

	c.Timeout = cmp.Or(c.Timeout, DefaultTimeout)
	c.Privilege = cmp.Or(c.Privilege, ipmi.PrivilegeAdministrator)
	c.Retries = retryCount(c.Retries)

	return c, suites, nil
}

// lookupSuites resolves cipher suite IDs.
//
// Parameters:
//   - ids: the cipher suite IDs from most to least preferred.
//
// Returns:
//   - []rmcpplus.CipherSuite: the suites in the same order.
//   - error: [ErrInvalidConfig] for an unsupported suite.
func lookupSuites(ids []uint8) ([]rmcpplus.CipherSuite, error) {
	suites := make([]rmcpplus.CipherSuite, 0, len(ids))

	for _, id := range ids {
		suite, err := rmcpplus.LookupSuite(id)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidConfig, err)
		}

		suites = append(suites, suite)
	}

	return suites, nil
}

// retryCount resolves the configured retry count.
//
// Parameters:
//   - configured: the Retries setting.
//
// Returns:
//   - int: [DefaultRetries] for zero, none for a negative value, and the
//     setting otherwise.
func retryCount(configured int) int {
	switch {
	case configured == 0:
		return DefaultRetries
	case configured < 0:
		return 0
	default:
		return configured
	}
}
