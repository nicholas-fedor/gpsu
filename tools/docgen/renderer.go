// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bytes"
	"embed"
	"fmt"
	"os"
	"strconv"
	"strings"
	"text/template"
)

// renderer writes pages from the embedded templates.
type renderer struct {
	// command renders a command's page.
	command *template.Template

	// index renders the index page.
	index *template.Template
}

// Template and page file details.
const (
	// commandTemplate is the template of a command's page.
	commandTemplate = "command.tmpl"

	// indexTemplate is the template of the index page.
	indexTemplate = "index.tmpl"

	// pageMode is the mode of a written page.
	pageMode = 0o600
)

// templates holds the page templates. They are embedded. docgen therefore
// runs from any directory.
//
//go:embed templates/*.tmpl
var templates embed.FS

// cellEscaper escapes the text of a Markdown table cell. A pipe or a line
// break in a description then cannot end the cell or the row.
var cellEscaper = strings.NewReplacer("|", `\|`, "\r\n", " ", "\n", " ")

// newRenderer parses the embedded templates.
//
// Returns:
//   - *renderer: the renderer.
//   - error: a failure to parse a template.
func newRenderer() (*renderer, error) {
	funcs := template.FuncMap{
		"cell":    cellEscaper.Replace,
		"flagRef": flagRef,
		"quote":   quote,
	}

	command, err := template.New(commandTemplate).Funcs(funcs).ParseFS(templates, "templates/"+commandTemplate)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", commandTemplate, err)
	}

	index, err := template.New(indexTemplate).Funcs(funcs).ParseFS(templates, "templates/"+indexTemplate)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", indexTemplate, err)
	}

	return &renderer{command: command, index: index}, nil
}

// renderCommand writes a command's page.
//
// Parameters:
//   - doc: the command's page.
//   - path: the file to write.
//
// Returns:
//   - error: a failure to render or write the page.
func (r *renderer) renderCommand(doc *commandDoc, path string) error {
	return write(r.command, doc, path)
}

// renderIndex writes the index page.
//
// Parameters:
//   - doc: the index page.
//   - path: the file to write.
//
// Returns:
//   - error: a failure to render or write the page.
func (r *renderer) renderIndex(doc *indexDoc, path string) error {
	return write(r.index, doc, path)
}

// flagRef formats a flag for a table cell. Its shorthand comes first when it
// has one.
//
// Parameters:
//   - flag: the flag.
//
// Returns:
//   - string: the flag such as "`-f`, `--follow`".
func flagRef(flag flagDoc) string {
	if flag.Shorthand == "" {
		return "`--" + flag.Name + "`"
	}

	return "`-" + flag.Shorthand + "`, `--" + flag.Name + "`"
}

// quote returns text as a double-quoted scalar for a page's front matter. A
// colon, a quote, or a hash in a description then cannot change what the
// front matter says. Go's escapes are also YAML's.
//
// Parameters:
//   - text: the value.
//
// Returns:
//   - string: the quoted value.
func quote(text string) string {
	return strconv.Quote(text)
}

// write renders a template and writes the result to a file.
//
// Parameters:
//   - tmpl: the template.
//   - data: the template's data.
//   - path: the file to write.
//
// Returns:
//   - error: a failure to render or write the page.
func write(tmpl *template.Template, data any, path string) error {
	var buf bytes.Buffer

	err := tmpl.Execute(&buf, data)
	if err != nil {
		return fmt.Errorf("render %s: %w", path, err)
	}

	err = os.WriteFile(path, buf.Bytes(), pageMode)
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	return nil
}
