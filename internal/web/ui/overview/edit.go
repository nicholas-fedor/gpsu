// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package overview

// Edit is a dashboard being edited. The form carries the draft between
// steps, so nothing is saved until the user saves it.
type Edit struct {
	// Editor edits one widget, or is nil.
	Editor *Editor

	// Action is where the form posts.
	Action string

	// Cancel links back to the dashboard.
	Cancel string

	// Draft is the dashboard being edited, encoded for the form.
	Draft string

	// Name is the dashboard's name.
	Name string

	// Error explains why the draft was not saved, or is "".
	Error string

	// CSRFToken is the session's token, sent with every form.
	CSRFToken string

	// Cards are the draft's widgets, in order.
	Cards []Card

	// Shared reports a dashboard shown to everyone.
	Shared bool

	// CanShare reports that the user may share the dashboard.
	CanShare bool

	// ConfirmDelete asks to confirm deleting the dashboard.
	ConfirmDelete bool
}

// Card is one widget of a dashboard being edited.
type Card struct {
	// Width is its width, in columns of twelve.
	Width string

	// Height is its height: "s", "m", or "l".
	Height string

	// Widget is the widget, drawn.
	Widget Widget

	// First marks the first widget, which cannot move earlier.
	First bool

	// Last marks the last widget, which cannot move later.
	Last bool
}
