// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"regexp"
	"strings"
)

// Markdown pieces of a converted help text.
const (
	// codeIndent starts a line of help text that shows a command. cobra's
	// completion help indents such lines with a tab.
	codeIndent = "\t"

	// fenceOpen opens a code block.
	fenceOpen = "```text"

	// fenceClose closes a code block.
	fenceClose = "```"
)

// headingLine matches a Markdown heading inside a help text such as cobra's
// "#### Linux:". It captures the heading's text.
var headingLine = regexp.MustCompile(`^#{1,6}\s+(.+?)\s*$`)

// helpMarkdown turns a command's long help text into Markdown. Each paragraph
// becomes one line. Each run of tab-indented lines becomes a fenced code
// block. Each heading becomes a bold line. The text then keeps the page's own
// heading levels.
//
// Parameters:
//   - text: the help text.
//
// Returns:
//   - string: the Markdown.
func helpMarkdown(text string) string {
	lines := unwrap(strings.Split(text, "\n"))
	out := make([]string, 0, len(lines))
	inCode := false

	for _, line := range lines {
		code, isCode := strings.CutPrefix(line, codeIndent)

		switch {
		case isCode && !inCode:
			out = append(out, fenceOpen, code)
			inCode = true
		case isCode:
			out = append(out, code)
		case inCode:
			out = append(out, fenceClose, plainLine(line))
			inCode = false
		default:
			out = append(out, plainLine(line))
		}
	}

	if inCode {
		out = append(out, fenceClose)
	}

	return strings.Join(out, "\n")
}

// plainLine returns a line of help text outside a code block. A heading
// becomes bold text.
//
// Parameters:
//   - line: the line.
//
// Returns:
//   - string: the line as the page shows it.
func plainLine(line string) string {
	match := headingLine.FindStringSubmatch(line)
	if match == nil {
		return line
	}

	return "**" + match[1] + "**"
}

// unwrap joins the lines of each paragraph of a help text. The terminal needs
// the line breaks. A page wraps its own text.
//
// Parameters:
//   - lines: the help text's lines.
//
// Returns:
//   - []string: the lines with one for each paragraph. Blank lines, headings,
//     and code lines stay as they are.
func unwrap(lines []string) []string {
	out := make([]string, 0, len(lines))
	inParagraph := false

	for _, line := range lines {
		isText := strings.TrimSpace(line) != "" && !strings.HasPrefix(line, codeIndent) &&
			!headingLine.MatchString(line)

		if isText && inParagraph {
			out[len(out)-1] += " " + line
		} else {
			out = append(out, line)
		}

		inParagraph = isText
	}

	return out
}
