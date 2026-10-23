// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Theme is a theme an admin added or imported.
type Theme struct {
	// Created is when it was added.
	Created time.Time

	// Updated is when it last changed.
	Updated time.Time

	// ID names it in links and preferences.
	ID string

	// Name is what people see. No two themes share it in any case.
	Name string

	// Source is "added" or "imported".
	Source string

	// Document is the theme as a gpsu theme file.
	Document string

	// CreatedBy is the subject of the admin who added it.
	CreatedBy string

	// UpdatedBy is the subject of the admin who last changed it.
	UpdatedBy string
}

// themeColumns are a theme's columns in scanTheme's order.
const themeColumns = "id, name, source, document, created_ms, created_by, updated_ms, updated_by"

// ErrNameTaken reports a theme name that another theme already has.
var ErrNameTaken = errors.New("store: another theme has the name")

// CreateTheme stores a new theme.
//
// Parameters:
//   - ctx: cancellation.
//   - theme: the theme. Its Updated and UpdatedBy match its Created and
//     CreatedBy.
//
// Returns:
//   - error: [ErrNameTaken] when another theme has its name or ID, or a
//     failed statement.
func (s *Store) CreateTheme(ctx context.Context, theme *Theme) error {
	result, err := s.db.ExecContext(ctx, s.dialect.rebind(`INSERT INTO themes (`+themeColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT DO NOTHING`),
		theme.ID, theme.Name, theme.Source, theme.Document, theme.Created.UnixMilli(), theme.CreatedBy,
		theme.Updated.UnixMilli(), theme.UpdatedBy)
	if err == nil {
		err = requireRow(result)
	}

	if errors.Is(err, ErrNotFound) {
		return ErrNameTaken
	}

	if err != nil {
		return fmt.Errorf("store: create theme: %w", err)
	}

	return nil
}

// DeleteTheme deletes a theme. Users who picked it fall back to the
// defaults.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the theme.
//
// Returns:
//   - error: [ErrNotFound], or a failed statement.
func (s *Store) DeleteTheme(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, s.dialect.rebind("DELETE FROM themes WHERE id = $1"), id)
	if err == nil {
		err = requireRow(result)
	}

	if err != nil {
		return fmt.Errorf("store: delete theme: %w", err)
	}

	return nil
}

// Theme returns a theme.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the theme.
//
// Returns:
//   - Theme: the theme.
//   - error: [ErrNotFound], or a failed query.
func (s *Store) Theme(ctx context.Context, id string) (Theme, error) {
	row := s.db.QueryRowContext(ctx, s.dialect.rebind("SELECT "+themeColumns+" FROM themes WHERE id = $1"), id)

	theme, err := scanTheme(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Theme{}, ErrNotFound
	}

	if err != nil {
		return Theme{}, fmt.Errorf("store: read theme: %w", err)
	}

	return theme, nil
}

// Themes returns every theme by name.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - []Theme: the themes.
//   - error: a failed query.
func (s *Store) Themes(ctx context.Context) ([]Theme, error) {
	var themes []Theme

	err := readRows(ctx, s.db, "SELECT "+themeColumns+" FROM themes ORDER BY lower(name)", func(row *sql.Rows) error {
		theme, err := scanTheme(row)
		if err != nil {
			return fmt.Errorf("theme: %w", err)
		}

		themes = append(themes, theme)

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: read themes: %w", err)
	}

	return themes, nil
}

// UpdateTheme changes a theme's name and document.
//
// Parameters:
//   - ctx: cancellation.
//   - theme: the theme with its new name, document, Updated, and UpdatedBy.
//
// Returns:
//   - error: [ErrNotFound], [ErrNameTaken] when another theme has the name,
//     or a failed statement.
func (s *Store) UpdateTheme(ctx context.Context, theme *Theme) error {
	result, err := s.db.ExecContext(ctx, s.dialect.rebind(`UPDATE themes SET name = $2, document = $3, updated_ms = $4,
			updated_by = $5
		WHERE id = $1 AND NOT EXISTS (SELECT 1 FROM themes WHERE lower(name) = lower($2) AND id <> $1)`),
		theme.ID, theme.Name, theme.Document, theme.Updated.UnixMilli(), theme.UpdatedBy)
	if err == nil {
		err = requireRow(result)
	}

	if errors.Is(err, ErrNotFound) {
		_, missing := s.Theme(ctx, theme.ID)
		if missing == nil {
			return ErrNameTaken
		}
	}

	if err != nil {
		return fmt.Errorf("store: update theme: %w", err)
	}

	return nil
}

// scanTheme reads a theme's columns.
//
// Parameters:
//   - row: the row.
//
// Returns:
//   - Theme: the theme.
//   - error: a failed scan.
func scanTheme(row interface{ Scan(dest ...any) error }) (Theme, error) {
	var (
		theme                Theme
		createdMS, updatedMS int64
	)

	err := row.Scan(&theme.ID, &theme.Name, &theme.Source, &theme.Document, &createdMS, &theme.CreatedBy, &updatedMS,
		&theme.UpdatedBy)
	if err != nil {
		return Theme{}, err //nolint:wrapcheck // Callers wrap it.
	}

	theme.Created, theme.Updated = time.UnixMilli(createdMS), time.UnixMilli(updatedMS)

	return theme, nil
}
