// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package live

import (
	"cmp"
	"slices"
	"sync"

	"github.com/nicholas-fedor/gpsu/internal/control"
)

// Hub keeps each server's latest sample and passes every sample on to the
// event streams. It never blocks the controller that records.
type Hub struct {
	// handoffDue reports whether a server's handoff is due.
	handoffDue func(name string) bool

	// latest is each server's latest sample.
	latest map[string]Sample

	// subscribers are the event streams' channels and the user each stream
	// belongs to.
	subscribers map[chan Sample]string

	// servers are the controlled servers in name order.
	servers []Server

	// mu guards latest, subscribers, servers, and closed.
	mu sync.RWMutex

	// closed reports that Close ran. No stream may then subscribe.
	closed bool
}

// Server is a controlled server as the API lists it.
type Server struct {
	// Name identifies the server.
	Name string `json:"name"`

	// IntervalSeconds is the time between control ticks.
	IntervalSeconds float64 `json:"intervalSeconds"`

	// Passive reports a server whose fans gpsu doesn't control.
	Passive bool `json:"passive"`

	// HandoffDue reports a passive server whose iDRAC hasn't taken the fans
	// back yet. They may keep the last speed gpsu set.
	HandoffDue bool `json:"handoffDue"`
}

// subscriberBuffer is how many samples wait for a slow event stream before
// newer ones are dropped.
const subscriberBuffer = 64

var _ control.Recorder = (*Hub)(nil)

// New returns the live state of the servers.
//
// Parameters:
//   - servers: the controlled servers.
//   - handoffDue: reports whether a server's handoff is due.
//
// Returns:
//   - *Hub: the live state.
func New(servers []Server, handoffDue func(name string) bool) *Hub {
	return &Hub{
		handoffDue:  handoffDue,
		latest:      make(map[string]Sample, len(servers)),
		subscribers: make(map[chan Sample]string),
		servers:     servers,
		mu:          sync.RWMutex{},
		closed:      false,
	}
}

// Close ends every event stream and refuses new ones. Call it before the
// server shuts down. A shutdown waits for open streams.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return
	}

	h.closed = true

	for subscriber := range h.subscribers {
		close(subscriber)
		delete(h.subscribers, subscriber)
	}
}

// Closed reports that Close ran.
//
// Returns:
//   - bool: true once the event streams have ended.
func (h *Hub) Closed() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()

	return h.closed
}

// Disconnect ends every event stream of a user whose access just changed. A
// stream of a user who still has access reconnects.
//
// Parameters:
//   - subject: the user.
func (h *Hub) Disconnect(subject string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	for subscriber, owner := range h.subscribers {
		if owner == subject {
			close(subscriber)
			delete(h.subscribers, subscriber)
		}
	}
}

// Join adds a server or replaces one of the same name. The servers stay in
// name order.
//
// Parameters:
//   - server: the server.
func (h *Hub) Join(server Server) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.servers = slices.DeleteFunc(h.servers, func(known Server) bool { return known.Name == server.Name })
	h.servers = append(h.servers, server)
	slices.SortFunc(h.servers, func(a, b Server) int { return cmp.Compare(a.Name, b.Name) })
}

// Latest returns a server's latest sample.
//
// Parameters:
//   - server: the server's name.
//
// Returns:
//   - *Sample: a copy of the sample, or nil before the server's first tick.
func (h *Hub) Latest(server string) *Sample {
	h.mu.RLock()
	defer h.mu.RUnlock()

	sample, ok := h.latest[server]
	if !ok {
		return nil
	}

	return &sample
}

// Leave removes a server and its latest sample.
//
// Parameters:
//   - name: the server's name.
func (h *Hub) Leave(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.servers = slices.DeleteFunc(h.servers, func(known Server) bool { return known.Name == name })
	delete(h.latest, name)
}

// Record keeps a sample as its server's latest and offers it to every event
// stream. A stream whose buffer is full misses it.
//
// Parameters:
//   - server: the server's name.
//   - sample: the tick's sample.
func (h *Hub) Record(server string, sample *control.Sample) {
	converted := sampleOf(server, sample)

	h.mu.Lock()
	defer h.mu.Unlock()

	h.latest[server] = converted

	h.offer(&converted)
}

// Refresh offers a server's latest sample to every event stream once more. Open pages
// then show what changed beside it, such as whether its handoff is due.
//
// Parameters:
//   - server: the server's name. One without a sample is ignored.
func (h *Hub) Refresh(server string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if latest, ok := h.latest[server]; ok {
		h.offer(&latest)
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
func (h *Hub) Server(name string) (Server, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for _, server := range h.servers {
		if server.Name == name {
			server.HandoffDue = h.handoffDue(name)

			return server, true
		}
	}

	return Server{}, false
}

// Servers returns the controlled servers.
//
// Returns:
//   - []Server: the servers, in configuration order.
func (h *Hub) Servers() []Server {
	h.mu.RLock()
	defer h.mu.RUnlock()

	servers := slices.Clone(h.servers)

	for i := range servers {
		servers[i].HandoffDue = h.handoffDue(servers[i].Name)
	}

	return servers
}

// Subscribe opens an event stream's channel of samples. It starts with each
// server's latest sample. A page that connects late or reconnects then
// catches up at once. The channel closes when the hub closes. It also closes
// when the stream's user is disconnected.
//
// Parameters:
//   - subject: the stream's user.
//
// Returns:
//   - <-chan Sample: the samples.
//   - func(): ends the subscription.
//   - bool: false once the hub has closed.
func (h *Hub) Subscribe(subject string) (<-chan Sample, func(), bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return nil, func() {}, false
	}

	subscriber := make(chan Sample, subscriberBuffer)

	for _, server := range h.servers {
		if sample, ok := h.latest[server.Name]; ok && len(subscriber) < subscriberBuffer {
			subscriber <- sample
		}
	}

	h.subscribers[subscriber] = subject

	return subscriber, func() {
		h.mu.Lock()
		defer h.mu.Unlock()

		if _, ok := h.subscribers[subscriber]; ok {
			delete(h.subscribers, subscriber)
			close(subscriber)
		}
	}, true
}

// offer passes a sample on to every event stream. A stream whose buffer is full misses
// it. The caller holds the lock.
//
// Parameters:
//   - sample: the sample.
func (h *Hub) offer(sample *Sample) {
	for subscriber := range h.subscribers {
		select {
		case subscriber <- *sample:
		default:
		}
	}
}
