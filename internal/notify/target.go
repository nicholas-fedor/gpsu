// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/nicholas-fedor/shoutrrr/pkg/router"
	"github.com/nicholas-fedor/shoutrrr/pkg/types"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/secret"
)

// Target is where notifications go.
type Target struct {
	// URL is the target's shoutrrr URL such as
	// "gotify://gotify.example/token?useheader=yes". It holds the target's
	// credentials. It is therefore kept secret.
	URL secret.Secret

	// Name names the target in logs.
	Name string

	// MinSeverity is the least urgent event the target receives.
	MinSeverity Severity
}

// Policy limits where targets may send. Admins set it on the Notifications
// page and through the API.
type Policy struct {
	// Services are the shoutrrr services a target may use such as "gotify".
	// Empty allows every service.
	Services []string `json:"services,omitempty"`

	// AllowPrivate permits private network addresses such as a Gotify server
	// on the local network.
	AllowPrivate bool `json:"allowPrivate"`

	// AllowLoopback permits the loopback address. Only tests set it. Admins
	// cannot.
	AllowLoopback bool `json:"-"`
}

// sender sends to one target.
type sender struct {
	// router sends through the target's shoutrrr service.
	router *router.ServiceRouter

	// service is the target's shoutrrr service such as "gotify".
	service string

	// target is the target.
	target Target

	// policy limits where it may send.
	policy Policy
}

// Sending limits.
const (
	// sendTimeout bounds sending one notification.
	sendTimeout = 10 * time.Second

	// dialTimeout bounds opening a connection.
	dialTimeout = 5 * time.Second
)

// Gotify's priorities for each severity. Its Android app sounds from 4 and
// vibrates from 8.
//
//nolint:mnd // The table is the mapping.
var gotifyPriorities = map[Severity]int{SeverityInfo: 2, SeverityWarning: 5, SeverityCritical: 8}

// ntfy's priorities for each severity.
var ntfyPriorities = map[Severity]string{SeverityInfo: "low", SeverityWarning: "default", SeverityCritical: "high"}

// Target errors.
var (
	// ErrTarget reports a target that cannot be used.
	ErrTarget = errors.New("notify: invalid target")

	// ErrRefusedAddress reports a connection to an address targets may not
	// reach.
	ErrRefusedAddress = errors.New("notify: address refused")
)

// DefaultPolicy returns the policy before an admin sets one. It allows every
// service and private network addresses.
//
// Returns:
//   - Policy: the policy.
func DefaultPolicy() Policy {
	return Policy{Services: nil, AllowPrivate: true, AllowLoopback: false}
}

// Services returns the shoutrrr services a target may use in name order.
//
// Returns:
//   - []string: the services such as "gotify".
func Services() []string {
	return router.SupportedSchemas()
}

// Validate checks a target without sending to it. It cannot show that the
// target's credentials work. Only a send can.
//
// Parameters:
//   - target: the target.
//   - policy: where targets may send.
//
// Returns:
//   - error: [ErrTarget] for a URL that does not parse, an unknown or
//     refused service, or settings the service refuses.
func Validate(target Target, policy Policy) error {
	_, err := newSender(target, policy)

	return err
}

// newSender prepares to send to a target.
//
// Parameters:
//   - target: the target.
//   - policy: where targets may send.
//
// Returns:
//   - *sender: the sender.
//   - error: [ErrTarget] for a target that cannot be used.
func newSender(target Target, policy Policy) (*sender, error) {
	service, err := serviceOf(target.URL)
	if err != nil {
		return nil, refusal.Newf(ErrTarget, "%w", err)
	}

	if len(policy.Services) > 0 && !slices.Contains(policy.Services, service) {
		return nil, refusal.Newf(ErrTarget, "the %s service isn't allowed. Allow it under Delivery rules", service)
	}

	options := types.SenderOptions{
		HTTPClient: httpClient(policy), DialContext: dialer(policy).DialContext,
		Timeout: sendTimeout,
	}

	serviceRouter, err := router.NewWithOptions(nil, options, target.URL.Reveal())
	if err != nil {
		return nil, refusal.Wrap(ErrTarget, "Shoutrrr can't use the URL: "+innermost(err).Error(), err)
	}

	return &sender{router: serviceRouter, service: service, target: target, policy: policy}, nil
}

// send sends one event with the params the target's service takes.
//
// Parameters:
//   - ctx: cancellation and deadline.
//   - event: the event.
//
// Returns:
//   - error: the send's failure in plain words. It never holds the target's URL.
func (s *sender) send(ctx context.Context, event *Event) error {
	params := types.Params{}
	params.SetTitle(event.Title)

	switch s.service {
	case "gotify":
		params["priority"] = strconv.Itoa(gotifyPriorities[event.Severity])
		params["extras"] = gotifyExtras(event.Link)
	case "ntfy":
		params["priority"] = ntfyPriorities[event.Severity]

		if event.Link != "" {
			params["click"] = event.Link
		}
	default:
	}

	err := errors.Join(s.router.SendContext(ctx, event.Message, &params)...)
	if err != nil {
		return failed(err)
	}

	return nil
}

