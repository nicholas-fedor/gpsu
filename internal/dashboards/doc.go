// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package dashboards keeps the dashboards users build from widgets.
//
// A dashboard belongs to the user who built it. Its owner may share it, so
// everyone allowed to see shared dashboards sees it read only, and only its
// owner and admins may change it. Building, sharing, and how many dashboards
// and widgets a user may have all follow the access settings. A widget names
// its series by metric and key rather than by stored ID, so a layout still
// means the same after a restore. Whether a viewer may chart a widget's
// series is decided when the series are read, not here, so a dashboard
// shared with someone who may not see a metric shows them the rest.
package dashboards
