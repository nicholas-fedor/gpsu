// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package metrics

import (
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/metrics/mocks"
)

// TestRegisterStore covers each store metric reading its own value.
func TestRegisterStore(t *testing.T) {
	t.Parallel()

	writer := mocks.NewMockStoreWriter(t)
	writer.EXPECT().Dropped().Return(1)
	writer.EXPECT().Failed().Return(2)
	writer.EXPECT().MaintenanceFailures().Return(3)
	writer.EXPECT().LastMaintenance().Return(time.Unix(4000, 0))

	registry := prometheus.NewRegistry()
	RegisterStore(registry, writer)

	require.NoError(t, testutil.GatherAndCompare(registry, strings.NewReader(`
# HELP gpsu_store_dropped_samples_total Samples not stored because the write queue was full.
# TYPE gpsu_store_dropped_samples_total counter
gpsu_store_dropped_samples_total 1
# HELP gpsu_store_failed_samples_total Samples lost to a failed write.
# TYPE gpsu_store_failed_samples_total counter
gpsu_store_failed_samples_total 2
# HELP gpsu_store_last_maintenance_success_timestamp_seconds When hourly maintenance last succeeded, or 0 before the first success since the start.
# TYPE gpsu_store_last_maintenance_success_timestamp_seconds gauge
gpsu_store_last_maintenance_success_timestamp_seconds 4000
# HELP gpsu_store_maintenance_failures_total Hourly maintenance passes that failed.
# TYPE gpsu_store_maintenance_failures_total counter
gpsu_store_maintenance_failures_total 3
`)))
}
