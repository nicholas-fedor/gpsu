// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"context"
	"crypto/rand"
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

// Notifier delivers events to targets. Each target has its own queue,
// worker, and rate limit. Its targets can change while it runs.
type Notifier struct {
	// log records failed sends.
	log Logger

	// launch runs a worker until Run ends, or is nil before Run starts.
	launch func(target *worker)

	// history saves each notification and its outcomes, or is nil.
	history *historian

	// workers maps each target's name to the worker that sends to it.
	workers map[string]*worker

	// policy limits where targets may send.
	policy Policy

	// running counts the running workers.
	running sync.WaitGroup

	// dropped counts events dropped because a queue was full.
	dropped atomic.Int64

	// retry is how a failed send is tried again.
	retry backoff

	// mu guards launch, workers, policy, and stopped.
	mu sync.Mutex

	// stopped reports that Run is ending. No worker may start then.
	stopped bool
}

// backoff is how a failed send is tried again. Each wait doubles the one
// before, up to the longest.
type backoff struct {
	// first is the wait before the first retry.
	first time.Duration

	// longest caps each wait.
	longest time.Duration

	// within is how long after its first try a send is still tried again.
	within time.Duration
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

	// retryFirst is the wait before a failed send's first retry.
	retryFirst = 5 * time.Second

	// retryLongest caps the wait between retries.
	retryLongest = 5 * time.Minute

	// retryGrowth is how many times longer each wait between retries is
	// than the one before.
	retryGrowth = 2

	// retryWithin is how long a failed send is tried again. An outage of the
	// network that gpsu shares with a target can last that long.
	retryWithin = time.Hour

	// lateAfter is how long after it happened an event's message says when
	// it happened.
	lateAfter = time.Minute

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
//   - history: keeps each notification and its outcomes, or is nil.
//
// Returns:
//   - *Notifier: the notifier.
//   - error: [ErrTarget] for the first target that cannot be used.
func New(targets []Target, policy Policy, log Logger, history History) (*Notifier, error) {
	notifier := &Notifier{
		log: log, launch: nil, history: newHistorian(history, log), workers: map[string]*worker{}, policy: policy,
		running: sync.WaitGroup{},
		dropped: atomic.Int64{}, retry: backoff{first: retryFirst, longest: retryLongest, within: retryWithin},
		mu: sync.Mutex{}, stopped: false,
	}

	err := notifier.Set(targets, policy)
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

	var takers []*worker

	for _, target := range n.workers {
		if event.Severity >= target.sender.target.MinSeverity {
			takers = append(takers, target)
		}
	}

	if n.history != nil {
		event.id = rand.Text()

		record := recordFor(&event, takers)
		n.history.add(&record)
	}

	for _, target := range takers {
		select {
		case target.queue <- event:
		default:
			n.dropped.Add(1)

			dropped := Delivery{Target: target.sender.target.Name, Outcome: OutcomeDropped, Reason: ""}
			n.history.outcome(event.id, dropped)
		}
	}
}

// Run sends queued events until ctx ends. It then sends what is still
// queued for a few seconds at most. Then it returns.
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

	historyCtx, stopHistory := context.WithCancel(context.WithoutCancel(ctx))

	var recording sync.WaitGroup

	if n.history != nil {
		recording.Go(func() { n.history.run(historyCtx) })
	}

	<-ctx.Done()

	n.mu.Lock()

	n.stopped = true
	n.mu.Unlock()

	n.running.Wait()
	stopHistory()
	recording.Wait()
}

// Send sends one event to one target now. It skips the target's queue and
// rate limit. A test from the web UI uses it.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - target: the target.
//   - event: the event.
//
// Returns:
//   - error: [ErrTarget] for a target that cannot be used, or the send's
//     failure. The failure never holds the target's URL.
func (n *Notifier) Send(ctx context.Context, target Target, event *Event) error {
	n.mu.Lock()

	policy := n.policy
	n.mu.Unlock()

	sender, err := newSender(target, policy)
	if err != nil {
		return err
	}

	if n.history != nil {
		event.id = rand.Text()

		record := Record{
			Time: event.Time, ID: event.id, Server: event.Server, Title: event.Title, Severity: event.Severity,
			Deliveries: []Delivery{{Target: target.Name, Outcome: OutcomePending, Reason: ""}},
		}
		n.history.add(&record)
	}

	err = sender.send(ctx, event)
	n.history.outcome(event.id, outcomeOf(target.Name, err))

	return err
}

