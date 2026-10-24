// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/seal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// Store keeps the provider in the settings table. [store.Store] implements
// it.
type Store interface {
	// Setting returns the JSON document stored under a setting's name.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - name: the setting's name.
	//
	// Returns:
	//   - string: the document.
	//   - error: [store.ErrNotFound] when it was never stored, or a failed
	//     query.
	Setting(ctx context.Context, name string) (string, error)

	// PutSetting stores a setting's JSON document.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - name: the setting's name.
	//   - value: the document.
	//   - at: when it changed.
	//   - by: who changed it.
	//
	// Returns:
	//   - error: a failed statement.
	PutSetting(ctx context.Context, name, value string, at time.Time, by string) error

	// DeleteSetting deletes a setting.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - name: the setting's name.
	//
	// Returns:
	//   - error: a failed statement.
	DeleteSetting(ctx context.Context, name string) error

	// SignOutProviderUsers ends every login and token of the provider's
	// users.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - now: the current time.
	//
	// Returns:
	//   - error: a failed statement.
	SignOutProviderUsers(ctx context.Context, now time.Time) error

	// Audit records an event.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - event: the event.
	//
	// Returns:
	//   - error: a failed statement.
	Audit(ctx context.Context, event store.Event) error
}

// Secrets reads keys in Vault. [vault.Client] implements it.
type Secrets interface {
	// Secret returns a credential for a key in Vault.
	//
	// Parameters:
	//   - ref: the key.
	//
	// Returns:
	//   - vault.Secret: the credential.
	Secret(ref vault.Ref) vault.Secret
}

// Live is the authenticator sign-in uses. [auth.Live] implements it.
type Live interface {
	// Set makes a provider the one sign-in uses.
	//
	// Parameters:
	//   - cfg: the provider, or nil to remove it.
	Set(cfg *auth.Config)
}

// Logger records what the service does.
type Logger interface {
	// Info records progress.
	//
	// Parameters:
	//   - ctx: the request's context.
	//   - msg: the static message.
	//   - args: key-value pairs.
	Info(ctx context.Context, msg string, args ...any)

	// Warn records a failure that gpsu works around.
	//
	// Parameters:
	//   - ctx: the request's context.
	//   - msg: the static message.
	//   - args: key-value pairs.
	Warn(ctx context.Context, msg string, args ...any)
}

// Config is what a [Service] needs.
type Config struct {
	// Store keeps the provider.
	Store Store

	// Live is the authenticator each change reaches.
	Live Live

	// Secrets reads the client secret from Vault, or is nil without Vault.
	Secrets Secrets

	// Log records what the service does.
	Log Logger

	// Keys encrypt the client secret, or are nil without a seal key.
	Keys *seal.Keyring

	// Now returns the current time.
	Now func() time.Time

	// Check discovers a provider's issuers before it is saved. Nil uses
	// [auth.Authenticator.Check].
	Check func(ctx context.Context, cfg *auth.Config) error

	// PublicURL is the address browsers use. The web client's callback is
	// under it.
	PublicURL string
}

// Service keeps the identity provider.
type Service struct {
	// cfg is what the service needs.
	cfg Config

	// mu serializes changes.
	mu sync.Mutex
}

// Settings names and audit actions.
const (
	// settingName names the setting that holds the provider.
	settingName = "identity-provider"

	// sealLabel binds the encrypted client secret to its use.
	sealLabel = "provider:client-secret"

	// actionSaved records a provider set or changed.
	actionSaved = "provider-saved"

	// actionRemoved records the provider removed.
	actionRemoved = "provider-removed"

	// keyError is the log key of an error.
	keyError = "error"

	// reloadTimeout bounds reading the provider again after a restore.
	reloadTimeout = 30 * time.Second
)

