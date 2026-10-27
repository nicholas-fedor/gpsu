// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package factors

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// PasskeyStore keeps the passkeys. [store.Store] implements it.
type PasskeyStore interface {
	// AccountPasskeys returns an account's passkeys.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//
	// Returns:
	//   - []store.Passkey: the passkeys, oldest first.
	//   - error: a failed query.
	AccountPasskeys(ctx context.Context, subject string) ([]store.Passkey, error)

	// AddPasskey adds a passkey and replaces the recovery codes when new
	// ones are given.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - passkey: the passkey.
	//   - codes: the SHA-256 of each new recovery code, or nil.
	//
	// Returns:
	//   - error: a failed statement.
	AddPasskey(ctx context.Context, passkey *store.Passkey, codes [][]byte) error

	// DeletePasskey deletes one of an account's passkeys.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - id: the credential ID.
	//
	// Returns:
	//   - error: [store.ErrNotFound], or a failed statement.
	DeletePasskey(ctx context.Context, subject string, id []byte) error

	// PasskeyHandle returns an account's WebAuthn user handle. It keeps the
	// fresh one when the account has none.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - fresh: the handle to keep when the account has none.
	//
	// Returns:
	//   - []byte: the account's handle.
	//   - error: a failed statement or query.
	PasskeyHandle(ctx context.Context, subject string, fresh []byte) ([]byte, error)

	// Passkeys returns every passkey.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - []store.Passkey: the passkeys.
	//   - error: a failed query.
	Passkeys(ctx context.Context) ([]store.Passkey, error)

	// RenamePasskey renames one of an account's passkeys.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - subject: the account's user.
	//   - id: the credential ID.
	//   - name: the new name.
	//
	// Returns:
	//   - error: [store.ErrNotFound], or a failed statement.
	RenamePasskey(ctx context.Context, subject string, id []byte, name string) error

	// ResealPasskey replaces a passkey's encrypted credential record.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - id: the credential ID.
	//   - keyID: the key that encrypted the new copy.
	//   - sealed: the new copy.
	//   - used: when it signed in, or zero.
	//
	// Returns:
	//   - error: a failed statement.
	ResealPasskey(ctx context.Context, id []byte, keyID string, sealed []byte, used time.Time) error

	// SubjectOfHandle returns the account a WebAuthn user handle belongs to.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - handle: the user handle.
	//
	// Returns:
	//   - string: the account's user.
	//   - bool: false for a handle no account has.
	//   - error: a failed query.
	SubjectOfHandle(ctx context.Context, handle []byte) (string, bool, error)
}

// Ceremony is the start of one WebAuthn ceremony.
type Ceremony struct {
	// Options are what the browser's WebAuthn call takes, as JSON.
	Options []byte

	// Session is what the matching finish checks, as JSON. The server keeps
	// it. It never reaches the browser.
	Session []byte
}

// Passkey is one of an account's passkeys as the account pages show it.
type Passkey struct {
	// Added is when it was added.
	Added time.Time

	// LastUsed is when it last signed in, or zero.
	LastUsed time.Time

	// Name is what the user calls it.
	Name string

	// ID is the credential ID.
	ID []byte
}

// passkeyUser is a local account as WebAuthn sees it.
type passkeyUser struct {
	// subject is the account's user.
	subject string

	// name names the account in the authenticator, such as its username.
	name string

	// handle is the account's WebAuthn user handle.
	handle []byte

	// credentials are the account's passkeys.
	credentials []webauthn.Credential
}

// Passkey settings and audit actions.
const (
	// handleBytes is how long a WebAuthn user handle is. WebAuthn Level 3
	// §5.4.3 allows up to 64 bytes and recommends random ones.
	handleBytes = 64

	// ceremonyTimeout is how long a passkey ceremony may take.
	ceremonyTimeout = 5 * time.Minute

	// maxPasskeyName is the longest name of a passkey, in characters.
	maxPasskeyName = 64

	// passkeyLabel binds a passkey's encrypted credential to its account.
	passkeyLabel = "passkey:"

	// actionPasskeyAdded records a passkey added.
	actionPasskeyAdded = "passkey-added"

	// actionPasskeyRemoved records a passkey removed.
	actionPasskeyRemoved = "passkey-removed"
)

