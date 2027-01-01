// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
)

// everything restores every section.
var everything = Sections{Users: true, Settings: true, Dashboards: true, Tokens: true, Curves: true, Servers: true}

// seed fills a store with two users, a setting, preferences, a dashboard,
// and a token.
//
// Parameters:
//   - t: the test.
//   - store: the store.
func seed(t *testing.T, store *Store) {
	t.Helper()

	now := time.UnixMilli(clockMs + 1_000_000)

	for _, sighting := range []Sighting{
		{Subject: "nick", Name: "Nick", Email: "nick@example.com", GroupRole: "admin"},
		{Subject: "sam", Name: "Sam", Email: "", GroupRole: "viewer"},
	} {
		_, _, err := store.SeeUser(t.Context(), sighting, now)
		require.NoError(t, err)
	}

	require.NoError(t, store.PutSetting(t.Context(), "access", `{"limits":null}`, now, "nick"))
	require.NoError(t, store.PutPreferences(t.Context(), "sam", `{"theme":"dark"}`, now))
	require.NoError(t, store.CreateDashboard(t.Context(), &Dashboard{
		Created: now, Updated: now, ID: "d1", Owner: "sam", Name: "Mine", Layout: `{"widgets":[]}`, Shared: true,
	}))
	require.NoError(t, store.CreateToken(t.Context(), &Token{
		Created: now, Expires: now.Add(time.Hour), LastUsed: time.Time{}, ID: "t1", Subject: "sam", Name: "cron",
		SecretHash: []byte{1, 2, 3},
	}))
}

// TestSnapshot covers reading the state a backup keeps: every user, setting,
// preference, dashboard, and token.
func TestSnapshot(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			seed(t, store)

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			require.Len(t, snapshot.Users, 2)
			assert.Equal(t, "nick", snapshot.Users[0].Subject)
			require.Len(t, snapshot.Settings, 1)
			assert.Equal(t, "nick", snapshot.Settings[0].UpdatedBy)
			require.Len(t, snapshot.Preferences, 1)
			assert.JSONEq(t, `{"theme":"dark"}`, snapshot.Preferences[0].Value)
			require.Len(t, snapshot.Dashboards, 1)
			assert.True(t, snapshot.Dashboards[0].Shared)
			require.Len(t, snapshot.Tokens, 1)
			assert.Equal(t, []byte{1, 2, 3}, snapshot.Tokens[0].SecretHash)
			assert.True(t, snapshot.Tokens[0].LastUsed.IsZero())
		})
	}
}

// TestRestore covers a round trip. Changes made after a snapshot are undone
// in the sections restored. A user added since stays. Sections left out stay
// as they are.
func TestRestore(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			seed(t, store)

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)

			later := time.UnixMilli(clockMs + 2_000_000)
			_, err = store.ChangeUser(t.Context(), "sam", UserChange{RoleOverride: new("operator"), Disabled: new(true)})
			require.NoError(t, err)
			_, _, err = store.SeeUser(t.Context(), Sighting{Subject: "olive", Name: "Olive", GroupRole: "viewer"}, later)
			require.NoError(t, err)
			require.NoError(t, store.PutSetting(t.Context(), "defaults", `{}`, later, "nick"))
			require.NoError(t, store.DeleteDashboard(t.Context(), "d1"))
			require.NoError(t, store.CreateToken(t.Context(), &Token{
				Created: later, Expires: later.Add(time.Hour), ID: "t2", Subject: "olive", Name: "new", SecretHash: []byte{9},
			}))

			require.NoError(t, store.Restore(t.Context(), "nick", &snapshot, Sections{Users: true, Dashboards: true}))

			sam, _, err := store.User(t.Context(), "sam")
			require.NoError(t, err)
			assert.Empty(t, sam.RoleOverride, "the role set since is undone")
			assert.False(t, sam.Disabled)

			_, found, err := store.User(t.Context(), "olive")
			require.NoError(t, err)
			assert.True(t, found, "a user added since stays")

			restored, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			assert.Len(t, restored.Dashboards, 1)
			assert.Len(t, restored.Settings, 2, "settings were left out")
			assert.Len(t, restored.Tokens, 2, "tokens were left out, so the new one stays")

			require.NoError(t, store.Restore(t.Context(), "nick", &snapshot, everything))

			restored, err = store.Snapshot(t.Context())
			require.NoError(t, err)
			assert.Equal(t, snapshot.Settings, restored.Settings)
			assert.Equal(t, snapshot.Tokens, restored.Tokens)
			assert.Equal(t, snapshot.Preferences, restored.Preferences)
		})
	}
}