// Errors.
var (
	// ErrInvalid reports a provider that is not valid. Its message says what
	// to fix.
	ErrInvalid = errors.New("provider: invalid")

	// ErrConfirm reports a new issuer that was not confirmed. A new issuer
	// signs out every user of the provider.
	ErrConfirm = errors.New("provider: a new issuer signs out every user of the provider")

	// ErrCheck reports a provider whose issuer could not be discovered.
	ErrCheck = errors.New("provider: the issuer did not answer")

	// ErrNotSet reports a removal without a provider.
	ErrNotSet = errors.New("provider: no identity provider is set")
)

// New returns a service.
//
// Parameters:
//   - cfg: what the service needs.
//
// Returns:
//   - *Service: the service.
func New(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	if cfg.Check == nil {
		cfg.Check = func(ctx context.Context, cfg *auth.Config) error { return auth.New(*cfg).Check(ctx) }
	}

	return &Service{cfg: cfg, mu: sync.Mutex{}}
}

// Current returns the provider.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - Settings: the provider. It is not enabled without one.
//   - error: a failed query.
func (s *Service) Current(ctx context.Context) (Settings, error) {
	current, found, err := s.load(ctx)
	if err != nil || !found {
		return Settings{
			SecretVault: nil, Name: "", Issuer: "", ClientID: "", RedirectURL: s.redirectURL(), CLI: nil,
			Roles: Roles{Admins: nil, Operators: nil, Viewers: nil}, Enabled: false,
		}, err
	}

	return Settings{
		SecretVault: current.SecretVault, Name: current.Name, Issuer: current.Issuer, ClientID: current.ClientID,
		RedirectURL: s.redirectURL(), CLI: current.CLI, Roles: current.Roles, Enabled: true,
	}, nil
}

// Forget reads the provider again after a restore replaced the settings.
// Sign-in then uses the restored provider.
func (s *Service) Forget() {
	ctx, cancel := context.WithTimeout(context.Background(), reloadTimeout)
	defer cancel()

	err := s.Start(ctx)
	if err != nil {
		s.cfg.Log.Warn(ctx, "Reading the identity provider after a restore failed", keyError, err)
	}
}

// Remove removes the provider. Its users are signed out. Only local accounts
// sign in afterwards.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin's subject.
//
// Returns:
//   - error: [ErrNotSet], or a failed query or statement.
func (s *Service) Remove(ctx context.Context, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	current, found, err := s.load(ctx)
	if err != nil {
		return err
	}

	if !found {
		return ErrNotSet
	}

	err = s.cfg.Store.DeleteSetting(ctx, settingName)
	if err != nil {
		return wrap(err)
	}

	s.cfg.Live.Set(nil)

	err = s.cfg.Store.SignOutProviderUsers(ctx, s.cfg.Now())
	if err != nil {
		return wrap(err)
	}

	s.audit(ctx, actor, actionRemoved, current.Issuer)

	return nil
}

// Save sets or changes the provider. It checks the change and discovers its
// issuers first. A new issuer needs confirming. It signs out every user of
// the provider. Sign-in uses the change at once.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin's subject.
//   - change: the new provider.
//
// Returns:
//   - error: [ErrInvalid], [ErrConfirm], [ErrCheck], or a failed query or
//     statement.
func (s *Service) Save(ctx context.Context, actor string, change *Change) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	current, found, err := s.load(ctx)
	if err != nil {
		return err
	}

	next, err := s.next(change, &current, found)
	if err != nil {
		return err
	}

	newIssuer := found && current.Issuer != next.Issuer
	if newIssuer && !change.ConfirmIssuer {
		return ErrConfirm
	}

	err = s.apply(ctx, &next, actor)
	if err != nil {
		return err
	}

	if newIssuer {
		err = s.cfg.Store.SignOutProviderUsers(ctx, s.cfg.Now())
		if err != nil {
			return wrap(err)
		}
	}

	s.audit(ctx, actor, actionSaved, next.Issuer)

	return nil
}

