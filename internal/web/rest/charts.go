// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package rest

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/charts"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
)

// Charts serves chartable series and their readings.
type Charts interface {
	// Catalog returns a server's series that a role may chart.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - server: the server's name.
	//   - policy: the caller's role's policy.
	//
	// Returns:
	//   - []charts.SeriesInfo: the series.
	//   - error: a failed query.
	Catalog(ctx context.Context, server string, policy access.Policy) ([]charts.SeriesInfo, error)

	// Read returns the readings of some series.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - policy: the caller's role's policy.
	//   - query: the series, range, and points.
	//
	// Returns:
	//   - charts.Result: the readings.
	//   - error: [charts.ErrInvalid], [charts.ErrForbidden],
	//     [charts.ErrNotFound], or a failed query.
	Read(ctx context.Context, policy access.Policy, query charts.Query) (charts.Result, error)
}

// errBadReadings is a readings request that cannot be read.
var errBadReadings = fiber.NewError(fiber.StatusBadRequest,
	"ask with series=1,2, and optionally from and to in RFC 3339 and points")

// readings serves the readings of the series a request names.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400, 403, or 404 for a request that cannot be answered, or a
//     failed query.
func (s *API) readings(c fiber.Ctx) error {
	query, err := readingsQuery(c)
	if err != nil {
		return err
	}

	result, err := s.deps.Charts.Read(c.Context(), authz.CallerOf(c).Access, query)

	switch {
	case errors.Is(err, charts.ErrInvalid):
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	case errors.Is(err, charts.ErrForbidden):
		return authz.ErrForbidden
	case errors.Is(err, charts.ErrNotFound):
		return fiber.NewError(fiber.StatusNotFound, "series not found")
	case err != nil:
		return fmt.Errorf("read readings: %w", err)
	default:
		return c.JSON(result)
	}
}

// seriesCatalog serves a server's series that the caller may chart.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a server gpsu does not control, or a failed query.
func (s *API) seriesCatalog(c fiber.Ctx) error {
	name := c.Params("name")
	if _, ok := s.deps.Live.Server(name); !ok {
		return errUnknownServer
	}

	catalog, err := s.deps.Charts.Catalog(c.Context(), name, authz.CallerOf(c).Access)
	if err != nil {
		return fmt.Errorf("read series: %w", err)
	}

	return c.JSON(catalog)
}

// readingsQuery reads a readings request's series, range, and points.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - charts.Query: the query.
//   - error: a 400 for a request that cannot be read.
func readingsQuery(c fiber.Ctx) (charts.Query, error) {
	query := charts.Query{From: time.Time{}, To: time.Time{}, IDs: nil, Points: 0}

	for field := range strings.SplitSeq(c.Query("series"), ",") {
		id, err := strconv.ParseInt(field, 10, 64)
		if err != nil {
			return charts.Query{}, errBadReadings
		}

		query.IDs = append(query.IDs, id)
	}

	var err error

	query.From, err = queryTime(c, "from", time.Time{})
	if err == nil {
		query.To, err = queryTime(c, "to", time.Time{})
	}

	if err == nil && c.Query("points") != "" {
		query.Points, err = strconv.Atoi(c.Query("points"))
	}

	if err != nil {
		return charts.Query{}, errBadReadings
	}

	return query, nil
}