// Passkey errors.
var (
	// ErrNoPasskeys reports passkeys gpsu cannot offer. They need a seal key
	// and a public URL whose host is a name, not an IP address.
	ErrNoPasskeys = errors.New("factors: passkeys need a seal key and a public URL with a host name")

	// ErrPasskey reports a passkey that was refused.
	ErrPasskey = errors.New("factors: the passkey was refused")

	// ErrPasskeyName reports a passkey name that is empty or too long.
	ErrPasskeyName = errors.New("factors: a passkey's name is 1 to 64 characters")
)

// AddPasskey adds the passkey a registration made. The account's first
// second factor also brings its recovery codes.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - name: what the user calls the passkey.
//   - session: the ceremony's session from [Service.BeginPasskey].
//   - response: the browser's registration response, as JSON.
//
// Returns:
//   - []secret.Secret: new recovery codes, or nil when the account keeps
//     its own.
//   - error: [ErrNoPasskeys], [ErrPasskeyName], [ErrPasskey], or a failed
//     query or statement.
func (s *Service) AddPasskey(
	ctx context.Context, subject, name string, session, response []byte,
) ([]secret.Secret, error) {
	name, err := passkeyName(name)
	if err != nil {
		return nil, err
	}

	user, err := s.passkeyUser(ctx, subject, "")
	if err != nil {
		return nil, err
	}

	data, err := sessionOf(session)
	if err != nil {
		return nil, err
	}

	parsed, err := protocol.ParseCredentialCreationResponseBytes(response)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPasskey, err)
	}

	credential, err := s.relying.CreateCredential(user, data, parsed)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPasskey, err)
	}

	return s.keepPasskey(ctx, subject, name, credential)
}

// BeginPasskey starts registering a passkey. The passkey keeps the account
// on the authenticator. It signs in with the authenticator's PIN or
// biometric.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - account: names the account in the authenticator, such as its
//     username.
//
// Returns:
//   - Ceremony: the options and the session.
//   - error: [ErrNoPasskeys], or a failed query or statement.
func (s *Service) BeginPasskey(ctx context.Context, subject, account string) (Ceremony, error) {
	user, err := s.passkeyUser(ctx, subject, account)
	if err != nil {
		return Ceremony{}, err
	}

	excluded := make([]protocol.CredentialDescriptor, 0, len(user.credentials))
	for i := range user.credentials {
		excluded = append(excluded, user.credentials[i].Descriptor())
	}

	creation, session, err := s.relying.BeginRegistration(user,
		webauthn.WithExclusions(excluded),
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			AuthenticatorAttachment: "", RequireResidentKey: new(true),
			ResidentKey: protocol.ResidentKeyRequirementRequired, UserVerification: protocol.VerificationRequired,
		}))
	if err != nil {
		return Ceremony{}, fmt.Errorf("factors: begin a passkey: %w", err)
	}

	return ceremonyOf(creation.Response, session)
}

// BeginPasskeySignIn starts a sign-in with any account's passkey. The
// authenticator's PIN or biometric is required. The passkey is then both
// factors.
//
// Returns:
//   - Ceremony: the options and the session.
//   - error: [ErrNoPasskeys].
func (s *Service) BeginPasskeySignIn() (Ceremony, error) {
	if !s.PasskeysAvailable() {
		return Ceremony{}, ErrNoPasskeys
	}

	assertion, session, err := s.relying.BeginDiscoverableLogin(
		webauthn.WithUserVerification(protocol.VerificationRequired),
	)
	if err != nil {
		return Ceremony{}, fmt.Errorf("factors: begin a passkey sign-in: %w", err)
	}

	return ceremonyOf(assertion.Response, session)
}

// BeginPasskeyStep starts using one of an account's passkeys as the second
// step after its password.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//
// Returns:
//   - Ceremony: the options and the session.
//   - error: [ErrNoPasskeys], [ErrPasskey] for an account without one, or a
//     failed query.
func (s *Service) BeginPasskeyStep(ctx context.Context, subject string) (Ceremony, error) {
	user, err := s.passkeyUser(ctx, subject, "")
	if err != nil {
		return Ceremony{}, err
	}

	if len(user.credentials) == 0 {
		return Ceremony{}, ErrPasskey
	}

	assertion, session, err := s.relying.BeginLogin(user,
		webauthn.WithUserVerification(protocol.VerificationPreferred))
	if err != nil {
		return Ceremony{}, fmt.Errorf("factors: begin a passkey step: %w", err)
	}

	return ceremonyOf(assertion.Response, session)
}

