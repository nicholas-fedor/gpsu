// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Startup holds the serve command's startup settings as text by environment
// variable. The environment sets them. Flags override the environment.
// [Startup.Resolve] validates them.
type Startup map[string]string

// Variable is one startup setting. Its environment variable and its flag set
// the same text.
type Variable struct {
	// Env is the environment variable such as "GPSU_LISTEN".
	Env string

	// Flag is the flag without its dashes such as "listen".
	Flag string

	// Usage says what the setting does in the flag's help.
	Usage string

	// Default is the text the setting has when neither sets it, or "".
	Default string

	// Switch marks a setting that is true or false. Its flag takes no value.
	Switch bool
}

// Setting is one startup setting as gpsu started with it.
type Setting struct {
	// Name is the environment variable such as "GPSU_LISTEN".
	Name string

	// Value is the setting's text. Secrets show only as files or keys in
	// Vault.
	Value string
}

// Environment variables of the startup settings.
const (
	// envListen is the API's and web UI's address.
	envListen = "GPSU_LISTEN"

	// envPublicURL is the URL users reach gpsu at.
	envPublicURL = "GPSU_PUBLIC_URL"

	// envTrustedProxies are the reverse proxies whose X-Forwarded-For header
	// names the client.
	envTrustedProxies = "GPSU_TRUSTED_PROXIES"

	// envMetricsListen is the metrics and health listener's address.
	envMetricsListen = "GPSU_METRICS_LISTEN"

	// envPprofListen is pprof's own listener's address.
	envPprofListen = "GPSU_PPROF_LISTEN"

	// envPprofAPI serves pprof to admins under the API.
	envPprofAPI = "GPSU_PPROF_API"

	// envStoreDriver is the database's driver.
	envStoreDriver = "GPSU_STORE_DRIVER"

	// envStorePath is the SQLite database file.
	envStorePath = "GPSU_STORE_PATH"

	// envStoreURIFile is a file holding the PostgreSQL URI.
	envStoreURIFile = "GPSU_STORE_URI_FILE"

	// envStoreURIVault is the PostgreSQL URI's key in Vault.
	envStoreURIVault = "GPSU_STORE_URI_VAULT"

	// envBackupDir is the backups' directory.
	envBackupDir = "GPSU_BACKUP_DIR"

	// envSealKeyFile is a file holding the seal key.
	envSealKeyFile = "GPSU_SEAL_KEY_FILE"

	// envSealKeyVault is the seal key's key in Vault.
	envSealKeyVault = "GPSU_SEAL_KEY_VAULT"

	// envSealPreviousKeyFiles are files holding previous seal keys.
	envSealPreviousKeyFiles = "GPSU_SEAL_PREVIOUS_KEY_FILES"

	// envSealPreviousKeyVault are previous seal keys' keys in Vault.
	envSealPreviousKeyVault = "GPSU_SEAL_PREVIOUS_KEY_VAULT"

	// envVaultAddress is Vault's URL. Setting it turns Vault on.
	envVaultAddress = "GPSU_VAULT_ADDRESS"

	// envVaultNamespace is the Vault namespace.
	envVaultNamespace = "GPSU_VAULT_NAMESPACE"

	// envVaultCAFile is the PEM file of Vault's CA.
	envVaultCAFile = "GPSU_VAULT_CA_FILE"

	// envVaultServerName is the name Vault's certificate must show.
	envVaultServerName = "GPSU_VAULT_SERVER_NAME"

	// envVaultTimeout bounds each request to Vault.
	envVaultTimeout = "GPSU_VAULT_TIMEOUT"

	// envVaultAllowHTTP permits an http:// Vault address.
	envVaultAllowHTTP = "GPSU_VAULT_ALLOW_HTTP"

	// envVaultAuthMethod is how gpsu logs in to Vault.
	envVaultAuthMethod = "GPSU_VAULT_AUTH_METHOD"

	// envVaultAuthMount is where the auth method is mounted.
	envVaultAuthMount = "GPSU_VAULT_AUTH_MOUNT"

	// envVaultAuthRole is the role Kubernetes and JWT auth log in as.
	envVaultAuthRole = "GPSU_VAULT_AUTH_ROLE"

	// envVaultTokenFile holds the JWT or the Vault token.
	envVaultTokenFile = "GPSU_VAULT_TOKEN_FILE"

	// envVaultRoleID is AppRole's role ID.
	envVaultRoleID = "GPSU_VAULT_ROLE_ID"

	// envVaultSecretIDFile holds AppRole's secret ID.
	envVaultSecretIDFile = "GPSU_VAULT_SECRET_ID_FILE"
)

