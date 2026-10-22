// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// Logger records what a notifier does. Messages are static. The args are
// key-value pairs.
type Logger interface {
	// Warn records a notification that could not be sent.
	//
	// Parameters:
	//   - ctx: the request scope.
	//   - msg: the static message.
	//   - args: key-value pairs.
	Warn(ctx context.Context, msg string, args ...any)
}

// Notifier delivers events to targets. Each target has its own queue and
// worker, and its own rate limit.
type Notifier struct {
	// log records failed sends.
	log Logger

	// workers send to each target.
	workers []*worker

	// dropped counts events dropped because a queue was full.
	dropped atomic.Int64

	// retryAfter is how long a failed send waits before its one retry.
	retryAfter time.Duration
}

// worker sends to one target.
type worker struct {
	// last is when the bucket was last filled.
	last time.Time

	// sender sends to the target.
	sender *sender

	// queue holds events waiting to be sent.
	queue chan Event

	// tokens are the sends the rate limit allows now.
	tokens float64

	// held counts events the rate limit held back since the last send.
	held int
}

// Delivery limits.
const (
	// queueLength is how many events wait for each target.
	queueLength = 32

	// burst is how many events a target can take at once.
	burst = 5

	// refill is how long the rate limit takes to allow one more send. With
	// burst, a target gets at most 20 events an hour once a burst is spent.
	refill = 3 * time.Minute

	// defaultRetryAfter is how long a failed send waits before its one
	// retry.
	defaultRetryAfter = 5 * time.Second

	// flushTimeout bounds sending what is queued when gpsu stops.
	flushTimeout = 5 * time.Second
)

// Log keys.
const (
	keyTarget = "target"
	keyError  = "error"
)

// New prepares to send to each target.
//
// Parameters:
//   - targets: the targets.
//   - policy: where targets may send.
//   - log: records failed sends.
//
// Returns:
//   - *Notifier: the notifier.
//   - error: [ErrTarget] for the first target that cannot be used.
func New(targets []Target, policy Policy, log Logger) (*Notifier, error) {
	notifier := &Notifier{
		log: log, workers: make([]*worker, 0, len(targets)), dropped: atomic.Int64{}, retryAfter: defaultRetryAfter,
	}

	for _, target := range targets {
		sender, err := newSender(target, policy)
		if err != nil {
			return nil, err
		}

		notifier.workers = append(notifier.workers, &worker{
			last: time.Time{}, sender: sender, queue: make(chan Event, queueLength), tokens: burst, held: 0,
		})
	}

	return notifier, nil
}

// Dropped returns how many events were dropped because a target's queue was
// full.
//
// Returns:
//   - int64: the count.
func (n *Notifier) Dropped() int64 {
	return n.dropped.Load()
}

// Notify queues an event for every target whose minimum severity it meets.
// It never blocks. A full queue drops the event.
//
// Parameters:
//   - event: the event.
func (n *Notifier) Notify(event Event) {
	for _, target := range n.workers {
		if event.Severity < target.sender.target.MinSeverity {
			continue
		}

		select {
		case target.queue <- event:
		default:
			n.dropped.Add(1)
		}
	}
}

// Run sends queued events until ctx ends. It then sends what is still
// queued, for a few seconds at most, and returns.
//
// Parameters:
//   - ctx: ends the notifier.
func (n *Notifier) Run(ctx context.Context) {
	var running sync.WaitGroup

	for _, target := range n.workers {
		running.Go(func() { n.serve(ctx, target) })
	}

	running.Wait()
}

// deliver sends one event within the target's rate limit, retrying once.
// An event the rate limit holds back is counted, and the next one sent says
// how many were held.
//
// Parameters:
//   - ctx: cancellation for the send.
//   - target: the target's worker.
//   - event: the event.
func (n *Notifier) deliver(ctx context.Context, target *worker, event *Event) {
	if !target.take(time.Now()) {
		target.held++

		return
	}

	if target.held > 0 {
		event.Message += fmt.Sprintf("\n\nThe rate limit held back earlier notifications: %d.", target.held)

		target.held = 0
	}

	err := target.sender.send(ctx, event)
	if err != nil && ctx.Err() == nil {
		select {
		case <-time.After(n.retryAfter):
			err = target.sender.send(ctx, event)
		case <-ctx.Done():
		}
	}

	if err != nil {
		n.log.Warn(ctx, "Sending a notification failed", keyTarget, target.sender.target.Name, keyError, err)
	}
}

// flush sends what a target still has queued once ctx has ended, for a few
// seconds at most.
//
// Parameters:
//   - ctx: the ended context, whose values are kept.
//   - target: the target's worker.
//   - first: an event already taken from the queue, or nil.
func (n *Notifier) flush(ctx context.Context, target *worker, first *Event) {
	flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), flushTimeout)
	defer cancel()

	if first != nil {
		n.deliver(flushCtx, target, first)
	}

	for {
		select {
		case event := <-target.queue:
			n.deliver(flushCtx, target, &event)
		default:
			return
		}
	}
}

// serve sends one target's events until ctx ends, then flushes its queue.
//
// Parameters:
//   - ctx: ends the worker.
//   - target: the target's worker.
func (n *Notifier) serve(ctx context.Context, target *worker) {
	for {
		select {
		case event := <-target.queue:
			if ctx.Err() != nil {
				n.flush(ctx, target, &event)

				return
			}

			n.deliver(ctx, target, &event)
		case <-ctx.Done():
			n.flush(ctx, target, nil)

			return
		}
	}
}

// take spends one send from the target's rate limit, refilling it first.
//
// Parameters:
//   - now: the time.
//
// Returns:
//   - bool: false when the limit allows no send now.
func (w *worker) take(now time.Time) bool {
	if !w.last.IsZero() {
		w.tokens = min(burst, w.tokens+float64(now.Sub(w.last))/float64(refill))
	}

	w.last = now

	if w.tokens < 1 {
		return false
	}

	w.tokens--

	return true
}
