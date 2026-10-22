// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package dashboards keeps the dashboards users build from widgets.
//
// A dashboard belongs to the user who built it. Its owner may share it.
// Everyone allowed to see shared dashboards then sees it read only. Only its
// owner and admins may change it.
//
// The access settings decide who may build and share dashboards. They also
// cap how many dashboards and widgets a user may have.
//
// A widget names its series by metric and key rather than by stored ID. A
// layout therefore means the same after a restore. Whether a viewer may chart
// a widget's series is decided when the series are read, not here. A
// dashboard shared with someone who may not see a metric still shows them the
// rest.
package dashboards
