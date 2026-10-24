// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package control

import (
	"fmt"
	"strconv"
	"strings"
)

// Selector field names in a selector's text.
const (
	// selectorNumber is the sensor number's field.
	selectorNumber = "number" //nolint:goconst // A selector's field name, not the log key of the same text.

	// selectorEntity is the entity ID's field.
	selectorEntity = "entity"

	// selectorInstance is the entity instance's field.
	selectorInstance = "instance"

	// selectorName is the sensor ID string's field.
	selectorName = "name"
)

// ParseSelector reads a selector from its text. The text lists fields as
// key=value pairs joined by commas. The keys are number, entity, instance,
// and name. One example is "entity=3,instance=1". A name is the rest of the
// text after "name=". It may then hold commas of its own.
//
// Parameters:
//   - text: the selector's text.
//
// Returns:
//   - Selector: the selector.
//   - error: [ErrSelector] for an unknown key, a number that is not a byte,
//     or a selector that selects nothing.
func ParseSelector(text string) (Selector, error) {
	var selector Selector

	rest := strings.TrimSpace(text)

	for rest != "" {
		key, value, ok := strings.Cut(rest, "=")
		if !ok {
			return Selector{}, fmt.Errorf("%w: %q is not key=value", ErrSelector, rest)
		}

		key = strings.TrimSpace(key)

		if key == selectorName {
			selector.Name, rest = strings.TrimSpace(value), ""

			continue
		}

		value, rest, _ = strings.Cut(value, ",")

		err := setField(&selector, key, strings.TrimSpace(value))
		if err != nil {
			return Selector{}, err
		}
	}

	if selector.IsZero() {
		return Selector{}, fmt.Errorf("%w: %q selects nothing", ErrSelector, text)
	}

	return selector, nil
}

// String writes the selector as [ParseSelector] reads it. The name comes
// last. A zero selector is "".
//
// Returns:
//   - string: the selector's text.
func (s Selector) String() string {
	var fields []string

	for _, field := range []struct {
		value *uint8
		key   string
	}{
		{value: s.Number, key: selectorNumber},
		{value: s.Entity, key: selectorEntity},
		{value: s.Instance, key: selectorInstance},
	} {
		if field.value != nil {
			fields = append(fields, field.key+"="+strconv.Itoa(int(*field.value)))
		}
	}

	if s.Name != "" {
		fields = append(fields, selectorName+"="+s.Name)
	}

	return strings.Join(fields, ",")
}

// setField sets one numeric field of a selector.
//
// Parameters:
//   - selector: the selector.
//   - key: the field's key.
//   - value: its value.
//
// Returns:
//   - error: [ErrSelector] for an unknown key or a value that is not a byte.
func setField(selector *Selector, key, value string) error {
	number, err := strconv.ParseUint(value, 0, 8)
	if err != nil {
		return fmt.Errorf("%w: %s=%q is not a number from 0 to 255", ErrSelector, key, value)
	}

	field := uint8(number)

	switch key {
	case selectorNumber:
		selector.Number = &field
	case selectorEntity:
		selector.Entity = &field
	case selectorInstance:
		selector.Instance = &field
	default:
		return fmt.Errorf("%w: unknown key %q, want number, entity, instance, or name", ErrSelector, key)
	}

	return nil
}
