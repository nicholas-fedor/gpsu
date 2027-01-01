// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package curve

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"go.yaml.in/yaml/v4"

	"github.com/nicholas-fedor/gpsu/internal/curve"
	"github.com/nicholas-fedor/gpsu/internal/web/rest"
)

// Table layout.
const (
	// minWidth is a column's least width.
	minWidth = 0

	// tabWidth is a tab's width.
	tabWidth = 8

	// padding separates the columns.
	padding = 2
)

// WriteCurve writes the curve a server runs as a table. A line before the
// table says which curve it is.
//
// Parameters:
//   - out: where it goes.
//   - server: the server's name.
//   - view: the curve and its history.
//
// Returns:
//   - error: a failure to write.
func WriteCurve(out io.Writer, server string, view *rest.CurveView) error {
	var text strings.Builder

	text.WriteString(server + " runs " + runningLabel(view.State.RevisionID) + ".")

	if view.State.Pinned {
		text.WriteString(" It is pinned.")
	}

	if view.State.Learning {
		text.WriteString(" Learning is enabled.")
	}

	text.WriteString("\n\nTEMP\tPERCENT\n")

	for _, point := range view.Active {
		text.WriteString(number(point.Temp) + " °C\t" + number(point.Percent) + "%\n")
	}

	return writeTable(out, text.String())
}

// WriteHistory writes a server's revisions as a table. The newest comes
// first. The one the server runs is marked.
//
// Parameters:
//   - out: where it goes.
//   - server: the server's name.
//   - view: the curve and its history.
//
// Returns:
//   - error: a failure to write.
func WriteHistory(out io.Writer, server string, view *rest.CurveView) error {
	if len(view.Revisions) == 0 {
		return writeLine(out, server+" has no revisions. It runs its template curve.")
	}

	var text strings.Builder

	text.WriteString("REVISION\tCREATED\tAUTHOR\tREASON\n")

	for _, revision := range view.Revisions {
		id := strconv.FormatInt(revision.ID, 10)
		if revision.ID == view.State.RevisionID {
			id += " (runs)"
		}

		text.WriteString(id + "\t" + revision.Created.Local().Format(time.DateTime) + "\t" + revision.Author + "\t" +
			revision.Reason + "\n")
	}

	return writeTable(out, text.String())
}

// WriteLearning says learning is enabled for a server.
//
// Parameters:
//   - out: where it goes.
//   - server: the server's name.
//
// Returns:
//   - error: a failure to write.
func WriteLearning(out io.Writer, server string) error {
	return writeLine(out, "Learning is enabled for "+server+". gpsu proposes revisions from its readings.")
}

// WritePinned says a server's curve is pinned.
//
// Parameters:
//   - out: where it goes.
//   - server: the server's name.
//
// Returns:
//   - error: a failure to write.
func WritePinned(out io.Writer, server string) error {
	return writeLine(out, server+"'s curve is pinned. Learning can't change it.")
}

// WriteRolledBack says what a server runs after a rollback.
//
// Parameters:
//   - out: where it goes.
//   - server: the server's name.
//   - revision: the revision, or 0 for the template curve.
//
// Returns:
//   - error: a failure to write.
func WriteRolledBack(out io.Writer, server string, revision int64) error {
	return writeLine(out, server+" runs "+runningLabel(revision)+" again.")
}

// WriteSaved says a revision was saved and runs.
//
// Parameters:
//   - out: where it goes.
//   - server: the server's name.
//   - revision: the revision.
//
// Returns:
//   - error: a failure to write.
func WriteSaved(out io.Writer, server string, revision *rest.CurveRevision) error {
	return writeLine(out, "Saved revision "+strconv.FormatInt(revision.ID, 10)+". "+server+" runs it.")
}

// WriteUnlearned says learning is disabled for a server.
//
// Parameters:
//   - out: where it goes.
//   - server: the server's name.
//
// Returns:
//   - error: a failure to write.
func WriteUnlearned(out io.Writer, server string) error {
	return writeLine(out, "Learning is disabled for "+server+".")
}

// WriteUnpinned says a server's curve is unpinned.
//
// Parameters:
//   - out: where it goes.
//   - server: the server's name.
//
// Returns:
//   - error: a failure to write.
func WriteUnpinned(out io.Writer, server string) error {
	return writeLine(out, server+"'s curve is unpinned.")
}

// WriteYAML writes a curve as YAML under a curve key. The import subcommand
// reads it back.
//
// Parameters:
//   - out: where it goes.
//   - active: the curve.
//
// Returns:
//   - error: a failure to write.
func WriteYAML(out io.Writer, active curve.Curve) error {
	data, err := yaml.Marshal(file{Curve: active})
	if err != nil {
		return fmt.Errorf("encode the curve: %w", err)
	}

	_, err = out.Write(data)
	if err != nil {
		return fmt.Errorf("write the curve: %w", err)
	}

	return nil
}

// number writes a number without a needless fraction. One example is "55".
//
// Parameters:
//   - value: the number.
//
// Returns:
//   - string: the text.
func number(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// runningLabel names what a server runs.
//
// Parameters:
//   - revision: the revision, or 0 for the template curve.
//
// Returns:
//   - string: the name such as "revision 12".
func runningLabel(revision int64) string {
	if revision == 0 {
		return "its template curve"
	}

	return "revision " + strconv.FormatInt(revision, 10)
}

// writeLine writes one line.
//
// Parameters:
//   - out: where it goes.
//   - line: the line without its newline.
//
// Returns:
//   - error: a failure to write.
func writeLine(out io.Writer, line string) error {
	_, err := io.WriteString(out, line+"\n")
	if err != nil {
		return fmt.Errorf("write: %w", err)
	}

	return nil
}

// writeTable writes text whose cells are separated by tabs. It lines the
// cells up.
//
// Parameters:
//   - out: where it goes.
//   - text: the text.
//
// Returns:
//   - error: a failure to write.
func writeTable(out io.Writer, text string) error {
	table := tabwriter.NewWriter(out, minWidth, tabWidth, padding, ' ', 0)

	_, err := io.WriteString(table, text)
	if err == nil {
		err = table.Flush()
	}

	if err != nil {
		return fmt.Errorf("write: %w", err)
	}

	return nil
}