// Start reads the provider and gives it to sign-in. It encrypts the client
// secret again when the seal key changed. Discovery waits for the first
// sign-in.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - error: a secret that cannot be decrypted or read, or a failed query
//     or statement.
func (s *Service) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	current, found, err := s.load(ctx)
	if err != nil {
		return err
	}

	if !found {
		s.cfg.Live.Set(nil)

		return nil
	}

	err = s.reseal(ctx, &current)
	if err != nil {
		return err
	}

	cfg, err := s.authConfig(ctx, &current)
	if err != nil {
		return err
	}

	s.cfg.Live.Set(&cfg)

	return nil
}

// apply discovers a provider's issuers, stores it, and gives it to sign-in.
//
// Parameters:
//   - ctx: cancellation.
//   - doc: the provider.
//   - actor: who set it.
//
// Returns:
//   - error: [ErrCheck], a secret that cannot be read, or a failed
//     statement.
func (s *Service) apply(ctx context.Context, doc *document, actor string) error {
	cfg, err := s.authConfig(ctx, doc)
	if err != nil {
		return err
	}

	err = s.cfg.Check(ctx, &cfg)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCheck, err)
	}

	err = s.put(ctx, doc, actor)
	if err != nil {
		return err
	}

	s.cfg.Live.Set(&cfg)

	return nil
}

// audit records an event. It logs a failure to record it.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who.
//   - action: what happened.
//   - detail: the issuer.
func (s *Service) audit(ctx context.Context, actor, action, detail string) {
	err := s.cfg.Store.Audit(ctx, store.Event{
		Time: s.cfg.Now(), ID: 0, Actor: actor, Action: action, Server: "", Detail: detail,
	})
	if err != nil {
		s.cfg.Log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}
}

// authConfig builds the authenticator's configuration with the client
// secret.
//
// Parameters:
//   - ctx: cancellation for reading Vault.
//   - doc: the provider.
//
// Returns:
//   - auth.Config: the configuration.
//   - error: a secret that cannot be decrypted or read.
func (s *Service) authConfig(ctx context.Context, doc *document) (auth.Config, error) {
	clientSecret, err := s.secretOf(ctx, doc)
	if err != nil {
		return auth.Config{}, err
	}

	cli := make([]auth.Client, 0, len(doc.CLI))
	for _, client := range doc.CLI {
		cli = append(cli, auth.Client{Issuer: client.Issuer, ID: client.ClientID, Secret: ""})
	}

	return auth.Config{
		Name:        doc.Name,
		Web:         auth.Client{Issuer: doc.Issuer, ID: doc.ClientID, Secret: clientSecret},
		RedirectURL: s.redirectURL(), CLI: cli,
		Roles: auth.Roles{Admins: doc.Roles.Admins, Operators: doc.Roles.Operators, Viewers: doc.Roles.Viewers},
	}, nil
}

// checkSecret checks that a new client secret has somewhere to go.
//
// Parameters:
//   - change: the change.
//
// Returns:
//   - error: [ErrInvalid] saying what to fix.
func (s *Service) checkSecret(change *Change) error {
	switch {
	case change.Secret != "" && change.SecretVault != nil:
		return invalid("give a client secret or a key in Vault, not both")
	case change.SecretVault != nil && s.cfg.Secrets == nil:
		return invalid("the client secret is in Vault, and gpsu has no vault block")
	case change.Secret != "" && s.cfg.Keys == nil:
		return invalid("encrypting the client secret needs a seal key")
	default:
		return nil
	}
}

// load reads the stored provider.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - document: the provider.
//   - bool: false without one.
//   - error: a failed query or a document that does not decode.
func (s *Service) load(ctx context.Context) (document, bool, error) {
	value, err := s.cfg.Store.Setting(ctx, settingName)
	if errors.Is(err, store.ErrNotFound) {
		return document{}, false, nil
	}

	if err != nil {
		return document{}, false, wrap(err)
	}

	var doc document

	err = json.Unmarshal([]byte(value), &doc)
	if err != nil {
		return document{}, false, fmt.Errorf("provider: decode: %w", err)
	}

	return doc, true, nil
}

