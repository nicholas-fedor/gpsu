// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package refusal

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Sentinels the tests refuse with.
var (
	// errInvalid is a domain's kind of refusal.
	errInvalid = errors.New("domain: invalid")

	// errMissing is a more specific error a reason wraps.
	errMissing = errors.New("missing")

	// errOuter is a second domain that passes a refusal on.
	errOuter = errors.New("outer: invalid")
)

// TestNewf covers a refusal's text and what it matches. Its text keeps the
// kind's. errors.Is matches the kind and what the reason wraps.
func TestNewf(t *testing.T) {
	t.Parallel()

	err := Newf(errInvalid, "template: %w", errMissing)

	assert.Equal(t, "domain: invalid: template: missing", err.Error())
	require.ErrorIs(t, err, errInvalid)
	require.ErrorIs(t, err, errMissing)
}

// TestWrap covers a refusal with a failure behind it. Its reason leaves the
// failure out. Its text keeps it for the log. errors.Is matches it.
func TestWrap(t *testing.T) {
	t.Parallel()

	err := fmt.Errorf("remove: %w", Wrap(errInvalid, "the BMC didn't answer", errMissing))

	reason, ok := Reason(err)
	require.True(t, ok)
	assert.Equal(t, "the BMC didn't answer", reason)
	assert.Equal(t, "remove: domain: invalid: the BMC didn't answer: missing", err.Error())
	require.ErrorIs(t, err, errMissing)
	require.ErrorIs(t, err, errInvalid)
}

// TestReason covers finding the reason. It is found however deep the
// refusal is wrapped. An error without one has none.
func TestReason(t *testing.T) {
	t.Parallel()

	inner := Newf(errInvalid, "template: %w", errMissing)

	for name, err := range map[string]error{
		"as is":   inner,
		"wrapped": fmt.Errorf("%w: %w", errOuter, inner),
		"deeper":  fmt.Errorf("save r730xd: %w", fmt.Errorf("%w: %w", errOuter, inner)),
	} {
		reason, ok := Reason(err)
		require.True(t, ok, name)
		assert.Equal(t, "template: missing", reason, name)

		assert.Equal(t, "Template: missing.", Sentence(err), name)
	}

	_, ok := Reason(fmt.Errorf("%w: plain", errInvalid))
	assert.False(t, ok, "an error made without Newf holds no refusal")

	assert.Empty(t, Sentence(errMissing))
}

// TestReasonSeveral covers an error that joins refusals at several depths. Each
// one reads as its own sentence without its kind. An error that is no refusal
// isn't shown.
func TestReasonSeveral(t *testing.T) {
	t.Parallel()

	first := fmt.Errorf("limits: %w", Newf(errInvalid, "the minimum is too high"))
	nested := errors.Join(Newf(errInvalid, "pick a sensor."), Newf(errInvalid, "enter a host"))
	err := fmt.Errorf("%w: %w", errOuter, errors.Join(first, errMissing, nil, nested))

	reason, ok := Reason(err)
	require.True(t, ok)
	assert.Equal(t, "The minimum is too high. Pick a sensor. Enter a host.", reason)
	assert.Equal(t, reason, Sentence(err))

	one, ok := Reason(errors.Join(errMissing, first))
	require.True(t, ok)
	assert.Equal(t, "the minimum is too high", one, "one reason reads as it is")
}

// TestSentenceAccented covers a reason that starts with an accented letter. The
// letter is capitalized whole, on its own and among several reasons.
func TestSentenceAccented(t *testing.T) {
	t.Parallel()

	accented := Newf(errInvalid, "échec")
	assert.Equal(t, "Échec.", Sentence(accented))

	reason, ok := Reason(errors.Join(accented, Newf(errInvalid, "pick a sensor")))
	require.True(t, ok)
	assert.Equal(t, "Échec. Pick a sensor.", reason)
}

// TestSentenceEndsOnce covers a reason that already ends with a period. The
// sentence keeps one.
func TestSentenceEndsOnce(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "Its template doesn't exist.", Sentence(Newf(errInvalid, "Its template doesn't exist.")))
	assert.Empty(t, Sentence(Newf(errInvalid, "")), "an empty reason makes no sentence")
}

// TestSentenceProductName covers a reason that starts with gpsu's name. The name
// stays in lowercase.
func TestSentenceProductName(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "gpsu's log has the cause.", Sentence(Newf(errInvalid, "gpsu's log has the cause.")))
}