// TestRestoreCurves covers curve revisions and states in a backup. A
// snapshot holds them all. Restoring it undoes revisions made since and
// gives the old ones back their IDs. The states then still name them. A new
// revision then gets the next ID. A snapshot of a schema without curves
// leaves them as they are. It does so even when asked to restore them.
func TestRestoreCurves(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			first, second := revisionAt(10), revisionAt(20)

			for _, revision := range []*Revision{&first, &second} {
				require.NoError(t, store.AddRevision(t.Context(), revision))
			}

			state := CurveState{
				Updated: time.UnixMilli(20 * minute), Server: "r730xd", UpdatedBy: "nick", RevisionID: first.ID,
				Pinned: true, Learning: false,
			}
			require.NoError(t, store.SetCurveState(t.Context(), &state))

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			require.NotNil(t, snapshot.Curves)
			assert.Equal(t, []Revision{first, second}, snapshot.Curves.Revisions)
			assert.Equal(t, []CurveState{state}, snapshot.Curves.States)

			since := revisionAt(30)
			require.NoError(t, store.AddRevision(t.Context(), &since))
			require.NoError(t, store.SetCurveState(t.Context(), &CurveState{
				Updated: time.UnixMilli(30 * minute), Server: "r730xd", UpdatedBy: "gpsu", RevisionID: since.ID,
			}))

			old := Snapshot{Curves: nil}
			require.NoError(t, store.Restore(t.Context(), "nick", &old, everything))

			kept, err := store.Revisions(t.Context(), "r730xd", 10)
			require.NoError(t, err)
			assert.Len(t, kept, 3, "a backup without curves leaves them")

			require.NoError(t, store.Restore(t.Context(), "nick", &snapshot, Sections{Curves: true}))

			restored, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			assert.Equal(t, snapshot.Curves, restored.Curves)

			next := revisionAt(40)
			require.NoError(t, store.AddRevision(t.Context(), &next))
			assert.Greater(t, next.ID, second.ID)
		})
	}
}

// TestRestoreServers covers servers in a backup. A snapshot holds each one
// with its sealed password. Restoring it brings back a server removed since.
// It drops one added since. A snapshot of a schema without servers leaves
// them as they are. So does a restore that does not ask for them.
func TestRestoreServers(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			kept := Server{
				Created: time.UnixMilli(10 * minute), Updated: time.UnixMilli(20 * minute), Name: "r730xd",
				Settings: `{"host":"idrac.example"}`, KeyID: "k1", CreatedBy: "nick", UpdatedBy: "nick",
				SealedPassword: []byte{7, 8},
			}
			require.NoError(t, store.CreateServer(t.Context(), &kept))

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			require.NotNil(t, snapshot.Inventory)
			assert.Equal(t, []Server{kept}, snapshot.Inventory.Servers)

			added := kept
			added.Name = "r740"
			require.NoError(t, store.CreateServer(t.Context(), &added))
			require.NoError(t, store.DeleteServer(t.Context(), "r730xd"))

			require.NoError(t, store.Restore(t.Context(), "nick", &snapshot, Sections{Users: true}))

			require.NoError(t, store.Restore(t.Context(), "nick", &Snapshot{Inventory: nil}, everything))

			servers, err := store.Servers(t.Context())
			require.NoError(t, err)
			assert.Equal(t, []Server{added}, servers, "neither restore touched the servers")

			require.NoError(t, store.Restore(t.Context(), "nick", &snapshot, Sections{Servers: true}))

			servers, err = store.Servers(t.Context())
			require.NoError(t, err)
			assert.Equal(t, []Server{kept}, servers)
		})
	}
}

// TestRestoreOwnerless covers dashboards and tokens whose owner does not
// exist. They are left out rather than failing the restore.
func TestRestoreOwnerless(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			seed(t, store)

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)

			snapshot.Dashboards[0].Owner, snapshot.Tokens[0].Subject = "ghost", "ghost"

			require.NoError(t, store.Restore(t.Context(), "nick", &snapshot, Sections{Dashboards: true, Tokens: true}))

			restored, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			assert.Empty(t, restored.Dashboards)
			assert.Empty(t, restored.Tokens)
		})
	}
}

