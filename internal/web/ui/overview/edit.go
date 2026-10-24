// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

// Edit is a dashboard being edited. The form carries the draft between
// steps. Nothing is saved until the user saves it.
type Edit struct {
	// Editor edits one widget, or is nil.
	Editor *Editor

	// Action is where the form posts.
	Action string

	// Cancel links back to the dashboard.
	Cancel string

	// Draft is the dashboard being edited. It is encoded for the form.
	Draft string

	// Name is the dashboard's name.
	Name string

	// Error explains why the draft was not saved, or is "".
	Error string

	// CSRFToken is the session's token. Every form sends it.
	CSRFToken string

	// Cards are the draft's widgets in order.
	Cards []Card

	// Shared reports a dashboard shown to everyone.
	Shared bool

	// CanShare reports that the user may share the dashboard.
	CanShare bool

	// ConfirmDelete asks to confirm deleting the dashboard.
	ConfirmDelete bool

	// New reports a dashboard not saved yet. It has nothing to delete.
	New bool
}

// Card is one widget of a dashboard being edited.
type Card struct {
	// Width is its width in columns of twelve.
	Width string

	// Height is its height: "s", "m", or "l".
	Height string

	// Widget is the drawn widget.
	Widget Widget

	// First marks the first widget. It cannot move earlier.
	First bool

	// Last marks the last widget. It cannot move later.
	Last bool
}
