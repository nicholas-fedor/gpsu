// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"embed"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// Template names.
const (
	// TemplateLegacy reproduces the tuned fan control script the R730xd ran
	// before gpsu.
	TemplateLegacy = "r730xd-legacy"

	// TemplateQuiet favors silence. It lets the CPUs run warm.
	TemplateQuiet = "quiet"

	// TemplateBalanced trades noise and temperature evenly.
	TemplateBalanced = "balanced"

	// TemplatePerformance keeps the CPUs cool at the cost of noise.
	TemplatePerformance = "performance"

	// templateDir holds one YAML file per template.
	templateDir = "templates"

	// templateExtension ends every template file name.
	templateExtension = ".yaml"
)

// ErrUnknownTemplate reports a template name gpsu doesn't have.
var ErrUnknownTemplate = errors.New("control: unknown template")

// templateFiles are the built-in templates. Each YAML file holds one policy.
//
//go:embed templates/*.yaml
var templateFiles embed.FS

// loadTemplates decodes and validates every built-in template once.
var loadTemplates = sync.OnceValues(func() (map[string]Policy, error) {
	entries, err := templateFiles.ReadDir(templateDir)
	if err != nil {
		return nil, fmt.Errorf("read templates: %w", err)
	}

	policies := make(map[string]Policy, len(entries))

	for _, entry := range entries {
		data, err := templateFiles.ReadFile(path.Join(templateDir, entry.Name()))
		if err != nil {
			return nil, fmt.Errorf("read template %s: %w", entry.Name(), err)
		}

		var policy Policy

		err = util.DecodeYAML(data, &policy)
		if err == nil {
			err = policy.Validate()
		}

		if err != nil {
			return nil, fmt.Errorf("template %s: %w", entry.Name(), err)
		}

		policies[strings.TrimSuffix(entry.Name(), templateExtension)] = policy
	}

	return policies, nil
})

// Template returns a built-in policy by name.
//
// Parameters:
//   - name: the template name.
//
// Returns:
//   - Policy: a copy of the template.
//   - error: [ErrUnknownTemplate] naming the templates there are.
func Template(name string) (Policy, error) {
	policies, err := loadTemplates()
	if err != nil {
		return Policy{}, err
	}

	policy, ok := policies[name]
	if !ok {
		return Policy{}, refusal.Newf(ErrUnknownTemplate, "no template is named %q. Choose one of %s",
			name, strings.Join(TemplateNames(), ", "))
	}

	policy.Curve = slices.Clone(policy.Curve)
	policy.InletOffsets = slices.Clone(policy.InletOffsets)

	return policy, nil
}

// TemplateNames returns the built-in template names in sorted order.
//
// Returns:
//   - []string: the names.
func TemplateNames() []string {
	entries, err := templateFiles.ReadDir(templateDir)
	if err != nil {
		return nil
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, strings.TrimSuffix(entry.Name(), templateExtension))
	}

	slices.Sort(names)

	return names
}