// TestRestoreBadEntry covers backups with an entry that clashes with another or
// is incomplete. Each refusal names the entry. Nothing is restored, not even the
// setting that every backup here changes.
func TestRestoreBadEntry(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		// edit changes the backup.
		edit func(snapshot *Snapshot)

		// want is the refusal's sentence.
		want string
	}{
		"a setting listed twice": {
			edit: func(snapshot *Snapshot) { snapshot.Settings = append(snapshot.Settings, snapshot.Settings[0]) },
			want: `The backup's setting "access" clashes with another setting.`,
		},
		"a user listed twice": {
			edit: func(snapshot *Snapshot) {
				again := snapshot.Users[1]
				again.RoleOverride = "admin"
				snapshot.Users = append(snapshot.Users, again)
			},
			want: `The backup's user "sam" clashes with another user.`,
		},
		"a passkey and a handle listed twice": {
			edit: func(snapshot *Snapshot) {
				passkey := *passkeyOf("sam", "p1", time.UnixMilli(clockMs))
				handle := PasskeyHandle{Subject: "sam", Handle: []byte{1}}
				snapshot.Passkeys = []Passkey{passkey, passkey}
				snapshot.PasskeyHandles = []PasskeyHandle{handle, handle}
			},
			want: `The backup's passkey handle "sam" clashes with another passkey handle. ` +
				`The backup's passkey "Laptop" clashes with another passkey.`,
		},
		"two accounts with one username": {
			edit: func(snapshot *Snapshot) {
				snapshot.Accounts = []Account{{Subject: "nick", Username: "twin"}, {Subject: "sam", Username: "twin"}}
			},
			want: `The backup's local account "twin" clashes with another local account.`,
		},
		"an existing account with another's username": {
			edit: func(snapshot *Snapshot) {
				snapshot.Accounts = []Account{
					{Subject: "local:since", Username: "twin"}, {Subject: "sam", Username: "twin"},
				}
			},
			want: `The backup's local account "twin" clashes with another local account.`,
		},
		"an account listed twice": {
			edit: func(snapshot *Snapshot) {
				account := Account{Subject: "sam", Username: "sam"}
				snapshot.Accounts = []Account{account, account}
			},
			want: `The backup's local account "sam" clashes with another local account.`,
		},
		"the username of an account added since": {
			edit: func(snapshot *Snapshot) {
				snapshot.Accounts = []Account{{Subject: "sam", Username: "since", CreatedBy: "nick"}}
			},
			want: `The backup's local account "since" clashes with another local account.`,
		},
		"two themes with one name": {
			edit: func(snapshot *Snapshot) {
				snapshot.Themes = []Theme{{ID: "a", Name: "Night"}, {ID: "b", Name: "night"}}
			},
			want: `The backup's theme "night" clashes with another theme.`,
		},
		"a curve state without its revision": {
			edit: func(snapshot *Snapshot) {
				snapshot.Curves.States = []CurveState{{Server: "r730xd", RevisionID: 99}}
			},
			want: `The backup's curve state "r730xd" is incomplete or needs an entry that is missing.`,
		},
		"a token without its hash": {
			edit: func(snapshot *Snapshot) { snapshot.Tokens[0].SecretHash = nil },
			want: `The backup's API token "cron" is incomplete or needs an entry that is missing.`,
		},
	}

	for _, database := range backends {
		for name, test := range cases {
			t.Run(string(database.driver)+"/"+name, func(t *testing.T) {
				t.Parallel()

				store := storeOf(t, database)
				seed(t, store)

				snapshot, err := store.Snapshot(t.Context())
				require.NoError(t, err)

				addLocal(t, store, "since", "viewer")

				before, err := store.Snapshot(t.Context())
				require.NoError(t, err)

				snapshot.Settings[0].Value = `{"limits":{}}`
				test.edit(&snapshot)

				err = store.Restore(t.Context(), "nick", &snapshot, everything)
				require.ErrorIs(t, err, ErrBadEntry)
				assert.Equal(t, test.want, refusal.Sentence(err))

				after, err := store.Snapshot(t.Context())
				require.NoError(t, err)
				assert.Equal(t, before, after)
			})
		}
	}
}

