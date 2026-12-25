// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package ipmi

import (
	"context"
	"fmt"
)

// Sender sends one request and returns the BMC's response.
//
// A Sender returns an error only when no response arrived. A response with a
// failing completion code is still a response. [Do] turns it into an error.
type Sender interface {
	// Send sends req and waits for its response.
	//
	// Parameters:
	//   - ctx: cancellation and deadline for the exchange.
	//   - req: the request.
	//
	// Returns:
	//   - Response: the completion code and data. Without a response, it holds only the
	//     GUID of the BMC whose session carried the request. Another BMC may have the
	//     address since that login.
	//   - error: non-nil when no response arrived.
	Send(ctx context.Context, req Request) (Response, error)
}

// Do sends req and returns the response data of a successful command.
//
// Parameters:
//   - ctx: cancellation and deadline for the exchange.
//   - sender: the session that carries the request.
//   - req: the request.
//
// Returns:
//   - []byte: the response data after the completion code.
//   - error: the transport error, or a *[CompletionError] when the completion
//     code is not [CompletionOK].
func Do(ctx context.Context, sender Sender, req Request) ([]byte, error) {
	resp, err := sender.Send(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("ipmi: netfn 0x%02X command 0x%02X: %w", uint8(req.NetFn), req.Command, err)
	}

	if resp.Code != CompletionOK {
		return nil, &CompletionError{NetFn: req.NetFn, Command: req.Command, Code: resp.Code}
	}

	return resp.Data, nil
}
