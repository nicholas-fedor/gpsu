// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import "bytes"

// stripJSONC turns JSON with comments into JSON. It drops line and block
// comments outside strings. It also drops a comma before a closing brace or
// bracket. VS Code reads its theme files that way.
//
// Parameters:
//   - data: the JSONC.
//
// Returns:
//   - []byte: the JSON.
func stripJSONC(data []byte) []byte {
	out := make([]byte, 0, len(data))

	for i := 0; i < len(data); i++ {
		switch data[i] {
		case '"':
			end := stringEnd(data, i)

			out = append(out, data[i:end]...)
			i = end - 1
		case '/':
			end, comment := commentEnd(data, i)
			if comment {
				i = end - 1
			} else {
				out = append(out, data[i])
			}
		case '}', ']':
			out = append(dropComma(out), data[i])
		default:
			out = append(out, data[i])
		}
	}

	return out
}

// commentEnd returns the index just past a comment.
//
// Parameters:
//   - data: the JSONC.
//   - start: the index of a slash.
//
// Returns:
//   - int: the index after the comment. A line comment ends before its
//     newline. A comment that never closes ends the text.
//   - bool: false when the slash starts no comment.
func commentEnd(data []byte, start int) (int, bool) {
	if start+1 >= len(data) {
		return start, false
	}

	switch data[start+1] {
	case '/':
		end := bytes.IndexByte(data[start:], '\n')
		if end < 0 {
			return len(data), true
		}

		return start + end, true
	case '*':
		end := bytes.Index(data[start+2:], []byte("*/"))
		if end < 0 {
			return len(data), true
		}

		return start + 2 + end + 2, true //nolint:mnd // Past the opening and the closing marks.
	default:
		return start, false
	}
}

// stringEnd returns the index just past a JSON string.
//
// Parameters:
//   - data: the JSON.
//   - start: the index of the string's opening quote.
//
// Returns:
//   - int: the index after its closing quote, or len(data) when it never
//     closes.
func stringEnd(data []byte, start int) int {
	for i := start + 1; i < len(data); i++ {
		switch data[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		default:
		}
	}

	return len(data)
}

// dropComma removes a trailing comma and the space after it.
//
// Parameters:
//   - out: the JSON so far.
//
// Returns:
//   - []byte: the JSON without the comma.
func dropComma(out []byte) []byte {
	end := len(out)
	for end > 0 && (out[end-1] == ' ' || out[end-1] == '\t' || out[end-1] == '\n' || out[end-1] == '\r') {
		end--
	}

	if end > 0 && out[end-1] == ',' {
		return append(out[:end-1], out[end:]...)
	}

	return out
}