// next checks a change and builds the provider it makes. The client secret
// is encrypted with the seal key or named in Vault. Without a new one, the
// current secret stays.
//
// Parameters:
//   - change: the change.
//   - current: the provider now.
//   - found: whether there is one.
//
// Returns:
//   - document: the new provider.
//   - error: [ErrInvalid].
func (s *Service) next(change *Change, current *document, found bool) (document, error) {
	doc, err := checked(change)
	if err != nil {
		return document{}, err
	}

	err = s.checkSecret(change)
	if err != nil {
		return document{}, err
	}

	switch {
	case change.SecretVault != nil:
		doc.SecretVault = change.SecretVault
	case change.Secret != "":
		doc.SealedSecret, doc.KeyID = s.cfg.Keys.Seal(change.Secret, sealLabel)
	case found && (current.SealedSecret != nil || current.SecretVault != nil):
		doc.SecretVault, doc.SealedSecret, doc.KeyID = current.SecretVault, current.SealedSecret, current.KeyID
	default:
		return document{}, invalid("enter the client secret or its key in Vault")
	}

	return doc, nil
}

// put stores the provider.
//
// Parameters:
//   - ctx: cancellation.
//   - doc: the provider.
//   - by: who changed it.
//
// Returns:
//   - error: a failed statement.
func (s *Service) put(ctx context.Context, doc *document, by string) error {
	value, _ := json.Marshal(doc)

	return wrap(s.cfg.Store.PutSetting(ctx, settingName, string(value), s.cfg.Now(), by))
}

// redirectURL returns the web client's callback.
//
// Returns:
//   - string: the callback under the public URL.
func (s *Service) redirectURL() string {
	return s.cfg.PublicURL + config.CallbackPath
}

// reseal encrypts the client secret again under the current seal key. A key
// that was rotated then stops being needed.
//
// Parameters:
//   - ctx: cancellation.
//   - doc: the provider. Its secret is encrypted again in place.
//
// Returns:
//   - error: a secret that cannot be decrypted, or a failed statement.
func (s *Service) reseal(ctx context.Context, doc *document) error {
	if doc.SealedSecret == nil || s.cfg.Keys == nil || doc.KeyID == s.cfg.Keys.Current() {
		return nil
	}

	plain, err := s.cfg.Keys.Open(doc.KeyID, doc.SealedSecret, sealLabel)
	if err != nil {
		return fmt.Errorf("provider: decrypt the client secret: %w", err)
	}

	doc.SealedSecret, doc.KeyID = s.cfg.Keys.Seal(plain, sealLabel)

	return s.put(ctx, doc, store.ActorDaemon)
}

// secretOf returns the web client's secret.
//
// Parameters:
//   - ctx: cancellation for reading Vault.
//   - doc: the provider.
//
// Returns:
//   - secret.Secret: the secret.
//   - error: a secret that cannot be decrypted or read.
func (s *Service) secretOf(ctx context.Context, doc *document) (secret.Secret, error) {
	switch {
	case doc.SecretVault != nil && s.cfg.Secrets == nil:
		return "", invalid("the client secret is in Vault, and gpsu has no vault block")
	case doc.SecretVault != nil:
		value, err := s.cfg.Secrets.Secret(doc.SecretVault.Ref()).Resolve(ctx)
		if err != nil {
			return "", fmt.Errorf("provider: read the client secret from Vault: %w", err)
		}

		return value, nil
	case s.cfg.Keys == nil:
		return "", invalid("decrypting the client secret needs the seal key")
	default:
		value, err := s.cfg.Keys.Open(doc.KeyID, doc.SealedSecret, sealLabel)
		if err != nil {
			return "", fmt.Errorf("provider: decrypt the client secret: %w", err)
		}

		return value, nil
	}
}

// wrap prefixes a store error with the package's name.
//
// Parameters:
//   - err: the error, or nil.
//
// Returns:
//   - error: the wrapped error, or nil.
func wrap(err error) error {
	if err == nil {
		return nil
	}

	return fmt.Errorf("provider: %w", err)
}
