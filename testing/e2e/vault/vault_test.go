// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build e2e

// Package vault_test runs gpsu's Vault client against real Vault and OpenBao
// servers.
//
// The client is written here from Vault's API documentation. Its unit tests run
// against a fake of that API. The fake shares the client's reading of it. These
// tests check that reading against the servers themselves. Each server runs in
// development mode in a container. The tests therefore need Docker.
package vault_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/secret"
	"github.com/nicholas-fedor/gpsu/internal/vault"
)

// servers are the images the tests run against. There is one of each
// implementation.
var servers = map[string]string{
	"vault":   "hashicorp/vault:2.2.0@sha256:e0acd3c681bdf57f002d7214e5d050b876e1704678005c6b0406dd96a65be919",
	"openbao": "quay.io/openbao/openbao:2.7.1@sha256:6d2b93856e3fcf7b18ad855a0b51eaba474dc8b79cf554379ea32034797d2acf",
}

// rootToken is each development server's root token.
const rootToken = "e2e-root"

// readyTimeout bounds waiting for a server to answer.
const readyTimeout = time.Minute

// policy lets gpsu read its own secrets and nothing else.
const policy = `path "secret/data/gpsu/*" { capabilities = ["read"] }`

// TestVaultServers covers the client against each server. It logs in with
// AppRole and reads a secret. It reads a rotated version. It is refused a
// secret outside its policy and told of one that does not exist. It revokes
// its token when it closes. It also reads with a token from a file.
func TestVaultServers(t *testing.T) {
	t.Parallel()

	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is not installed")
	}

	for name, image := range servers {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			address := startServer(t, image)
			admin := &adminClient{t: t, address: address}

			admin.call(http.MethodPost, "secret/data/gpsu/r730xd", map[string]any{"data": map[string]string{"password": "calvin"}})
			admin.call(http.MethodPost, "secret/data/other/x", map[string]any{"data": map[string]string{"password": "no"}})
			admin.call(http.MethodPost, "sys/policies/acl/gpsu", map[string]any{"policy": policy})
			admin.call(http.MethodPost, "sys/auth/approle", map[string]any{"type": "approle"})
			admin.call(http.MethodPost, "auth/approle/role/gpsu", map[string]any{"token_policies": []string{"gpsu"}, "token_ttl": "10m"})

			roleID := admin.data(http.MethodGet, "auth/approle/role/gpsu/role-id", nil)["role_id"]
			secretID := admin.data(http.MethodPost, "auth/approle/role/gpsu/secret-id", map[string]any{})["secret_id"]

			client, err := vault.New(vault.Config{
				Auth: vault.Auth{
					Read: files(map[string]string{"/secret-id": secretID + "\n", "/token": rootToken}), Method: vault.MethodAppRole,
					Mount: "", Role: "", TokenFile: "", RoleID: roleID, SecretIDFile: "/secret-id",
				},
				Address: address, Namespace: "", ServerName: "", CA: nil, Timeout: 5 * time.Second, AllowHTTP: true,
			})
			require.NoError(t, err)

			ref := vault.Ref{Mount: "secret", Path: "gpsu/r730xd", Key: "password"}

			value, version, err := client.Read(t.Context(), ref)
			require.NoError(t, err)
			assert.Equal(t, secret.Secret("calvin"), value)
			assert.Equal(t, 1, version)

			admin.call(http.MethodPost, "secret/data/gpsu/r730xd", map[string]any{"data": map[string]string{"password": "rotated"}})

			value, err = client.Secret(ref).Resolve(t.Context())
			require.NoError(t, err)
			assert.Equal(t, secret.Secret("rotated"), value)

			_, _, err = client.Read(t.Context(), vault.Ref{Mount: "secret", Path: "other/x", Key: "password"})
			require.ErrorIs(t, err, vault.ErrForbidden)

			_, _, err = client.Read(t.Context(), vault.Ref{Mount: "secret", Path: "gpsu/missing", Key: "password"})
			require.ErrorIs(t, err, vault.ErrNotFound)

			require.NoError(t, client.Close(t.Context()))

			tokenClient, err := vault.New(vault.Config{
				Auth: vault.Auth{
					Read: files(map[string]string{"/token": rootToken + "\n"}), Method: vault.MethodToken, Mount: "",
					Role: "", TokenFile: "/token", RoleID: "", SecretIDFile: "",
				},
				Address: address, Namespace: "", ServerName: "", CA: nil, Timeout: 5 * time.Second, AllowHTTP: true,
			})
			require.NoError(t, err)

			_, version, err = tokenClient.Read(t.Context(), ref)
			require.NoError(t, err)
			assert.Equal(t, 2, version)
		})
	}
}

