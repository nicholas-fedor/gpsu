// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package authn

import (
	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/auth"
)

// CLI is how the command line signs in, as /auth/cli shows it.
type CLI struct {
	// Clients are the public clients the command line may sign in through.
	Clients []CLIClient `json:"clients"`
}

// CLIClient is one public client of the command line.
type CLIClient struct {
	// Issuer is the identity provider's issuer URL.
	Issuer string `json:"issuer"`

	// ClientID is the client's ID.
	ClientID string `json:"clientId"`
}

// cli serves how the command line signs in. Anyone may read it, since it
// holds only public client IDs. Without an identity provider, it lists none.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failure to write.
func (s *Authn) cli(c fiber.Ctx) error {
	var clients []auth.Client

	if s.deps.Auth != nil {
		clients = s.deps.Auth.CLIClients()
	}

	body := CLI{Clients: make([]CLIClient, 0, len(clients))}

	for _, client := range clients {
		body.Clients = append(body.Clients, CLIClient{Issuer: client.Issuer, ClientID: client.ID})
	}

	return c.JSON(body)
}
