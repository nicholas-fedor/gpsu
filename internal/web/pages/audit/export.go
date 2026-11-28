// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package audit

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/web/browser"
	"github.com/nicholas-fedor/gpsu/internal/web/ui/layout"
)

// Exported is one event as an export writes it.
type Exported struct {
	// Time is when it happened. It is in RFC 3339 with the server's zone.
	Time string `json:"time"`

	// Actor is who did it as the log records them.
	Actor string `json:"actor"`

	// By names who did it.
	By string `json:"by"`

	// Action is what happened.
	Action string `json:"action"`

	// Server is the server it concerns, or "".
	Server string `json:"server"`

	// Detail adds context.
	Detail string `json:"detail"`

	// ID identifies the event.
	ID int64 `json:"id"`
}

// maxExport is the most events one export holds.
const maxExport = 10000

// errBadFormat refuses an export format other than CSV or JSON.
var errBadFormat = browser.Refuse(fiber.StatusBadRequest, "format must be csv or json", layout.NoticePage{
	Title: "That export format isn't offered", Message: "Export the audit log as CSV or JSON.",
	Link: "/audit", LinkLabel: "Go to the audit log",
})

// export downloads the filtered events as CSV or JSON. The newest come first.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 400 for an unknown format, a failed query, or a failure to
//     write.
func (s *Page) export(c fiber.Ctx) error {
	format := c.Query("format")
	if format != "csv" && format != "json" {
		return errBadFormat
	}

	preferences, err := s.deps.Frame.Preferences(c.Context(), subjectOf(c))
	if err != nil {
		return err
	}

	query, _ := queryOf(c, preferences.Location())

	query.Before, query.After, query.Limit = 0, 0, maxExport

	events, err := s.deps.Events.QueryEvents(c.Context(), query)
	if err != nil {
		return fmt.Errorf("query audit log: %w", err)
	}

	names, err := s.names(c.Context())
	if err != nil {
		return err
	}

	rows := make([]Exported, 0, len(events))
	for i := range events {
		event := &events[i]

		rows = append(rows, Exported{
			Time: event.Time.Format(time.RFC3339), Actor: event.Actor, By: nameOr(names, event.Actor),
			Action: event.Action, Server: event.Server, Detail: event.Detail, ID: event.ID,
		})
	}

	c.Attachment("gpsu-audit." + format)

	if format == "json" {
		return writeJSON(c, rows)
	}

	return writeCSV(c, rows)
}

// writeCSV writes events as CSV with a header row.
//
// Parameters:
//   - c: the request.
//   - rows: the events.
//
// Returns:
//   - error: a failure to write.
func writeCSV(c fiber.Ctx, rows []Exported) error {
	c.Set(fiber.HeaderContentType, "text/csv; charset=utf-8")

	out := csv.NewWriter(c.Response().BodyWriter())

	err := out.Write([]string{"id", "time", "actor", "by", "action", "server", "detail"})
	for i := 0; err == nil && i < len(rows); i++ {
		row := &rows[i]

		err = out.Write([]string{
			strconv.FormatInt(row.ID, 10), row.Time, row.Actor, row.By, row.Action, row.Server, row.Detail,
		})
	}

	out.Flush()

	if err == nil {
		err = out.Error()
	}

	if err != nil {
		return fmt.Errorf("write csv: %w", err)
	}

	return nil
}

// writeJSON writes events as a JSON array.
//
// Parameters:
//   - c: the request.
//   - rows: the events.
//
// Returns:
//   - error: a failure to write.
func writeJSON(c fiber.Ctx, rows []Exported) error {
	c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSONCharsetUTF8)

	err := json.NewEncoder(c.Response().BodyWriter()).Encode(rows)
	if err != nil {
		return fmt.Errorf("write json: %w", err)
	}

	return nil
}
