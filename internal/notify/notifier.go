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
// worker, and its own rate limit. Its targets can change while it runs.
type Notifier struct {
	// log records failed sends.
	log Logger

	// launch runs a worker until Run ends, or is nil before Run starts.
	launch func(target *worker)

	// workers send to each target, by name.
	workers map[string]*worker

	// policy limits where targets may send.
	policy Policy

	// running counts the running workers.
	running sync.WaitGroup

	// dropped counts events dropped because a queue was full.
	dropped atomic.Int64

	// retryAfter is how long a failed send waits before its one retry.
	retryAfter time.Duration

	// mu guards launch, workers, and stopped.
	mu sync.Mutex

	// stopped reports that Run is ending, so no worker may start.
	stopped bool
}

// worker sends to one target.
type worker struct {
	// last is when the bucket was last filled.
	last time.Time

	// sender sends to the target.
	sender *sender

	// stop ends the worker, or is nil before it starts.
	stop context.CancelFunc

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
		log: log, launch: nil, workers: map[string]*worker{}, policy: policy, running: sync.WaitGroup{},
		dropped: atomic.Int64{}, retryAfter: defaultRetryAfter, mu: sync.Mutex{}, stopped: false,
	}

	err := notifier.Set(targets)
	if err != nil {
		return nil, err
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
	n.mu.Lock()
	defer n.mu.Unlock()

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
	n.mu.Lock()

	n.launch = func(target *worker) {
		workerCtx, stop := context.WithCancel(ctx)

		target.stop = stop

		n.running.Go(func() {
			defer stop()

			n.serve(workerCtx, target)
		})
	}

	for _, target := range n.workers {
		n.start(target)
	}

	n.mu.Unlock()

	<-ctx.Done()

	n.mu.Lock()

	n.stopped = true
	n.mu.Unlock()

	n.running.Wait()
}

// Send sends one event to one target now, outside its queue and rate limit,
// such as for a test from the web UI.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - target: the target.
//   - event: the event.
//
// Returns:
//   - error: [ErrTarget] for a target that cannot be used, or the send's
//     failure, which never holds the target's URL.
func (n *Notifier) Send(ctx context.Context, target Target, event *Event) error {
	sender, err := newSender(target, n.policy)
	if err != nil {
		return err
	}

	return sender.send(ctx, event)
}

// Set replaces the targets. A target whose URL and minimum severity are
// unchanged keeps its queue and its rate limit. A removed target stops once
// it has sent what it holds.
//
// Parameters:
//   - targets: the targets, each with a name of its own.
//
// Returns:
//   - error: [ErrTarget] for the first target that cannot be used. The
//     targets are then left as they were.
func (n *Notifier) Set(targets []Target) error {
	senders := make([]*sender, 0, len(targets))

	for _, target := range targets {
		sender, err := newSender(target, n.policy)
		if err != nil {
			return err
		}

		senders = append(senders, sender)
	}

	n.mu.Lock()
	defer n.mu.Unlock()

	old, next := n.workers, make(map[string]*worker, len(senders))

	for _, sender := range senders {
		if kept, ok := old[sender.target.Name]; ok && kept.sender.target == sender.target {
			next[sender.target.Name] = kept
			delete(old, sender.target.Name)

			continue
		}

		added := &worker{
			last: time.Time{}, sender: sender, stop: nil, queue: make(chan Event, queueLength), tokens: burst, held: 0,
		}

		next[sender.target.Name] = added
		n.start(added)
	}

	for _, removed := range old {
		if removed.stop != nil {
			removed.stop()
		}
	}

	n.workers = next

	return nil
}

// deliver sends one event within the target's rate limit, retrying once.
// An event the rate limit holds back is counted, and the next one sent says
// how many were held.
//
// Parameters:
//   - stopping: ends when the worker stops, which skips the retry.
//   - sending: bounds the send. A send already under way finishes even as
//     the worker stops.
//   - target: the target's worker.
//   - event: the event.
func (n *Notifier) deliver(stopping, sending context.Context, target *worker, event *Event) {
	if !target.take(time.Now()) {
		target.held++

		return
	}

	if target.held > 0 {
		event.Message += fmt.Sprintf("\n\nThe rate limit held back earlier notifications: %d.", target.held)

		target.held = 0
	}

	err := target.sender.send(sending, event)
	if err != nil && stopping.Err() == nil {
		select {
		case <-time.After(n.retryAfter):
			err = target.sender.send(sending, event)
		case <-stopping.Done():
		}
	}

	if err != nil {
		n.log.Warn(sending, "Sending a notification failed", keyTarget, target.sender.target.Name, keyError, err)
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
		n.deliver(flushCtx, flushCtx, target, first)
	}

	for {
		select {
		case event := <-target.queue:
			n.deliver(flushCtx, flushCtx, target, &event)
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

			n.deliver(ctx, context.WithoutCancel(ctx), target, &event)
		case <-ctx.Done():
			n.flush(ctx, target, nil)

			return
		}
	}
}

// start runs a worker when Run is running. The caller holds n.mu.
//
// Parameters:
//   - target: the worker.
func (n *Notifier) start(target *worker) {
	if n.launch == nil || n.stopped {
		return
	}

	n.launch(target)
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
