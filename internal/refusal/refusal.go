// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package refusal

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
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

// Newf refuses a request. The reason is formatted like [fmt.Errorf]. An error
// it wraps with %w adds its whole text. That text must read as part of the
// sentence. Pass another refusal on with [fmt.Errorf] instead.
//
// Parameters:
//   - kind: the refusing package's sentinel.
//   - format: the reason such as "no server is named %s".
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

// Reason returns why a request was refused. An error made with [errors.Join]
// may hold several refusals. Each then reads as its own sentence.
//
// Parameters:
//   - err: the error.
//
// Returns:
//   - string: the reason such as "choose a template".
//   - bool: false when the error holds no refusal.
func Reason(err error) (string, bool) {
	reasons := reasonsOf(err)

	switch len(reasons) {
	case 0:
		return "", false
	case 1:
		return reasons[0], true
	default:
	}

	for i, reason := range reasons {
		reasons[i] = sentenceOf(reason)
	}

	return strings.Join(reasons, " "), true
}

// Sentence returns the reason as a sentence. It starts with a capital letter
// unless it starts with gpsu's name. It ends with one period.
//
// Parameters:
//   - err: the error.
//
// Returns:
//   - string: the sentence such as "Choose a template.", or "" when the error
//     holds no refusal.
func Sentence(err error) string {
	reason, _ := Reason(err)

	return sentenceOf(reason)
}

// Error returns the kind's text and the reason. A failure behind the
// refusal follows. Each comes after a colon.
//
// Returns:
//   - string: the text such as "invalid setting: choose a template".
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

// reasonsOf returns the reason of each refusal in an error's tree in order.
//
// Parameters:
//   - err: the error.
//
// Returns:
//   - []string: the reasons.
func reasonsOf(err error) []string {
	switch wrapper := err.(type) { //nolint:errorlint // The walk unwraps each error itself.
	case *Error:
		return []string{wrapper.cause.Error()}
	case interface{ Unwrap() error }:
		return reasonsOf(wrapper.Unwrap())
	case interface{ Unwrap() []error }:
		var reasons []string

		for _, wrapped := range wrapper.Unwrap() {
			reasons = append(reasons, reasonsOf(wrapped)...)
		}

		return reasons
	default:
		return nil
	}
}

// sentenceOf turns a reason into a sentence. The name gpsu stays in lowercase.
//
// Parameters:
//   - reason: the reason such as "choose a template".
//
// Returns:
//   - string: the sentence such as "Choose a template.", or "" for no reason.
func sentenceOf(reason string) string {
	if reason == "" {
		return ""
	}

	reason = strings.TrimSuffix(reason, ".") + "."
	if strings.HasPrefix(reason, "gpsu") {
		return reason
	}

	first, size := utf8.DecodeRuneInString(reason)

	return string(unicode.ToUpper(first)) + reason[size:]
}
