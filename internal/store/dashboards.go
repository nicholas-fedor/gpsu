// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Dashboard is one user's dashboard.
type Dashboard struct {
	// Created is when it was created.
	Created time.Time

	// Updated is when it last changed.
	Updated time.Time

	// ID identifies it.
	ID string

	// Owner is its owner's subject.
	Owner string

	// Name is what its owner called it.
	Name string

	// Layout is its widgets as a JSON document.
	Layout string

	// Shared reports that everyone allowed to see shared dashboards sees it.
	Shared bool
}

// dashboardColumns are a dashboard's columns in scan order.
const dashboardColumns = "id, owner, name, shared, layout, created_ms, updated_ms"

// CreateDashboard stores a new dashboard.
//
// Parameters:
//   - ctx: cancellation.
//   - dashboard: the dashboard.
//
// Returns:
//   - error: a failed statement such as one naming an owner never seen.
func (s *Store) CreateDashboard(ctx context.Context, dashboard *Dashboard) error {
	err := s.exec(ctx, s.db, `INSERT INTO dashboards (`+dashboardColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		dashboard.ID, dashboard.Owner, dashboard.Name, dashboard.Shared, dashboard.Layout,
		dashboard.Created.UnixMilli(), dashboard.Updated.UnixMilli())
	if err != nil {
		return fmt.Errorf("store: create dashboard: %w", err)
	}

	return nil
}

// UpdateDashboard replaces a dashboard's name, sharing, and layout.
//
// Parameters:
//   - ctx: cancellation.
//   - dashboard: the dashboard. Its ID finds the one to replace. Its owner
//     and creation time are kept.
//
// Returns:
//   - error: [ErrNotFound], or a failed statement.
func (s *Store) UpdateDashboard(ctx context.Context, dashboard *Dashboard) error {
	result, err := s.db.ExecContext(ctx, s.dialect.rebind(`UPDATE dashboards
		SET name = $2, shared = $3, layout = $4, updated_ms = $5 WHERE id = $1`),
		dashboard.ID, dashboard.Name, dashboard.Shared, dashboard.Layout, dashboard.Updated.UnixMilli())
	if err != nil {
		return fmt.Errorf("store: update dashboard: %w", err)
	}

	return affected(result)
}

// DeleteDashboard deletes a dashboard.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the dashboard.
//
// Returns:
//   - error: [ErrNotFound], or a failed statement.
func (s *Store) DeleteDashboard(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, s.dialect.rebind("DELETE FROM dashboards WHERE id = $1"), id)
	if err != nil {
		return fmt.Errorf("store: delete dashboard: %w", err)
	}

	return affected(result)
}

// GetDashboard returns a dashboard.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the dashboard.
//
// Returns:
//   - Dashboard: the dashboard.
//   - error: [ErrNotFound], or a failed query.
func (s *Store) GetDashboard(ctx context.Context, id string) (Dashboard, error) {
	list, err := s.dashboards(ctx, "SELECT "+dashboardColumns+" FROM dashboards WHERE id = $1", id)
	if err != nil {
		return Dashboard{}, err
	}

	if len(list) == 0 {
		return Dashboard{}, ErrNotFound
	}

	return list[0], nil
}

// OwnDashboards returns a user's own dashboards sorted oldest first.
//
// Parameters:
//   - ctx: cancellation.
//   - owner: the user's subject.
//
// Returns:
//   - []Dashboard: the dashboards.
//   - error: a failed query.
func (s *Store) OwnDashboards(ctx context.Context, owner string) ([]Dashboard, error) {
	return s.dashboards(ctx, "SELECT "+dashboardColumns+
		" FROM dashboards WHERE owner = $1 ORDER BY created_ms, id", owner)
}

// SharedDashboards returns every shared dashboard sorted oldest first.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - []Dashboard: the dashboards.
//   - error: a failed query.
func (s *Store) SharedDashboards(ctx context.Context) ([]Dashboard, error) {
	return s.dashboards(ctx, "SELECT "+dashboardColumns+" FROM dashboards WHERE shared ORDER BY created_ms, id")
}

// dashboards runs a dashboard query and reads its dashboards.
//
// Parameters:
//   - ctx: cancellation.
//   - query: a query that selects dashboardColumns.
//   - args: its arguments.
//
// Returns:
//   - []Dashboard: the dashboards.
//   - error: a failed query.
func (s *Store) dashboards(ctx context.Context, query string, args ...any) ([]Dashboard, error) {
	rows, err := s.db.QueryContext(ctx, s.dialect.rebind(query), args...)
	if err != nil {
		return nil, fmt.Errorf("store: query dashboards: %w", err)
	}

	defer rows.Close()

	list := []Dashboard{}

	for rows.Next() {
		var (
			dashboard            Dashboard
			createdMS, updatedMS int64
		)

		err = rows.Scan(&dashboard.ID, &dashboard.Owner, &dashboard.Name, &dashboard.Shared, &dashboard.Layout,
			&createdMS, &updatedMS)
		if err != nil {
			return nil, fmt.Errorf("store: read dashboard: %w", err)
		}

		dashboard.Created, dashboard.Updated = time.UnixMilli(createdMS), time.UnixMilli(updatedMS)
		list = append(list, dashboard)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("store: read dashboards: %w", err)
	}

	return list, nil
}

// affected reports [ErrNotFound] when a statement changed no row.
//
// Parameters:
//   - result: the statement's result.
//
// Returns:
//   - error: [ErrNotFound], or a failure to count.
func affected(result sql.Result) error {
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: count changed rows: %w", err)
	}

	if rows == 0 {
		return ErrNotFound
	}

	return nil
}