// FinishPasskeySignIn checks a sign-in with a passkey. It returns the
// account the passkey belongs to.
//
// Parameters:
//   - ctx: cancellation.
//   - session: the ceremony's session from [Service.BeginPasskeySignIn].
//   - response: the browser's sign-in response, as JSON.
//
// Returns:
//   - string: the account's user.
//   - error: [ErrNoPasskeys], [ErrPasskey], or a failed query or statement.
func (s *Service) FinishPasskeySignIn(ctx context.Context, session, response []byte) (string, error) {
	if !s.PasskeysAvailable() {
		return "", ErrNoPasskeys
	}

	data, parsed, err := assertionOf(session, response)
	if err != nil {
		return "", err
	}

	found, credential, err := s.relying.ValidatePasskeyLogin(func(_, handle []byte) (webauthn.User, error) {
		subject, known, lookupErr := s.cfg.Passkeys.SubjectOfHandle(ctx, handle)
		if lookupErr != nil || !known {
			return nil, errors.Join(ErrPasskey, lookupErr)
		}

		return s.passkeyUser(ctx, subject, "")
	}, data, parsed)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrPasskey, err)
	}

	user, ok := found.(*passkeyUser)
	if !ok {
		return "", ErrPasskey
	}

	return user.subject, s.usedPasskey(ctx, user.subject, credential)
}

// FinishPasskeyStep checks a passkey used as the second step after the
// account's password.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - session: the ceremony's session from [Service.BeginPasskeyStep].
//   - response: the browser's sign-in response, as JSON.
//
// Returns:
//   - error: [ErrNoPasskeys], [ErrPasskey], or a failed query or statement.
func (s *Service) FinishPasskeyStep(ctx context.Context, subject string, session, response []byte) error {
	user, err := s.passkeyUser(ctx, subject, "")
	if err != nil {
		return err
	}

	data, parsed, err := assertionOf(session, response)
	if err != nil {
		return err
	}

	credential, err := s.relying.ValidateLogin(user, data, parsed)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrPasskey, err)
	}

	return s.usedPasskey(ctx, subject, credential)
}

// Passkeys returns an account's passkeys.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//
// Returns:
//   - []Passkey: the passkeys, oldest first.
//   - error: a failed query.
func (s *Service) Passkeys(ctx context.Context, subject string) ([]Passkey, error) {
	stored, err := s.cfg.Passkeys.AccountPasskeys(ctx, subject)
	if err != nil {
		return nil, wrap(err)
	}

	passkeys := make([]Passkey, 0, len(stored))
	for i := range stored {
		passkeys = append(passkeys, Passkey{
			Added: stored[i].Created, LastUsed: stored[i].LastUsed, Name: stored[i].Name, ID: stored[i].ID,
		})
	}

	return passkeys, nil
}

// PasskeysAvailable reports whether gpsu can offer passkeys. They need a
// seal key and a public URL whose host is a name.
//
// Returns:
//   - bool: true when it can.
func (s *Service) PasskeysAvailable() bool {
	return s.cfg.Keys != nil && s.relying != nil
}

// RemovePasskey removes one of an account's passkeys. The recovery codes go
// too once the account has no app and no passkey.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who removes it.
//   - subject: the account's user.
//   - id: the credential ID.
//
// Returns:
//   - error: [store.ErrNotFound] for a passkey the account lacks, or a failed
//     statement.
func (s *Service) RemovePasskey(ctx context.Context, actor, subject string, id []byte) error {
	err := s.cfg.Passkeys.DeletePasskey(ctx, subject, id)
	if err != nil {
		return wrap(err)
	}

	s.audit(ctx, actor, actionPasskeyRemoved, subject)

	return nil
}

// RenamePasskey renames one of an account's passkeys.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - id: the credential ID.
//   - name: the new name.
//
// Returns:
//   - error: [ErrPasskeyName], [store.ErrNotFound], or a failed statement.
func (s *Service) RenamePasskey(ctx context.Context, subject string, id []byte, name string) error {
	name, err := passkeyName(name)
	if err != nil {
		return err
	}

	return wrap(s.cfg.Passkeys.RenamePasskey(ctx, subject, id, name))
}

