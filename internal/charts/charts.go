// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package charts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/access"
	"github.com/nicholas-fedor/gpsu/internal/auth"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Config is what a [Service] needs.
type Config struct {
	// Store keeps the readings.
	Store *store.Store

	// Access gives the limits.
	Access *access.Service

	// Now returns the current time.
	Now func() time.Time

	// Retention says how long raw readings are kept. Older ranges read the
	// five-minute summaries.
	Retention store.Retentions
}

// Query asks for some series' readings.
type Query struct {
	// From is the first time wanted, or zero for a day before To.
	From time.Time

	// To is the first time not wanted, or zero for now.
	To time.Time

	// IDs are the series.
	IDs []int64

	// Points is about how many points each series should have, or 0 for
	// the default.
	Points int
}

// Line is one series' readings.
type Line struct {
	// Buckets are its readings from the oldest. Each step that holds any
	// readings has one bucket.
	Buckets []store.Bucket `json:"buckets"`

	// Series describes it.
	Series SeriesInfo `json:"series"`
}

// Result is the readings a chart draws.
type Result struct {
	// From is the first time covered once the role's limit applies.
	From time.Time `json:"from"`

	// To is the first time not covered.
	To time.Time `json:"to"`

	// Lines are the series in the order asked for.
	Lines []Line `json:"lines"`

	// StepSeconds is the time each bucket covers.
	StepSeconds float64 `json:"stepSeconds"`

	// Summarized reports buckets built from five-minute summaries.
	Summarized bool `json:"summarized"`
}

// Service serves chartable series and their readings.
type Service struct {
	// cfg is the configuration.
	cfg Config
}

// Points per series.
const (
	// defaultPoints is the points a query gets when it names none.
	defaultPoints = 300

	// maxPoints is the most points a query may ask for.
	maxPoints = 2000
)

// Ranges.
const (
	// defaultRange is the range a query without a start gets.
	defaultRange = 24 * time.Hour

	// nearSummary is the shortest step that is rounded up to a summary. The
	// rounding costs a chart at most a tenth of its points.
	nearSummary = store.SummaryLength * 9 / 10

	// maxSeries is the most series an admin's query may name.
	maxSeries = 24
)

// Errors.
var (
	// ErrInvalid reports a query that cannot be answered.
	ErrInvalid = errors.New("charts: invalid query")

	// ErrForbidden reports a series the caller's role may not chart.
	ErrForbidden = errors.New("charts: not allowed for this role")

	// ErrNotFound reports a series that does not exist.
	ErrNotFound = errors.New("charts: series not found")
)

// New returns a service.
//
// Parameters:
//   - cfg: the store, limits, clock, and retention.
//
// Returns:
//   - *Service: the service.
func New(cfg Config) *Service {
	return &Service{cfg: cfg}
}

// Step returns the time each point of a chart covers. A step of about five
// minutes or more is a whole number of five-minute summaries. The chart then
// reads those instead of every raw reading. A range shorter than five minutes
// keeps its step.
//
// Parameters:
//   - span: the chart's range.
//   - points: about how many points each series should have. It is at least 1.
//
// Returns:
//   - [time.Duration]: the step. It is at least a second.
func Step(span time.Duration, points int) time.Duration {
	step := max(span/time.Duration(points), time.Second).Truncate(time.Second)

	// No summary may start within a range shorter than one. Its chart would
	// then be empty.
	if step < nearSummary || span < store.SummaryLength {
		return step
	}

	return (step + store.SummaryLength - 1).Truncate(store.SummaryLength)
}

// Catalog returns a server's series that a role may chart.
//
// Parameters:
//   - ctx: cancellation.
//   - server: the server's name.
//   - policy: the caller's role's policy.
//
// Returns:
//   - []SeriesInfo: the series by metric and key.
//   - error: a failed query.
func (s *Service) Catalog(ctx context.Context, server string, policy access.Policy) ([]SeriesInfo, error) {
	stored, err := s.cfg.Store.ListSeries(ctx, server)
	if err != nil {
		return nil, fmt.Errorf("charts: %w", err)
	}

	catalog := make([]SeriesInfo, 0, len(stored))

	for i := range stored {
		info, capability, ok := infoOf(&stored[i])
		if ok && policy.Can(capability) {
			catalog = append(catalog, info)
		}
	}

	return catalog, nil
}

// Control returns how much of each point's time the iDRAC ran a server's fans.
// It covers the same range and points as [Service.Read] does for the same
// query.
//
// Parameters:
//   - ctx: cancellation.
//   - policy: the caller's role's policy.
//   - server: the server's name.
//   - query: the range and points. Its series are ignored.
//
// Returns:
//   - []store.ControlBucket: the points that hold ticks. They come oldest
//     first.
//   - error: [ErrInvalid], [ErrForbidden], or a failed query.
func (s *Service) Control(
	ctx context.Context, policy access.Policy, server string, query Query,
) ([]store.ControlBucket, error) {
	if !policy.Can(access.ChartControl) {
		return nil, ErrForbidden
	}

	result, window, err := s.window(ctx, policy, query)
	if err != nil {
		return nil, err
	}

	read := s.cfg.Store.SampleControl
	if result.Summarized {
		read = s.cfg.Store.RollupControl
	}

	buckets, err := read(ctx, server, window)
	if err != nil {
		return nil, fmt.Errorf("charts: %w", err)
	}

	return buckets, nil
}

