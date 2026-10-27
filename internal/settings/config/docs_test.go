// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// docsContent is the documentation site's content relative to this package.
var docsContent = filepath.Join("..", "..", "..", "docs", "content")

// TestDocsNameEveryKey covers the documentation site against the
// configuration file and a server's settings in the API. Every key either
// accepts must appear on some page.
func TestDocsNameEveryKey(t *testing.T) {
	t.Parallel()

	docs := readDocs(t)
	keys := tagKeys(reflect.TypeFor[File](), "yaml", map[reflect.Type]bool{})
	maps.Copy(keys, tagKeys(reflect.TypeFor[Server](), "json", map[reflect.Type]bool{}))
	require.Greater(t, len(keys), 60, "the walk misses the nested settings")

	for key := range keys {
		assert.Regexp(t, `\b`+regexp.QuoteMeta(key)+`\b`, docs, "no documentation page names the key %q", key)
	}
}

// TestDocsNameEveryVariable covers the documentation site against the
// environment. Every GPSU_ variable this package reads must appear on some
// page. The CLI reference counts.
func TestDocsNameEveryVariable(t *testing.T) {
	t.Parallel()

	docs := readDocs(t)
	sources, err := filepath.Glob("*.go")
	require.NoError(t, err)

	variable := regexp.MustCompile(`"(GPSU_[A-Z_]+)"`)
	found := 0

	for _, source := range sources {
		if strings.HasSuffix(source, "_test.go") {
			continue
		}

		code, readErr := os.ReadFile(source)
		require.NoError(t, readErr)

		for _, match := range variable.FindAllStringSubmatch(string(code), -1) {
			found++

			assert.Contains(t, docs, match[1], "no documentation page names %s", match[1])
		}
	}

	assert.NotZero(t, found, "the package reads no GPSU_ variable")
}

// readDocs returns the text of every Markdown page of the documentation site.
//
// Parameters:
//   - t: the test.
//
// Returns:
//   - string: the pages joined together.
func readDocs(t *testing.T) string {
	t.Helper()

	var docs strings.Builder

	err := filepath.WalkDir(docsContent, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || filepath.Ext(path) != ".md" {
			return walkErr
		}

		page, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}

		docs.Write(page)

		return nil
	})
	require.NoError(t, err)

	return docs.String()
}

// tagKeys returns the keys a struct tag names in a type and in every type it
// holds.
//
// Parameters:
//   - typ: the type.
//   - tag: the struct tag such as "yaml".
//   - seen: the types already walked.
//
// Returns:
//   - map[string]bool: the keys.
func tagKeys(typ reflect.Type, tag string, seen map[reflect.Type]bool) map[string]bool {
	keys := map[string]bool{}

	for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Map {
		typ = typ.Elem()
	}

	if typ.Kind() != reflect.Struct || seen[typ] {
		return keys
	}

	seen[typ] = true

	for field := range typ.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get(tag), ",")
		if name != "" && name != "-" {
			keys[name] = true
		}

		for key := range tagKeys(field.Type, tag, seen) {
			keys[key] = true
		}
	}

	return keys
}