// variables are the startup settings in the order the help lists them.
var variables = []Variable{
	textVariable(envListen, "listen", "address of the web UI and the API", DefaultAPIListen),
	textVariable(envPublicURL, "public-url", "URL users reach gpsu at, such as https://gpsu.example.com", ""),
	textVariable(envTrustedProxies, "trusted-proxies", "comma-separated reverse proxies that name the client", ""),
	textVariable(envMetricsListen, "metrics-listen", "address of /metrics and the health checks", DefaultMetricsListen),
	textVariable(envPprofListen, "pprof-listen", "address of pprof without sign-in, or none", ""),
	switchVariable(envPprofAPI, "pprof-api", "serve pprof to admins under the API"),
	textVariable(envStoreDriver, "store-driver", "database: sqlite or postgres", "sqlite"),
	textVariable(envStorePath, "store-path", "SQLite database file (default "+DefaultStorePath+")", ""),
	textVariable(envStoreURIFile, "store-uri-file", "file holding the PostgreSQL connection URI", ""),
	textVariable(envStoreURIVault, "store-uri-vault", "PostgreSQL URI's key in Vault as [MOUNT:]PATH#KEY", ""),
	textVariable(envBackupDir, "backup-dir", "directory the backups live in", DefaultBackupDir),
	textVariable(envSealKeyFile, "seal-key-file", "file holding the seal key", ""),
	textVariable(envSealKeyVault, "seal-key-vault", "seal key's key in Vault as [MOUNT:]PATH#KEY", ""),
	textVariable(envSealPreviousKeyFiles, "seal-previous-key-files", "comma-separated files holding previous seal keys",
		""),
	textVariable(envSealPreviousKeyVault, "seal-previous-key-vault",
		"comma-separated previous seal keys' keys in Vault", ""),
	textVariable(envVaultAddress, "vault-address", "Vault's URL, which turns Vault on", ""),
	textVariable(envVaultNamespace, "vault-namespace", "Vault namespace", ""),
	textVariable(envVaultCAFile, "vault-ca-file", "PEM file of the only CA gpsu trusts for Vault", ""),
	textVariable(envVaultServerName, "vault-server-name", "name Vault's certificate must show", ""),
	textVariable(envVaultTimeout, "vault-timeout", "bound on each request to Vault", ""),
	switchVariable(envVaultAllowHTTP, "vault-allow-http", "permit an http:// Vault address"),
	textVariable(envVaultAuthMethod, "vault-auth-method", "Vault login: kubernetes, jwt, approle, or token", ""),
	textVariable(envVaultAuthMount, "vault-auth-mount", "where the auth method is mounted", ""),
	textVariable(envVaultAuthRole, "vault-auth-role", "role Kubernetes and JWT auth log in as", ""),
	textVariable(envVaultTokenFile, "vault-token-file", "file holding the JWT or the Vault token", ""),
	textVariable(envVaultRoleID, "vault-role-id", "AppRole's role ID", ""),
	textVariable(envVaultSecretIDFile, "vault-secret-id-file", "file holding AppRole's secret ID", ""),
}

