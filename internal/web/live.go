// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"sync"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// Live keeps each server's latest sample and passes every sample on to the
// event streams. It never blocks the controller that records.
type Live struct {
	// latest is each server's latest sample.
	latest map[string]Sample

	// subscribers are the event streams' channels, with the user each stream
	// belongs to.
	subscribers map[chan Sample]string

	// servers are the controlled servers, in configuration order.
	servers []Server

	// mu guards latest, subscribers, and closed.
	mu sync.RWMutex

	// closed reports that Close ran, so no stream may subscribe.
	closed bool
}

// Server is a controlled server as the API lists it.
type Server struct {
	// Name identifies the server.
	Name string `json:"name"`

	// IntervalSeconds is the time between control ticks.
	IntervalSeconds float64 `json:"intervalSeconds"`

	// Observe reports a server whose fans gpsu never commands.
	Observe bool `json:"observe"`
}

// subscriberBuffer is how many samples wait for a slow event stream before
// newer ones are dropped.
const subscriberBuffer = 64

var _ control.Recorder = (*Live)(nil)

// NewLive returns the live state of the servers.
//
// Parameters:
//   - servers: the controlled servers.
//
// Returns:
//   - *Live: the live state.
func NewLive(servers []Server) *Live {
	return &Live{
		latest:      make(map[string]Sample, len(servers)),
		subscribers: make(map[chan Sample]string),
		servers:     servers,
		mu:          sync.RWMutex{},
		closed:      false,
	}
}

// Close ends every event stream and refuses new ones. Call it before the
// server shuts down, since a shutdown waits for open streams.
func (l *Live) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.closed {
		return
	}

	l.closed = true

	for subscriber := range l.subscribers {
		close(subscriber)
		delete(l.subscribers, subscriber)
	}
}

// Closed reports that Close ran.
//
// Returns:
//   - bool: true once the event streams have ended.
func (l *Live) Closed() bool {
	l.mu.RLock()
	defer l.mu.RUnlock()

	return l.closed
}

// Disconnect ends every event stream of a user, whose access just changed. A
// stream of a user who still has access reconnects.
//
// Parameters:
//   - subject: the user.
func (l *Live) Disconnect(subject string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	for subscriber, owner := range l.subscribers {
		if owner == subject {
			close(subscriber)
			delete(l.subscribers, subscriber)
		}
	}
}

// Latest returns a server's latest sample.
//
// Parameters:
//   - server: the server's name.
//
// Returns:
//   - Sample: the sample.
//   - bool: false when the server has not ticked yet.
func (l *Live) Latest(server string) (Sample, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	sample, ok := l.latest[server]

	return sample, ok
}

// Record keeps a sample as its server's latest and offers it to every event
// stream, dropping it for a stream whose buffer is full.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample.
func (l *Live) Record(server string, sample *control.Sample) {
	converted := sampleOf(server, sample)

	l.mu.Lock()
	defer l.mu.Unlock()

	l.latest[server] = converted

	for subscriber := range l.subscribers {
		select {
		case subscriber <- converted:
		default:
		}
	}
}

// Server returns a controlled server by name.
//
// Parameters:
//   - name: the server's name.
//
// Returns:
//   - Server: the server.
//   - bool: false for a name gpsu does not control.
func (l *Live) Server(name string) (Server, bool) {
	for _, server := range l.servers {
		if server.Name == name {
			return server, true
		}
	}

	return Server{}, false
}

// Servers returns the controlled servers.
//
// Returns:
//   - []Server: the servers, in configuration order.
func (l *Live) Servers() []Server {
	return l.servers
}

// Subscribe opens an event stream's channel of samples. The channel closes
// when Live closes, or when the stream's user is disconnected.
//
// Parameters:
//   - subject: the stream's user.
//
// Returns:
//   - <-chan Sample: the samples.
//   - func(): ends the subscription.
//   - bool: false once Live has closed.
func (l *Live) Subscribe(subject string) (<-chan Sample, func(), bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.closed {
		return nil, func() {}, false
	}

	subscriber := make(chan Sample, subscriberBuffer)

	l.subscribers[subscriber] = subject

	return subscriber, func() {
		l.mu.Lock()
		defer l.mu.Unlock()

		if _, ok := l.subscribers[subscriber]; ok {
			delete(l.subscribers, subscriber)
			close(subscriber)
		}
	}, true
}