// gotifyExtras returns Gotify's message extras. They ask for plain text and a
// page to open when the notification is tapped.
//
// Parameters:
//   - link: the page, or "" for none.
//
// Returns:
//   - string: the extras as JSON.
func gotifyExtras(link string) string {
	extras := map[string]any{"client::display": map[string]string{"contentType": "text/plain"}}

	if link != "" {
		extras["client::notification"] = map[string]any{"click": map[string]string{"url": link}}
	}

	encoded, err := json.Marshal(extras)
	if err != nil {
		return "{}"
	}

	return string(encoded)
}

// serviceOf returns the shoutrrr service a URL names. A custom URL such as
// "generic+https://..." names the service before the plus.
//
// Parameters:
//   - raw: the URL.
//
// Returns:
//   - string: the service.
//   - error: a URL that does not parse or names no service.
func serviceOf(raw secret.Secret) (string, error) {
	parsed, err := url.Parse(raw.Reveal())
	if err != nil {
		return "", errors.New("the URL does not parse") //nolint:err113 // The parse error would hold the URL.
	}

	service, _, _ := strings.Cut(parsed.Scheme, "+")
	if service == "" {
		return "", errors.New("the URL names no service") //nolint:err113 // A one-off reason.
	}

	return service, nil
}

// httpClient returns the client every HTTP service sends through. It refuses
// redirects and uses no proxy. It dials only addresses the policy permits.
//
// Parameters:
//   - policy: where targets may send.
//
// Returns:
//   - *[http.Client]: the client.
func httpClient(policy Policy) *http.Client {
	transport := &http.Transport{ //nolint:exhaustruct_v5 // The rest keep their defaults.
		DialContext: dialer(policy).DialContext, Proxy: nil, TLSHandshakeTimeout: dialTimeout,
		ForceAttemptHTTP2: true,
	}

	return &http.Client{
		Transport: transport, Timeout: sendTimeout, Jar: nil,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// dialer returns a dialer that checks each address after it is resolved. A
// name that resolves to a refused address is then caught too.
//
// Parameters:
//   - policy: where targets may send.
//
// Returns:
//   - *[net.Dialer]: the dialer.
func dialer(policy Policy) *net.Dialer {
	return &net.Dialer{ //nolint:exhaustruct_v5 // The rest keep their defaults.
		Timeout: dialTimeout,
		Control: func(_, address string, _ syscall.RawConn) error {
			return checkAddress(address, policy)
		},
	}
}

// checkAddress refuses an address targets may not reach. It always refuses
// loopback, link-local, multicast, and unspecified addresses. It refuses
// private ones unless the policy permits them.
//
// Parameters:
//   - address: the host and port being dialed.
//   - policy: where targets may send.
//
// Returns:
//   - error: [ErrRefusedAddress] for a refused address or one that does not
//     parse.
func checkAddress(address string, policy Policy) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrRefusedAddress, address)
	}

	ip, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrRefusedAddress, address)
	}

	ip = ip.Unmap()

	switch {
	case ip.IsLoopback() && policy.AllowLoopback:
		return nil
	case ip.IsLoopback(), ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast(), ip.IsMulticast(), ip.IsUnspecified():
		return fmt.Errorf("%w: %s", ErrRefusedAddress, ip)
	case ip.IsPrivate() && !policy.AllowPrivate:
		return fmt.Errorf("%w: %s", errPrivateAddress, ip)
	default:
		return nil
	}
}

// check reports a policy that names a service shoutrrr lacks.
//
// Returns:
//   - error: [ErrInvalid] naming the service.
func (p *Policy) check() error {
	for _, service := range p.Services {
		if !router.SupportsSchema(service) {
			return refusal.Newf(ErrInvalid, "%q is not a service", service)
		}
	}

	return nil
}

// describe says what the policy allows for the audit log, such as "private
// networks enabled · every service".
//
// Returns:
//   - string: the description.
func (p *Policy) describe() string {
	private := "private networks disabled"
	if p.AllowPrivate {
		private = "private networks enabled"
	}

	if len(p.Services) == 0 {
		return private + " · every service"
	}

	return private + " · " + strings.Join(p.Services, ", ")
}

// equal reports whether two policies allow the same.
//
// Parameters:
//   - other: the other policy.
//
// Returns:
//   - bool: true when they allow the same.
func (p *Policy) equal(other *Policy) bool {
	return slices.Equal(p.Services, other.Services) && p.AllowPrivate == other.AllowPrivate &&
		p.AllowLoopback == other.AllowLoopback
}
