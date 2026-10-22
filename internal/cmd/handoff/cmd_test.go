// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package handoff

import (
	"bytes"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/handoff"
	"github.com/nicholas-fedor/gpsu/internal/handoff/mocks"
	"github.com/nicholas-fedor/gpsu/internal/ipmi/lanplus"
	"github.com/nicholas-fedor/gpsu/internal/settings/config"
)

// errRefused stands in for a refused command.
var errRefused = errors.New("refused")

// env is the environment the command tests resolve against.
//
// Parameters:
//   - key: the variable name.
//
// Returns:
//   - string: the value.
//   - bool: whether it is set.
func env(key string) (string, bool) {
	value, ok := map[string]string{
		config.EnvBMCHost: "idrac.example", config.EnvBMCUsername: "gpsu", config.EnvBMCPassword: "calvin",
	}[key]

	return value, ok
}

// TestHandoffCommand covers the resolved settings reaching the handoffer and
// the result reaching stdout.
func TestHandoffCommand(t *testing.T) {
	t.Parallel()

	var out, want bytes.Buffer

	handoffer := mocks.NewMockHandoffer(t)
	handoffer.EXPECT().
		Handoff(mock.Anything, mock.MatchedBy(func(cfg lanplus.Config) bool { return cfg.Address == "idrac.example" })).
		Return(handoff.Result{Address: "idrac.example"}, nil)

	command := NewCommand(t.Context(), &out, handoffer, env, nil)
	command.SetArgs(nil)

	require.NoError(t, command.ExecuteContext(t.Context()))
	require.NoError(t, handoff.Write(&want, handoff.Result{Address: "idrac.example"}))
	assert.Equal(t, want.String(), out.String())
}

// TestHandoffCommandErrors covers an invalid setting and a failed handoff. An
// invalid setting never reaches the handoffer. A failed handoff names the BMC.
func TestHandoffCommandErrors(t *testing.T) {
	t.Parallel()

	command := NewCommand(t.Context(), &bytes.Buffer{}, mocks.NewMockHandoffer(t), env, nil)
	command.SetArgs([]string{"--cipher-suites", "1"})
	command.SilenceErrors, command.SilenceUsage = true, true
	require.ErrorIs(t, command.ExecuteContext(t.Context()), config.ErrInvalidSetting)

	handoffer := mocks.NewMockHandoffer(t)
	handoffer.EXPECT().Handoff(mock.Anything, mock.Anything).Return(handoff.Result{}, errRefused)

	command = NewCommand(t.Context(), &bytes.Buffer{}, handoffer, env, nil)
	command.SetArgs(nil)
	command.SilenceErrors, command.SilenceUsage = true, true

	err := command.ExecuteContext(t.Context())
	require.ErrorIs(t, err, errRefused)
	assert.Contains(t, err.Error(), "handoff idrac.example")
}