// keepPasskey encrypts a new passkey's credential and keeps it. It makes
// recovery codes for an account without any.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - name: the passkey's name.
//   - credential: the credential record.
//
// Returns:
//   - []secret.Secret: new recovery codes, or nil.
//   - error: a failed query or statement.
func (s *Service) keepPasskey(
	ctx context.Context, subject, name string, credential *webauthn.Credential,
) ([]secret.Secret, error) {
	left, err := s.cfg.Codes.RecoveryCodesLeft(ctx, subject)
	if err != nil {
		return nil, wrap(err)
	}

	var (
		codes  []secret.Secret
		hashes [][]byte
	)

	if left == 0 {
		codes, hashes = newRecoveryCodes()
	}

	sealed, keyID := s.sealPasskey(subject, credential)

	err = s.cfg.Passkeys.AddPasskey(ctx, &store.Passkey{
		Created: s.cfg.Now(), LastUsed: time.Time{}, Subject: subject, Name: name, KeyID: keyID, ID: credential.ID,
		SealedCredential: sealed,
	}, hashes)
	if err != nil {
		return nil, wrap(err)
	}

	s.audit(ctx, subject, actionPasskeyAdded, subject)

	return codes, nil
}

// passkeyUser loads an account as WebAuthn sees it. An account gets its
// random user handle the first time.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - account: names the account in the authenticator, or "".
//
// Returns:
//   - *passkeyUser: the account.
//   - error: [ErrNoPasskeys], or a failed query, statement, or decryption.
func (s *Service) passkeyUser(ctx context.Context, subject, account string) (*passkeyUser, error) {
	if !s.PasskeysAvailable() {
		return nil, ErrNoPasskeys
	}

	var fresh [handleBytes]byte

	_, _ = rand.Read(fresh[:])

	handle, err := s.cfg.Passkeys.PasskeyHandle(ctx, subject, fresh[:])
	if err != nil {
		return nil, wrap(err)
	}

	stored, err := s.cfg.Passkeys.AccountPasskeys(ctx, subject)
	if err != nil {
		return nil, wrap(err)
	}

	user := &passkeyUser{
		subject: subject, name: account, handle: handle, credentials: make([]webauthn.Credential, 0, len(stored)),
	}

	for i := range stored {
		credential, err := s.openPasskey(&stored[i])
		if err != nil {
			return nil, err
		}

		user.credentials = append(user.credentials, credential)
	}

	return user, nil
}

// openPasskey decrypts a passkey's credential record.
//
// Parameters:
//   - passkey: the stored passkey.
//
// Returns:
//   - webauthn.Credential: the credential record.
//   - error: a credential that does not decrypt or decode.
func (s *Service) openPasskey(passkey *store.Passkey) (webauthn.Credential, error) {
	plain, err := s.cfg.Keys.Open(passkey.KeyID, passkey.SealedCredential, passkeyLabel+passkey.Subject)
	if err != nil {
		return webauthn.Credential{}, fmt.Errorf("factors: decrypt a passkey: %w", err)
	}

	var credential webauthn.Credential

	err = json.Unmarshal([]byte(plain.Reveal()), &credential)
	if err != nil {
		return webauthn.Credential{}, fmt.Errorf("factors: read a passkey: %w", err)
	}

	return credential, nil
}

// sealPasskey encrypts a credential record with the current seal key.
//
// Parameters:
//   - subject: the account's user.
//   - credential: the credential record.
//
// Returns:
//   - []byte: the encrypted record.
//   - string: the key that encrypted it.
func (s *Service) sealPasskey(subject string, credential *webauthn.Credential) ([]byte, string) {
	plain, _ := json.Marshal(credential)

	return s.cfg.Keys.Seal(secret.Secret(plain), passkeyLabel+subject)
}

// usedPasskey keeps a passkey's credential after a sign-in. A sign count
// that went backwards means a cloned authenticator. That sign-in is
// refused.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the account's user.
//   - credential: the credential record after the sign-in.
//
// Returns:
//   - error: [ErrPasskey] for a cloned authenticator, or a failed statement.
func (s *Service) usedPasskey(ctx context.Context, subject string, credential *webauthn.Credential) error {
	if credential.Authenticator.CloneWarning {
		return fmt.Errorf("%w: its sign count went backwards", ErrPasskey)
	}

	sealed, keyID := s.sealPasskey(subject, credential)

	return wrap(s.cfg.Passkeys.ResealPasskey(ctx, credential.ID, keyID, sealed, s.cfg.Now()))
}

