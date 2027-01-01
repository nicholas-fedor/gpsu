// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestHelpMarkdown covers turning help text into Markdown. Each paragraph becomes one line.
// Tab-indented commands become code blocks. Headings become bold lines.
func TestHelpMarkdown(t *testing.T) {
	t.Parallel()

	// tests lists help texts and the Markdown each page shows.
	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "prose", text: "One line.\n\nAnother.", want: "One line.\n\nAnother."},
		{
			name: "wrapped paragraphs",
			text: "One\nwrapped line.\n\nAnother\nwrapped\nline.",
			want: "One wrapped line.\n\nAnother wrapped line.",
		},
		{
			name: "prose right beside a heading and commands",
			text: "## Linux:\nRun\nthis:\n\tone\nThen\nstop.",
			want: "**Linux:**\nRun this:\n```text\none\n```\nThen stop.",
		},
		{
			name: "commands between prose",
			text: "Load it:\n\n\tsource <(app completion bash)\n\nDone.",
			want: "Load it:\n\n```text\nsource <(app completion bash)\n```\n\nDone.",
		},
		{
			name: "consecutive commands share a block",
			text: "Run:\n\n\tone\n\ttwo\n",
			want: "Run:\n\n```text\none\ntwo\n```\n",
		},
		{name: "command at the end", text: "Run:\n\n\tone", want: "Run:\n\n```text\none\n```"},
		{
			name: "headings",
			text: "#### Linux:\n\n\tapp > /etc/app\n\n## macOS:  ",
			want: "**Linux:**\n\n```text\napp > /etc/app\n```\n\n**macOS:**",
		},
		{name: "hash without a space is not a heading", text: "#tag", want: "#tag"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, helpMarkdown(tt.text))
		})
	}
}