// TestRestorableBy covers every part of a snapshot. A part whose rows have a
// subject loses the owner's rows for another admin and keeps them for the
// owner. A part without subjects must be listed here. Each new part of a backup
// thus needs a decision on whether another admin may restore the owner's rows.
func TestRestorableBy(t *testing.T) {
	t.Parallel()

	shared := []string{"Curves", "Inventory", "Settings", "Themes", "Dashboards"}

	var snapshot Snapshot

	parts := reflect.ValueOf(&snapshot).Elem()

	for i := range parts.NumField() {
		name, part := parts.Type().Field(i).Name, parts.Field(i)
		if slices.Contains(shared, name) {
			continue
		}

		require.Equal(t, reflect.Slice, part.Kind(), "%s needs a decision", name)

		rows := reflect.MakeSlice(part.Type(), 2, 2)

		for row, subject := range []string{"owner", "other"} {
			field := rows.Index(row).FieldByName("Subject")
			require.True(t, field.IsValid(), "%s needs a decision", name)
			field.SetString(subject)
		}

		part.Set(rows)
	}

	restorable, kept := snapshot.RestorableBy("other", "owner")
	assert.Equal(t, "owner", kept)

	all, none := snapshot.RestorableBy("owner", "owner")
	assert.Empty(t, none)

	for i := range parts.NumField() {
		name := parts.Type().Field(i).Name
		if slices.Contains(shared, name) {
			continue
		}

		rest := reflect.ValueOf(restorable).Field(i)
		require.Equal(t, 1, rest.Len(), name)
		assert.Equal(t, "other", rest.Index(0).FieldByName("Subject").String(), name)
		assert.Equal(t, 2, reflect.ValueOf(all).Field(i).Len(), name)
		assert.Equal(t, 2, parts.Field(i).Len(), "%s of the backup itself stays", name)
	}
}

// TestRestoreKeepsOwner covers another admin who restores an edited backup. It
// names them as the owner and holds sign-in methods and an API token of their
// making for the owner. None of that is restored. The rest is. The owner's own
// restore brings their account back but never hands over ownership.
func TestRestoreKeepsOwner(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 5_000_000)

			addLocal(t, store, "nick", "admin")
			addLocal(t, store, "sam", "admin")
			require.NoError(t, store.ClaimOwner(t.Context(), "local:nick", now))
			require.NoError(t, store.PutPreferences(t.Context(), "local:nick", `{"theme":"dark"}`, now))
			require.NoError(t, store.PutPendingTOTP(t.Context(), pendingTOTP("local:nick", "secret", now)))
			require.NoError(t, store.ConfirmTOTP(t.Context(), "local:nick", 9, now, [][]byte{[]byte("code")}))

			_, err := store.PasskeyHandle(t.Context(), "local:nick", []byte("handle"))
			require.NoError(t, err)
			require.NoError(t, store.AddPasskey(t.Context(), passkeyOf("local:nick", "a", now), nil))
			require.NoError(t, store.CreateToken(t.Context(), &Token{
				Created: now, Expires: now.Add(time.Hour), ID: "owned", Subject: "local:nick", Name: "cron", SecretHash: []byte{1},
			}))

			before, err := store.Snapshot(t.Context())
			require.NoError(t, err)

			edited, err := store.Snapshot(t.Context())
			require.NoError(t, err)

			for i := range edited.Settings {
				if edited.Settings[i].Name == ownerSetting {
					edited.Settings[i].Value = `{"subject":"local:sam"}`
				}
			}

			for i := range edited.Users {
				edited.Users[i].Name = "Edited"
			}

			for i := range edited.Accounts {
				edited.Accounts[i].PasswordHash = "edited"
			}

			edited.Preferences[0].Value = `{}`
			edited.TOTPFactors[0].SealedSecret = []byte("edited")
			edited.RecoveryCodes[0].Hash = []byte("edited")
			edited.PasskeyHandles[0].Handle = []byte("edited")
			edited.Passkeys[0].Subject = "local:sam"
			edited.Tokens = []Token{
				{Created: now, Expires: now.Add(time.Hour), ID: "forged", Subject: "local:nick", SecretHash: []byte{2}},
				{Created: now, Expires: now.Add(time.Hour), ID: "own", Subject: "local:sam", SecretHash: []byte{3}},
			}

			require.NoError(t, store.Restore(t.Context(), "local:sam", &edited, everything))

			owner, err := store.Owner(t.Context())
			require.NoError(t, err)
			assert.Equal(t, "local:nick", owner)

			after, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			assert.Equal(t, before.Settings, after.Settings)
			assert.Equal(t, before.Preferences, after.Preferences)
			assert.Equal(t, before.TOTPFactors, after.TOTPFactors)
			assert.Equal(t, before.RecoveryCodes, after.RecoveryCodes)
			assert.Equal(t, before.PasskeyHandles, after.PasskeyHandles)
			assert.Equal(t, before.Passkeys, after.Passkeys, "a passkey never moves to another user")

			names, hashes := map[string]string{}, map[string]string{}
			for i := range after.Users {
				names[after.Users[i].Subject] = after.Users[i].Name
			}

			for i := range after.Accounts {
				hashes[after.Accounts[i].Subject] = after.Accounts[i].PasswordHash
			}

			assert.Equal(t, map[string]string{"local:nick": "nick", "local:sam": "Edited"}, names)
			assert.Equal(t, map[string]string{"local:nick": testHash, "local:sam": "edited"}, hashes)

			ids := make([]string, 0, len(after.Tokens))
			for i := range after.Tokens {
				ids = append(ids, after.Tokens[i].ID)
			}

			assert.ElementsMatch(t, []string{"owned", "own"}, ids)

			require.NoError(t, store.Restore(t.Context(), "local:sam", &Snapshot{}, everything))

			emptied, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			assert.Equal(t, before.Settings, emptied.Settings, "an empty backup removes nothing of the owner's")
			assert.Equal(t, before.Tokens, emptied.Tokens)
			assert.Equal(t, before.Passkeys, emptied.Passkeys)

			require.NoError(t, store.Restore(t.Context(), "local:nick", &edited, everything))

			account, _, err := store.Account(t.Context(), "nick")
			require.NoError(t, err)
			assert.Equal(t, "edited", account.PasswordHash, "the owner may restore their own account")

			owner, err = store.Owner(t.Context())
			require.NoError(t, err)
			assert.Equal(t, "local:nick", owner)

			edited.Settings = nil
			require.NoError(t, store.Restore(t.Context(), "local:nick", &edited, Sections{Settings: true}))

			owner, err = store.Owner(t.Context())
			require.NoError(t, err)
			assert.Equal(t, "local:nick", owner, "a backup without an owner leaves the owner")
		})
	}
}

