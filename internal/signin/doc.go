// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package signin keeps the limits on signing in. They are how long a browser
// stays signed in and how failed sign-ins slow down. Admins change them while
// gpsu runs. Each limit an admin leaves unset keeps its default.
//
// A browser login ends at the earlier of two times. One is the idle timeout
// after the login was last used. The other is the session length after it
// began. A change to either signs out at once every browser past its new
// end.
//
// A username that fails to sign in several times in a row waits before its
// next attempt. The first wait doubles with each later failure up to the
// longest wait.
package signin