// Set replaces the targets and where they may send. A target whose URL and
// minimum severity are unchanged keeps its queue and its rate limit while
// the policy stays the same. A removed target stops once it has sent what it
// holds.
//
// Parameters:
//   - targets: the targets, each with a name of its own.
//   - policy: where targets may send.
//
// Returns:
//   - error: [ErrTarget] for the first target that cannot be used. The
//     targets and the policy are then left as they were.
func (n *Notifier) Set(targets []Target, policy Policy) error {
	senders := make([]*sender, 0, len(targets))

	for _, target := range targets {
		sender, err := newSender(target, policy)
		if err != nil {
			return fmt.Errorf("target %s: %w", target.Name, err)
		}

		senders = append(senders, sender)
	}

	n.mu.Lock()
	defer n.mu.Unlock()

	old, next := n.workers, make(map[string]*worker, len(senders))

	for _, sender := range senders {
		kept, ok := old[sender.target.Name]
		if ok && kept.sender.target == sender.target && kept.sender.policy.equal(&policy) {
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

	n.workers, n.policy = next, policy

	return nil
}

// deliver sends one event within the target's rate limit. An event the rate
// limit holds back is counted. The next one sent says how many were held. A
// failed send is tried again 5 s later, then after twice the wait before, up
// to 5 minutes apart, for up to an hour. The events behind it wait, so a
// target receives them in order. A message sent a minute or more after its
// event says how long ago that happened.
//
// Parameters:
//   - stopping: ends when the worker stops. That ends the retries.
//   - sending: bounds the send. A send already under way finishes even as
//     the worker stops.
//   - target: the target's worker.
//   - event: the event.
func (n *Notifier) deliver(stopping, sending context.Context, target *worker, event *Event) {
	name := target.sender.target.Name

	if !target.take(time.Now()) {
		target.held++

		n.history.outcome(event.id, Delivery{Target: name, Outcome: OutcomeHeld, Reason: ""})

		return
	}

	if target.held > 0 {
		event.Message += fmt.Sprintf("\n\nThe rate limit held back earlier notifications: %d.", target.held)

		target.held = 0
	}

	err := target.sender.send(sending, event)
	if err != nil {
		n.log.Warn(sending, "Sending a notification failed", keyTarget, name, keyError, err)

		err = n.resend(stopping, sending, target.sender, event, err)
	}

	n.history.outcome(event.id, outcomeOf(name, err))

	if err != nil {
		n.log.Warn(sending, "A notification was not sent", keyTarget, name, keyError, err)
	}
}

// flush sends what a target still has queued once ctx has ended. It sends
// for a few seconds at most.
//
// Parameters:
//   - ctx: the ended context. Its values are kept.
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

// resend tries a failed send again on the notifier's schedule. It stops once
// the send works, the schedule runs out, or the worker stops. A try a minute
// or more after the event happened says how long ago that was.
//
// Parameters:
//   - stopping: ends when the worker stops. That ends the retries.
//   - sending: bounds each send.
//   - sender: sends to the target.
//   - event: the event.
//   - err: the first send's failure.
//
// Returns:
//   - error: the last try's failure, or nil once the event is sent.
func (n *Notifier) resend(stopping, sending context.Context, sender *sender, event *Event, err error) error {
	message, started := event.Message, time.Now()

	for wait := n.retry.first; err != nil && time.Since(started)+wait <= n.retry.within; {
		select {
		case <-time.After(wait):
		case <-stopping.Done():
			return err
		}

		event.Message = message
		if late := time.Since(event.Time); !event.Time.IsZero() && late >= lateAfter {
			event.Message += "\n\nThis happened " + span(late) + " ago. gpsu could not send it sooner."
		}

		err = sender.send(sending, event)
		wait = min(retryGrowth*wait, n.retry.longest)
	}

	return err
}

// serve sends one target's events until ctx ends. It then flushes its queue.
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

// take refills the target's rate limit and then spends one send from it.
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

// outcomeOf describes a send's result for the history.
//
// Parameters:
//   - target: the target's name.
//   - err: the send's failure, or nil.
//
// Returns:
//   - Delivery: the outcome.
func outcomeOf(target string, err error) Delivery {
	if err != nil {
		return Delivery{Target: target, Outcome: OutcomeFailed, Reason: err.Error()}
	}

	return Delivery{Target: target, Outcome: OutcomeSent, Reason: ""}
}

// recordFor starts a history record for an event. The record is pending at
// each target that takes it.
//
// Parameters:
//   - event: the event.
//   - takers: the targets whose minimum severity it meets.
//
// Returns:
//   - Record: the record.
func recordFor(event *Event, takers []*worker) Record {
	deliveries := make([]Delivery, 0, len(takers))
	for _, target := range takers {
		deliveries = append(deliveries,
			Delivery{Target: target.sender.target.Name, Outcome: OutcomePending, Reason: ""})
	}

	return Record{
		Time: event.Time, ID: event.id, Server: event.Server, Title: event.Title, Deliveries: deliveries,
		Severity: event.Severity,
	}
}