// Read returns the readings of some series.
//
// Parameters:
//   - ctx: cancellation.
//   - policy: the caller's role's policy.
//   - query: the series, range, and points.
//
// Returns:
//   - Result: the readings.
//   - error: [ErrInvalid], [ErrForbidden], [ErrNotFound], or a failed query.
func (s *Service) Read(ctx context.Context, policy access.Policy, query Query) (Result, error) {
	err := s.checkCount(ctx, policy, len(query.IDs))
	if err != nil {
		return Result{}, err
	}

	result, window, err := s.window(ctx, policy, query)
	if err != nil {
		return Result{}, err
	}

	read := s.cfg.Store.ReadingBuckets

	if result.Summarized {
		read = s.cfg.Store.RollupBuckets
	}

	for _, id := range query.IDs {
		info, err := s.chartable(ctx, policy, id)
		if err != nil {
			return Result{}, err
		}

		buckets, err := read(ctx, id, window)
		if err != nil {
			return Result{}, fmt.Errorf("charts: %w", err)
		}

		result.Lines = append(result.Lines, Line{Buckets: buckets, Series: info})
	}

	return result, nil
}

// Step returns the time each bucket covers.
//
// Returns:
//   - [time.Duration]: the time.
func (r *Result) Step() time.Duration {
	return time.Duration(r.StepSeconds * float64(time.Second))
}

// chartable returns a series the role may chart.
//
// Parameters:
//   - ctx: cancellation.
//   - policy: the caller's role's policy.
//   - id: the series.
//
// Returns:
//   - SeriesInfo: the series.
//   - error: [ErrForbidden], [ErrNotFound], or a failed query.
func (s *Service) chartable(ctx context.Context, policy access.Policy, id int64) (SeriesInfo, error) {
	stored, err := s.cfg.Store.GetSeries(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return SeriesInfo{}, ErrNotFound
	}

	if err != nil {
		return SeriesInfo{}, fmt.Errorf("charts: %w", err)
	}

	info, capability, ok := infoOf(&stored)
	if !ok {
		return SeriesInfo{}, ErrNotFound
	}

	if !policy.Can(capability) {
		return SeriesInfo{}, ErrForbidden
	}

	return info, nil
}

// checkCount refuses a query without series or with more than the role may
// chart at once.
//
// Parameters:
//   - ctx: cancellation.
//   - policy: the caller's role's policy.
//   - count: the series asked for.
//
// Returns:
//   - error: [ErrInvalid], or a failure to read the limits.
func (s *Service) checkCount(ctx context.Context, policy access.Policy, count int) error {
	most := maxSeries

	if policy.Role != auth.RoleAdmin {
		limits, err := s.cfg.Access.Limits(ctx)
		if err != nil {
			return fmt.Errorf("charts: %w", err)
		}

		most = limits.SeriesPerChart
	}

	if count == 0 || count > most {
		return fmt.Errorf("%w: ask for 1 to %d series", ErrInvalid, most)
	}

	return nil
}

// window decides a query's range, step, and source. The range is cut to
// what the role may look back on. The source is five-minute summaries when
// the step is five minutes or more. A range that starts before the oldest raw
// readings kept gets such a step.
//
// Parameters:
//   - ctx: cancellation.
//   - policy: the caller's role's policy.
//   - query: the query.
//
// Returns:
//   - Result: the range, step, and source. It has no lines.
//   - store.Window: the same range and step for the store.
//   - error: [ErrInvalid] for a range or points that make no sense, or a
//     failed query.
func (s *Service) window(ctx context.Context, policy access.Policy, query Query) (Result, store.Window, error) {
	now := s.cfg.Now()

	from, to, points, err := bounds(query, now)
	if err != nil {
		return Result{}, store.Window{}, err
	}

	kept, err := s.cfg.Retention.Retention(ctx)
	if err != nil {
		return Result{}, store.Window{}, fmt.Errorf("charts: %w", err)
	}

	if earliest := now.Add(-policy.Clamp(now.Sub(from))); from.Before(earliest) {
		from = earliest
		if from.After(to) {
			from = to
		}
	}

	step := Step(to.Sub(from), points)
	if from.Before(now.Add(-kept.Raw)) {
		step = max(step, store.SummaryLength)
	}

	return Result{
		From: from, To: to, Lines: []Line{}, StepSeconds: step.Seconds(), Summarized: step >= store.SummaryLength,
	}, store.Window{From: from, To: to, Step: step}, nil
}

// bounds reads a query's range and points. It fills in the defaults.
//
// Parameters:
//   - query: the query.
//   - now: the current time.
//
// Returns:
//   - from: the first time wanted.
//   - to: the first time not wanted. It is at most now.
//   - points: about how many points each series should have.
//   - err: [ErrInvalid] for a range or points that make no sense.
//
//nolint:nonamedreturns // Same-type returns need names.
func bounds(query Query, now time.Time) (from, to time.Time, points int, err error) {
	to = query.To
	if to.IsZero() || to.After(now) {
		to = now
	}

	from = query.From
	if from.IsZero() {
		from = to.Add(-defaultRange)
	}

	points = query.Points
	if points == 0 {
		points = defaultPoints
	}

	if !from.Before(to) || points < 1 || points > maxPoints {
		return time.Time{}, time.Time{}, 0, fmt.Errorf("%w: from must come before to, and points must be 1 to %d",
			ErrInvalid, maxPoints)
	}

	return from, to, points, nil
}