// switchVariable describes a startup setting that is true or false. It is
// false by default.
//
// Parameters:
//   - env: its environment variable.
//   - flag: its flag without its dashes.
//   - usage: what it does in the flag's help.
//
// Returns:
//   - Variable: the setting.
func switchVariable(env, flag, usage string) Variable {
	return Variable{Env: env, Flag: flag, Usage: usage, Default: "", Switch: true}
}

// textVariable describes a startup setting that holds text.
//
// Parameters:
//   - env: its environment variable.
//   - flag: its flag without its dashes.
//   - usage: what it does in the flag's help.
//   - fallback: its default, or "" for none.
//
// Returns:
//   - Variable: the setting.
func textVariable(env, flag, usage, fallback string) Variable {
	return Variable{Env: env, Flag: flag, Usage: usage, Default: fallback, Switch: false}
}

// Variables returns every startup setting in the order the help lists them.
//
// Returns:
//   - []Variable: the settings.
func Variables() []Variable {
	return slices.Clone(variables)
}

// LoadStartup reads the startup settings from the environment. A setting
// the environment leaves out takes its default.
//
// Parameters:
//   - lookupEnv: reads the environment.
//
// Returns:
//   - Startup: the settings.
func LoadStartup(lookupEnv LookupEnv) Startup {
	startup := Startup{}

	for _, variable := range variables {
		value, ok := lookupEnv(variable.Env)
		if ok && strings.TrimSpace(value) != "" {
			startup[variable.Env] = strings.TrimSpace(value)
		} else if variable.Default != "" {
			startup[variable.Env] = variable.Default
		}
	}

	return startup
}

// Resolve validates the startup settings. It reads the files that hold
// secrets. Secrets in Vault are left for gpsu to read when it starts.
//
// Parameters:
//   - readFile: reads the files that hold secrets.
//
// Returns:
//   - Serve: the resolved configuration.
//   - error: [ErrInvalidSetting] describing the first problem.
func (s Startup) Resolve(readFile ReadFile) (Serve, error) {
	vaultSettings, err := s.vault()
	if err != nil {
		return Serve{}, err
	}

	secrets, err := vaultSettings.Resolve(readFile)
	if err != nil {
		return Serve{}, err
	}

	uriVault, err := s.vaultSecret(envStoreURIVault)
	if err != nil {
		return Serve{}, err
	}

	storeSettings, err := StoreSettings{
		URIVault: uriVault, Driver: s[envStoreDriver], URIFile: s[envStoreURIFile], Path: s[envStorePath],
	}.Resolve(readFile, secrets)
	if err != nil {
		return Serve{}, err
	}

	api, err := (&APISettings{
		Listen: s[envListen], PublicURL: s[envPublicURL], TrustedProxies: list(s[envTrustedProxies]),
	}).Resolve()
	if err != nil {
		return Serve{}, err
	}

	sealSettings, err := s.seal()
	if err != nil {
		return Serve{}, err
	}

	keys, err := sealSettings.Resolve(readFile, secrets)
	if err != nil {
		return Serve{}, err
	}

	pprofAPI, err := s.switched(envPprofAPI)
	if err != nil {
		return Serve{}, err
	}

	return Serve{
		API: api, Vault: secrets, Store: storeSettings, MetricsListen: s[envMetricsListen], Seal: keys,
		Backups: Backups{Dir: s[envBackupDir]}, Profiling: Profiling{Listen: s[envPprofListen], API: pprofAPI},
		Startup: s.Settings(), Passive: false,
	}, nil
}

// Settings lists every startup setting that has a value in the order the
// help lists them.
//
// Returns:
//   - []Setting: the settings.
func (s Startup) Settings() []Setting {
	settings := make([]Setting, 0, len(s))

	for _, variable := range variables {
		if value := s[variable.Env]; value != "" {
			settings = append(settings, Setting{Name: variable.Env, Value: value})
		}
	}

	return settings
}