// WebAuthnCredentials returns the account's passkeys.
//
// Returns:
//   - []webauthn.Credential: the credential records.
func (u *passkeyUser) WebAuthnCredentials() []webauthn.Credential {
	return u.credentials
}

// WebAuthnDisplayName names the account in the authenticator.
//
// Returns:
//   - string: the name.
func (u *passkeyUser) WebAuthnDisplayName() string {
	return u.name
}

// WebAuthnID returns the account's user handle.
//
// Returns:
//   - []byte: the handle.
func (u *passkeyUser) WebAuthnID() []byte {
	return u.handle
}

// WebAuthnName names the account in the authenticator.
//
// Returns:
//   - string: the name.
func (u *passkeyUser) WebAuthnName() string {
	return u.name
}

// relyingPartyOf sets up WebAuthn for the URL users reach gpsu at.
//
// Parameters:
//   - site: the URL, or nil.
//
// Returns:
//   - *webauthn.WebAuthn: WebAuthn, or nil when the URL's host is missing
//     or an IP address. WebAuthn Level 3 §5.1.4 needs a host name.
func relyingPartyOf(site *url.URL) *webauthn.WebAuthn {
	if site == nil || site.Hostname() == "" || net.ParseIP(site.Hostname()) != nil {
		return nil
	}

	timeout := webauthn.TimeoutConfig{Enforce: true, Timeout: ceremonyTimeout, TimeoutUVD: ceremonyTimeout}

	relying, err := webauthn.New(&webauthn.Config{
		RPID: site.Hostname(), RPDisplayName: issuer, RPOrigins: []string{site.Scheme + "://" + site.Host},
		Timeouts: webauthn.TimeoutsConfig{Login: timeout, Registration: timeout},
	})
	if err != nil {
		return nil
	}

	return relying
}

// assertionOf reads a sign-in ceremony's session and the browser's
// response.
//
// Parameters:
//   - session: the session, as JSON.
//   - response: the response, as JSON.
//
// Returns:
//   - webauthn.SessionData: the session.
//   - *protocol.ParsedCredentialAssertionData: the response.
//   - error: [ErrPasskey] for either one that does not read.
func assertionOf(
	session, response []byte,
) (webauthn.SessionData, *protocol.ParsedCredentialAssertionData, error) {
	data, err := sessionOf(session)
	if err != nil {
		return webauthn.SessionData{}, nil, err
	}

	parsed, err := protocol.ParseCredentialRequestResponseBytes(response)
	if err != nil {
		return webauthn.SessionData{}, nil, fmt.Errorf("%w: %w", ErrPasskey, err)
	}

	return data, parsed, nil
}

// ceremonyOf encodes a ceremony's options and session.
//
// Parameters:
//   - options: the options the browser takes.
//   - session: the session the server keeps.
//
// Returns:
//   - Ceremony: both as JSON.
//   - error: a failure to encode.
func ceremonyOf(options any, session *webauthn.SessionData) (Ceremony, error) {
	encoded, err := json.Marshal(options)
	if err != nil {
		return Ceremony{}, fmt.Errorf("factors: encode the options: %w", err)
	}

	kept, err := json.Marshal(session)
	if err != nil {
		return Ceremony{}, fmt.Errorf("factors: encode the session: %w", err)
	}

	return Ceremony{Options: encoded, Session: kept}, nil
}

// passkeyName checks a passkey's name.
//
// Parameters:
//   - name: the name as typed.
//
// Returns:
//   - string: the name without surrounding space.
//   - error: [ErrPasskeyName] for one that is empty or too long.
func passkeyName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxPasskeyName {
		return "", ErrPasskeyName
	}

	return name, nil
}

// sessionOf reads a ceremony's session.
//
// Parameters:
//   - session: the session, as JSON.
//
// Returns:
//   - webauthn.SessionData: the session.
//   - error: [ErrPasskey] for a session that does not read.
func sessionOf(session []byte) (webauthn.SessionData, error) {
	var data webauthn.SessionData

	err := json.Unmarshal(session, &data)
	if err != nil {
		return webauthn.SessionData{}, fmt.Errorf("%w: the ceremony's session: %w", ErrPasskey, err)
	}

	return data, nil
}
