// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Token is a personal API token as its owner sees it. Its secret is never
// shown after creation.
type Token struct {
	// Created is when it was created.
	Created time.Time `json:"created"`

	// Expires is when it ends.
	Expires time.Time `json:"expires"`

	// LastUsed is when it was last used, or nil for never.
	LastUsed *time.Time `json:"lastUsed"`

	// ID identifies it.
	ID string `json:"id"`

	// Name is what its owner called it.
	Name string `json:"name"`
}

// Token limits and format.
const (
	// TokenPrefix starts every personal API token. It tells the token apart from
	// an identity provider's token. That token is a JWT.
	TokenPrefix = "gpsu_"

	// MaxTokenLifetime is the longest a token may last.
	MaxTokenLifetime = 366 * 24 * time.Hour

	// maxTokenName is the longest a token's name may be in characters.
	maxTokenName = 100

	// tokenIDLength is how many characters of a random identifier make a
	// token's ID: 80 bits.
	tokenIDLength = 16
)

// CreateToken creates a personal API token for a user.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the token's owner.
//   - name: what the owner calls it.
//   - lifetime: how long it lasts up to [MaxTokenLifetime].
//
// Returns:
//   - Token: the token.
//   - string: its secret. The secret is the whole token. It is shown only now.
//   - error: [ErrInvalid] for a bad name or lifetime, or a failed statement.
func (s *Service) CreateToken(
	ctx context.Context, subject, name string, lifetime time.Duration,
) (Token, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxTokenName {
		return Token{}, "", refusal.Newf(ErrInvalid, "name must be 1 to %d characters", maxTokenName)
	}

	if lifetime <= 0 || lifetime > MaxTokenLifetime {
		return Token{}, "", refusal.Newf(ErrInvalid, "lifetime must be positive and at most %s", MaxTokenLifetime)
	}

	now := s.cfg.Now()
	id, secret := rand.Text()[:tokenIDLength], rand.Text()
	hash := sha256.Sum256([]byte(secret))

	stored := store.Token{
		Created: now, Expires: now.Add(lifetime), LastUsed: time.Time{}, ID: id, Subject: subject, Name: name,
		SecretHash: hash[:],
	}

	err := s.cfg.Store.CreateToken(ctx, &stored)
	if err != nil {
		return Token{}, "", fmt.Errorf("users: %w", err)
	}

	s.audit(ctx, subject, actionTokenCreated, subject, id+" "+name)

	return tokenOf(&stored), TokenPrefix + id + "_" + secret, nil
}

// DeleteToken deletes one of a user's tokens.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: who deletes it.
//   - subject: the token's owner.
//   - id: the token.
//
// Returns:
//   - error: [ErrOwnerProtected] for the owner's token deleted by someone
//     else, [ErrNotFound] for a token that is not the user's, or a failed
//     statement.
func (s *Service) DeleteToken(ctx context.Context, actor, subject, id string) error {
	err := s.guardOwner(ctx, actor, subject)
	if err != nil {
		return err
	}

	stored, found, err := s.cfg.Store.Token(ctx, id)
	if err != nil {
		return fmt.Errorf("users: %w", err)
	}

	if !found || stored.Subject != subject {
		return ErrNotFound
	}

	err = s.cfg.Store.DeleteToken(ctx, id)
	if err != nil {
		return mapStoreError(err)
	}

	s.audit(ctx, actor, actionTokenDeleted, subject, id+" "+stored.Name)

	return nil
}

// Token decides a request that carries a personal API token.
//
// Parameters:
//   - ctx: cancellation.
//   - raw: the token.
//
// Returns:
//   - Caller: the token's owner.
//   - error: [ErrSignedOut], [ErrNoAccess], or a failed query.
//     [ErrSignedOut] covers a token that is unknown, wrong, or expired. It
//     also covers a token that a sign-out everywhere ended.
func (s *Service) Token(ctx context.Context, raw string) (Caller, error) {
	id, secret, ok := strings.Cut(strings.TrimPrefix(raw, TokenPrefix), "_")
	if !ok || !strings.HasPrefix(raw, TokenPrefix) {
		return Caller{}, ErrSignedOut
	}

	stored, err := s.storedToken(ctx, id, secret)
	if err != nil {
		return Caller{}, err
	}

	user, err := s.allowed(ctx, stored.Subject)
	if err != nil {
		return Caller{}, err
	}

	owner, _, err := s.cfg.Store.User(ctx, stored.Subject)
	if err != nil {
		return Caller{}, fmt.Errorf("users: %w", err)
	}

	if !owner.NotBefore.IsZero() && !stored.Created.After(owner.NotBefore) {
		return Caller{}, ErrSignedOut
	}

	err = s.cfg.Store.TouchToken(ctx, id, s.cfg.Now())
	if err != nil {
		return Caller{}, fmt.Errorf("users: %w", err)
	}

	return s.withAccess(ctx, &Caller{
		Access: access.Policy{}, User: user, Via: ViaToken, LoginID: "", TokenID: id, ReadOnly: false,
	})
}

// Tokens returns a user's tokens.
//
// Parameters:
//   - ctx: cancellation.
//   - subject: the user.
//
// Returns:
//   - []Token: the tokens, newest first.
//   - error: a failed query.
func (s *Service) Tokens(ctx context.Context, subject string) ([]Token, error) {
	stored, err := s.cfg.Store.Tokens(ctx, subject, s.cfg.Now())
	if err != nil {
		return nil, fmt.Errorf("users: %w", err)
	}

	tokens := make([]Token, 0, len(stored))
	for i := range stored {
		tokens = append(tokens, tokenOf(&stored[i]))
	}

	return tokens, nil
}

// storedToken returns the token whose secret matches and has not expired.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the token's ID.
//   - secret: the token's secret.
//
// Returns:
//   - store.Token: the token.
//   - error: [ErrSignedOut] or a failed query. [ErrSignedOut] covers an
//     unknown, wrong, or expired token.
func (s *Service) storedToken(ctx context.Context, id, secret string) (store.Token, error) {
	stored, found, err := s.cfg.Store.Token(ctx, id)
	if err != nil {
		return store.Token{}, fmt.Errorf("users: %w", err)
	}

	hash := sha256.Sum256([]byte(secret))
	if !found || subtle.ConstantTimeCompare(hash[:], stored.SecretHash) != 1 || !s.cfg.Now().Before(stored.Expires) {
		return store.Token{}, ErrSignedOut
	}

	return stored, nil
}

// tokenOf converts a stored token. It leaves out the hash.
//
// Parameters:
//   - stored: the stored token.
//
// Returns:
//   - Token: the token.
func tokenOf(stored *store.Token) Token {
	token := Token{
		Created: stored.Created, Expires: stored.Expires, LastUsed: nil, ID: stored.ID, Name: stored.Name,
	}

	if !stored.LastUsed.IsZero() {
		token.LastUsed = &stored.LastUsed
	}

	return token
}
