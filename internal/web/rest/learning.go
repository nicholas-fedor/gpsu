// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/learn"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
)

// Learning keeps the learning settings. [learn.Learner] implements it.
type Learning interface {
	// SaveSettings replaces the learning settings.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin's subject.
	//   - settings: the settings.
	//
	// Returns:
	//   - error: [learn.ErrInvalidSettings], or a failed statement.
	SaveSettings(ctx context.Context, actor string, settings learn.Settings) error

	// Settings returns the learning settings in force.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - learn.Settings: the settings.
	//   - error: a failed query.
	Settings(ctx context.Context) (learn.Settings, error)
}

// registerLearning installs the routes of the learning settings.
//
// Parameters:
//   - v1: the group the routes go under.
func (s *API) registerLearning(v1 fiber.Router) {
	if s.deps.Learning == nil {
		return
	}

	admin := authz.RequireRole(auth.RoleAdmin)
	v1.Get("/settings/learning", admin, s.getLearning)
	v1.Put("/settings/learning", admin, s.putLearning)
}

// getLearning serves the learning settings in force.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query.
func (s *API) getLearning(c fiber.Ctx) error {
	settings, err := s.deps.Learning.Settings(c.Context())
	if err != nil {
		return fmt.Errorf("read the learning settings: %w", err)
	}

	return c.JSON(settings)
}

// putLearning replaces the learning settings from the request body.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400 for settings that do not read or fall outside their
//     bounds, or a failed statement.
func (s *API) putLearning(c fiber.Ctx) error {
	var settings learn.Settings

	err := decodeStrict(c.Body(), &settings)
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest,
			`the body must be learning settings with a time of day such as "04:00"`)
	}

	err = s.deps.Learning.SaveSettings(c.Context(), authz.CallerOf(c).User.Subject, settings)
	if errors.Is(err, learn.ErrInvalidSettings) {
		return fiber.NewError(fiber.StatusBadRequest,
			strings.TrimPrefix(err.Error(), learn.ErrInvalidSettings.Error()+": "))
	}

	if err != nil {
		return fmt.Errorf("save the learning settings: %w", err)
	}

	return c.JSON(settings)
}