// TestRestoreKeepsSignOut covers a user signed out everywhere since the
// backup. Restoring the users keeps the later cutoff. Their earlier API tokens
// then stay ended.
func TestRestoreKeepsSignOut(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			now := time.UnixMilli(clockMs + 5_000_000)

			addLocal(t, store, "sam", "admin")

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)

			require.NoError(t, store.SignOutEverywhere(t.Context(), "local:sam", "local:sam", now))
			require.NoError(t, store.Restore(t.Context(), "local:sam", &snapshot, Sections{Users: true}))

			user, _, err := store.User(t.Context(), "local:sam")
			require.NoError(t, err)
			assert.True(t, now.Equal(user.NotBefore), "the sign-out since the backup stays")

			later := now.Add(time.Hour)
			snapshot.Users[0].NotBefore = later
			require.NoError(t, store.Restore(t.Context(), "local:sam", &snapshot, Sections{Users: true}))

			user, _, err = store.User(t.Context(), "local:sam")
			require.NoError(t, err)
			assert.True(t, later.Equal(user.NotBefore), "a later one in the backup applies")
		})
	}
}

// TestRestoreWithoutOwner covers a gpsu that has no owner. A backup doesn't
// give it one.
func TestRestoreWithoutOwner(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			addLocal(t, store, "sam", "admin")

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)

			snapshot.Settings = append(snapshot.Settings, Setting{Name: ownerSetting, Value: `{"subject":"local:sam"}`})
			require.NoError(t, store.Restore(t.Context(), "local:sam", &snapshot, everything))

			owner, err := store.Owner(t.Context())
			require.NoError(t, err)
			assert.Empty(t, owner)
		})
	}
}

// TestRestoreLastAdmin covers a restore that would leave no enabled admin.
// Nothing changes.
func TestRestoreLastAdmin(t *testing.T) {
	t.Parallel()

	for _, database := range backends {
		t.Run(string(database.driver), func(t *testing.T) {
			t.Parallel()

			store := storeOf(t, database)
			seed(t, store)

			snapshot, err := store.Snapshot(t.Context())
			require.NoError(t, err)

			snapshot.Users[0].Disabled = true
			snapshot.Settings = nil

			err = store.Restore(t.Context(), "nick", &snapshot, everything)
			require.ErrorIs(t, err, ErrLastAdmin)

			unchanged, err := store.Snapshot(t.Context())
			require.NoError(t, err)
			assert.False(t, unchanged.Users[0].Disabled)
			assert.Len(t, unchanged.Settings, 1, "nothing changed")
		})
	}
}

// TestBackupClosed covers a closed database failing both ways.
func TestBackupClosed(t *testing.T) {
	t.Parallel()

	store := storeOf(t, backends[0])
	require.NoError(t, store.db.Close())

	_, err := store.Snapshot(t.Context())
	require.Error(t, err)
	require.Error(t, store.Restore(t.Context(), "nick", &Snapshot{}, everything))
}
