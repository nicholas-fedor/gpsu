// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package refusal carries why a request was refused in words its user can
// act on.
//
// A domain package refuses with [Newf] and its own sentinel as the kind.
// [errors.Is] still matches the sentinel and any error the reason wraps. A
// caller that passes a refusal on wraps it with %w. A caller with several joins
// them with [errors.Join]. The web pages and the API then read the reason with
// [Reason] or [Sentence], however deep the refusal sits. They never take apart
// an error's text.
package refusal