// seal reads the seal key settings.
//
// Returns:
//   - *SealSettings: the settings.
//   - error: [ErrInvalidSetting] for a key in Vault that does not read.
func (s Startup) seal() (*SealSettings, error) {
	key, err := s.vaultSecret(envSealKeyVault)
	if err != nil {
		return nil, err
	}

	settings := &SealSettings{
		KeyVault: key, KeyFile: s[envSealKeyFile], PreviousKeyFiles: list(s[envSealPreviousKeyFiles]),
		PreviousKeyVault: nil,
	}

	for _, text := range list(s[envSealPreviousKeyVault]) {
		previous, parseErr := ParseVaultSecret(text)
		if parseErr != nil {
			return nil, fmt.Errorf("%s: %w", envSealPreviousKeyVault, parseErr)
		}

		settings.PreviousKeyVault = append(settings.PreviousKeyVault, *previous)
	}

	return settings, nil
}

// switched reads a setting that is true or false.
//
// Parameters:
//   - env: the setting's environment variable.
//
// Returns:
//   - bool: the setting, false when it has no value.
//   - error: [ErrInvalidSetting] for text that is neither.
func (s Startup) switched(env string) (bool, error) {
	text, ok := s[env]
	if !ok {
		return false, nil
	}

	value, err := strconv.ParseBool(text)
	if err != nil {
		return false, fmt.Errorf("%w: %s: want true or false, got %q", ErrInvalidSetting, env, text)
	}

	return value, nil
}

// vault reads the Vault settings. Without an address, gpsu uses no Vault.
//
// Returns:
//   - *VaultSettings: the settings, or nil without an address.
//   - error: [ErrInvalidSetting] for a timeout or a switch that does not
//     read.
func (s Startup) vault() (*VaultSettings, error) {
	if s[envVaultAddress] == "" {
		return nil, nil //nolint:nilnil // No Vault address is set, and that is not a failure.
	}

	allowHTTP, err := s.switched(envVaultAllowHTTP)
	if err != nil {
		return nil, err
	}

	settings := &VaultSettings{
		Timeout: nil,
		Auth: VaultAuth{
			Method: s[envVaultAuthMethod], Mount: s[envVaultAuthMount], Role: s[envVaultAuthRole],
			TokenFile: s[envVaultTokenFile], RoleID: s[envVaultRoleID], SecretIDFile: s[envVaultSecretIDFile],
		},
		Address: s[envVaultAddress], CAFile: s[envVaultCAFile], ServerName: s[envVaultServerName],
		Namespace: s[envVaultNamespace], AllowHTTP: allowHTTP,
	}

	if text, ok := s[envVaultTimeout]; ok {
		timeout, parseErr := time.ParseDuration(text)
		if parseErr != nil {
			return nil, fmt.Errorf("%w: %s: want a duration such as 10s, got %q", ErrInvalidSetting,
				envVaultTimeout, text)
		}

		settings.Timeout = &timeout
	}

	return settings, nil
}

// vaultSecret reads a key in Vault.
//
// Parameters:
//   - env: the setting's environment variable.
//
// Returns:
//   - *VaultSecret: the key, or nil when the setting has no value.
//   - error: [ErrInvalidSetting] for text that is not [MOUNT:]PATH#KEY.
func (s Startup) vaultSecret(env string) (*VaultSecret, error) {
	text, ok := s[env]
	if !ok {
		return nil, nil //nolint:nilnil // The setting has no value, and that is not a failure.
	}

	key, err := ParseVaultSecret(text)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", env, err)
	}

	return key, nil
}

// list splits comma-separated text. Space around each item is dropped. So
// are empty items.
//
// Parameters:
//   - text: the text.
//
// Returns:
//   - []string: the items, or nil for none.
func list(text string) []string {
	var items []string

	for item := range strings.SplitSeq(text, ",") {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			items = append(items, trimmed)
		}
	}

	return items
}
