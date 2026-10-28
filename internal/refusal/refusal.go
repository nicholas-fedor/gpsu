// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package refusal

import (
	"errors"
	"fmt"
	"strings"
)

// Error is a request refused for a reason its user can act on.
type Error struct {
	// kind is the refusing package's sentinel such as an ErrInvalid.
	kind error

	// cause is the reason as an error. It wraps whatever the reason names
	// with %w.
	cause error

	// detail is a failure behind the refusal that its user doesn't read,
	// or nil. The error's text and [errors.Is] still include it.
	detail error
}

// Newf refuses a request. The reason is formatted like [fmt.Errorf]. It
// may wrap a more specific error with %w.
//
// Parameters:
//   - kind: the refusing package's sentinel.
//   - format: the reason such as "template: %w".
//   - args: the values the reason names.
//
// Returns:
//   - error: the refusal. Its text is the kind's, a colon, and the reason.
func Newf(kind error, format string, args ...any) error {
	return &Error{kind: kind, cause: fmt.Errorf(format, args...), detail: nil} //nolint:err113 // The caller's reason.
}

// Wrap refuses a request because of a failure its user doesn't need to
// read, such as a BMC's reply. The reason says what happened in plain
// words. The failure stays in the error's text for the log.
//
// Parameters:
//   - kind: the refusing package's sentinel.
//   - reason: what happened and what to do such as "the BMC didn't answer".
//   - detail: the failure behind it.
//
// Returns:
//   - error: the refusal. Its text is the kind's, the reason, and the
//     failure, each after a colon.
func Wrap(kind error, reason string, detail error) error {
	return &Error{kind: kind, cause: errors.New(reason), detail: detail} //nolint:err113 // The caller's reason.
}

// Reason returns the reason of the first refusal in an error's tree.
//
// Parameters:
//   - err: the error.
//
// Returns:
//   - string: the reason such as "template: missing".
//   - bool: false when the error holds no refusal.
func Reason(err error) (string, bool) {
	refused, ok := errors.AsType[*Error](err)
	if !ok {
		return "", false
	}

	return refused.cause.Error(), true
}

// Sentence returns the reason of the first refusal in an error's tree as a
// sentence. It starts with a capital letter and ends with one period.
//
// Parameters:
//   - err: the error.
//
// Returns:
//   - string: the sentence such as "Template: missing.".
//   - bool: false when the error holds no refusal.
func Sentence(err error) (string, bool) {
	reason, ok := Reason(err)
	if !ok || reason == "" {
		return "", false
	}

	reason = strings.ToUpper(reason[:1]) + reason[1:]
	if !strings.HasSuffix(reason, ".") {
		reason += "."
	}

	return reason, true
}

// Error returns the kind's text and the reason. A failure behind the
// refusal follows. Each comes after a colon.
//
// Returns:
//   - string: the text such as "invalid setting: template: missing".
func (e *Error) Error() string {
	text := e.kind.Error() + ": " + e.cause.Error()
	if e.detail != nil {
		text += ": " + e.detail.Error()
	}

	return text
}

// Unwrap returns the kind, the reason, and any failure behind them.
// [errors.Is] therefore matches each of them and anything they wrap.
//
// Returns:
//   - []error: the errors.
func (e *Error) Unwrap() []error {
	if e.detail == nil {
		return []error{e.kind, e.cause}
	}

	return []error{e.kind, e.cause, e.detail}
}