// startServer runs a development server on a free local port and waits for
// it to answer. The container is removed when the test ends.
//
// Parameters:
//   - t: the test.
//   - image: the server's image.
//
// Returns:
//   - string: the server's address.
func startServer(t *testing.T, image string) string {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), readyTimeout)
	defer cancel()

	output, err := exec.CommandContext(ctx, "docker", "run", "--detach", "--rm", "--env", "SKIP_SETCAP=1",
		"--publish", "127.0.0.1::8200", image,
		"server", "-dev", "-dev-root-token-id="+rootToken, "-dev-listen-address=0.0.0.0:8200").Output()
	require.NoError(t, err)

	container := strings.TrimSpace(string(output))
	t.Cleanup(func() {
		// The test's context has ended by the time cleanups run.
		removeCtx, cancelRemove := context.WithTimeout(context.WithoutCancel(t.Context()), readyTimeout)
		defer cancelRemove()

		assert.NoError(t, exec.CommandContext(removeCtx, "docker", "rm", "--force", container).Run())
	})

	output, err = exec.CommandContext(ctx, "docker", "port", container, "8200/tcp").Output()
	require.NoError(t, err)

	address := "http://" + strings.TrimSpace(strings.Split(string(output), "\n")[0])

	require.Eventually(t, func() bool {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/v1/sys/health", http.NoBody)
		if err != nil {
			return false
		}

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			return false
		}

		_ = response.Body.Close()

		return response.StatusCode == http.StatusOK
	}, readyTimeout, 250*time.Millisecond)

	return address
}

// adminClient sets a server up with its root token.
type adminClient struct {
	// t is the test.
	t *testing.T

	// address is the server's address.
	address string
}

// call sends one request with the root token and requires it to succeed.
//
// Parameters:
//   - method: the HTTP method.
//   - path: the path under /v1/.
//   - payload: the JSON body, or nil for none.
//
// Returns:
//   - []byte: the response body.
func (a *adminClient) call(method, path string, payload map[string]any) []byte {
	a.t.Helper()

	var body bytes.Buffer

	if payload != nil {
		require.NoError(a.t, json.NewEncoder(&body).Encode(payload))
	}

	request, err := http.NewRequestWithContext(a.t.Context(), method, a.address+"/v1/"+path, &body)
	require.NoError(a.t, err)

	request.Header.Set("X-Vault-Token", rootToken)

	response, err := http.DefaultClient.Do(request)
	require.NoError(a.t, err)

	defer response.Body.Close()

	var read bytes.Buffer

	_, err = read.ReadFrom(response.Body)
	require.NoError(a.t, err)
	require.Less(a.t, response.StatusCode, http.StatusMultipleChoices, "%s %s: %s", method, path, read.String())

	return read.Bytes()
}

// data sends one request and returns its response's data.
//
// Parameters:
//   - method: the HTTP method.
//   - path: the path under /v1/.
//   - payload: the JSON body, or nil for none.
//
// Returns:
//   - map[string]string: the data's string values.
func (a *adminClient) data(method, path string, payload map[string]any) map[string]string {
	a.t.Helper()

	var response struct {
		// Data is the response's data.
		Data map[string]any `json:"data"`
	}

	require.NoError(a.t, json.Unmarshal(a.call(method, path, payload), &response))

	values := make(map[string]string, len(response.Data))

	for key, value := range response.Data {
		if text, ok := value.(string); ok {
			values[key] = text
		}
	}

	return values
}

// files returns a reader of fixed files.
//
// Parameters:
//   - contents: each file's contents by name.
//
// Returns:
//   - func(string) ([]byte, error): the reader.
func files(contents map[string]string) func(string) ([]byte, error) {
	return func(name string) ([]byte, error) {
		value, ok := contents[name]
		if !ok {
			return nil, fmt.Errorf("open %s: %w", name, fs.ErrNotExist)
		}

		return []byte(value), nil
	}
}
