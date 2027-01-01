// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/control"
	"github.com/nicholas-fedor/gpsu/internal/diagnosis"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/store"
	"github.com/nicholas-fedor/gpsu/internal/util"
)

// Store reads and restores the state a backup holds.
type Store interface {
	// Owner returns the subject of the user who owns gpsu.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - string: the owner's subject, or "" for none.
	//   - error: a failed query.
	Owner(ctx context.Context) (string, error)

	// Restore applies sections of a snapshot in one transaction. It leaves out
	// what the admin may not restore.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin who restores.
	//   - snapshot: the state to restore.
	//   - sections: what to restore.
	//
	// Returns:
	//   - error: [store.ErrLastAdmin], [store.ErrOwner], a refusal with
	//     [store.ErrBadEntry], or a failed statement.
	Restore(ctx context.Context, actor string, snapshot *store.Snapshot, sections store.Sections) error

	// Schema returns the schema version the store migrated to.
	//
	// Returns:
	//   - int: the version.
	Schema() int

	// Snapshot reads the state a backup keeps.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - store.Snapshot: the state.
	//   - error: a failed query.
	Snapshot(ctx context.Context) (store.Snapshot, error)
}

// Auditor records a restore in the audit log.
type Auditor interface {
	// Audit appends an event to the audit log.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - event: the event.
	//
	// Returns:
	//   - error: a failed insert.
	Audit(ctx context.Context, event store.Event) error
}

// Cache holds stored state in memory. A restore must drop it.
type Cache interface {
	// Forget drops what the cache holds.
	Forget()
}

// Config is what a [Service] needs.
type Config struct {
	// Store reads and restores the state.
	Store Store

	// Audit records restores.
	Audit Auditor

	// Log records a backup or an audit entry that could not be written.
	Log control.Logger

	// Failed hears of a scheduled backup that failed, or is nil.
	Failed func(err error)

	// Now returns the current time.
	Now func() time.Time

	// Dir is the directory the backups live in.
	Dir string

	// Version is this gpsu's version.
	Version string

	// Plans says when the daily backup runs and how many backups stay.
	Plans *Planner

	// Caches are dropped after a restore.
	Caches []Cache
}

// Service keeps the backups and restores them.
type Service struct {
	// cfg is what it needs.
	cfg Config
}

// Backup is one backup in the directory.
type Backup struct {
	// ID names it among the backups.
	ID string

	// Header describes it.
	Header Header

	// Size is the file's size in bytes.
	Size int64

	// Users counts its users.
	Users int

	// Dashboards counts its dashboards.
	Dashboards int

	// Tokens counts its API tokens.
	Tokens int
}

// File names.
const (
	// extension ends every backup's file name.
	extension = ".gpsu"

	// idLayout formats when a backup was made for use in its ID.
	idLayout = "20060102T150405Z"

	// filePerm lets only gpsu read a backup. A backup holds email addresses and
	// token hashes.
	filePerm = 0o600

	// dirPerm lets only gpsu list the backups.
	dirPerm = 0o700
)

// Audit actions.
const (
	// actionRestored is a backup restored.
	actionRestored = "backup-restored"

	// actionDownloaded is a backup downloaded. It holds email addresses and
	// token hashes. Who takes a copy is therefore recorded.
	actionDownloaded = "backup-downloaded"

	// keyBackup is the log key of a backup's ID.
	keyBackup = "backup"

	// keyError is the log key of an error.
	keyError = "error"
)

// Errors.
var (
	// ErrNotFound reports a backup that is not in the directory.
	ErrNotFound = errors.New("backup: not found")

	// ErrNotWritten reports a backup that could not be written. Its message says
	// why. The service has logged the failure.
	ErrNotWritten = errors.New("backup: not written")

	// ErrNewerSchema reports a backup made from a newer database schema.
	ErrNewerSchema = errors.New("backup: made by a newer gpsu")
)

// idPattern matches a backup's ID. No request can then name another file.
var idPattern = regexp.MustCompile(`^\d{8}T\d{6}Z-[a-z-]+$`)

// New returns a service.
//
// Parameters:
//   - cfg: what it needs.
//
// Returns:
//   - *Service: the service.
func New(cfg Config) *Service {
	return &Service{cfg: cfg}
}

// Create makes a backup of the current state and writes it whole. The backup
// counts only once it reads back. Create then deletes the oldest backups past
// the number kept.
//
// Parameters:
//   - ctx: cancellation.
//   - kind: why it is made.
//
// Returns:
//   - Backup: the backup.
//   - error: a failed query, [ErrNotWritten], or a file that doesn't read back.
func (s *Service) Create(ctx context.Context, kind Kind) (Backup, error) {
	snapshot, err := s.cfg.Store.Snapshot(ctx)
	if err != nil {
		return Backup{}, fmt.Errorf("backup: %w", err)
	}

	now := s.cfg.Now().UTC()
	file := File{
		header: Header{
			Created: now, Kind: kind, Version: s.cfg.Version, Format: format, Schema: s.cfg.Store.Schema(),
		},
		snapshot: snapshot,
	}
	id := now.Format(idLayout) + "-" + string(kind)

	err = s.write(ctx, id, &file)
	if err != nil {
		return Backup{}, err
	}

	made, err := s.describe(id)
	if err != nil {
		return Backup{}, fmt.Errorf("backup: verify %s: %w", id, err)
	}

	s.prune(ctx)

	return made, nil
}

// Dir returns the directory the backups live in.
//
// Returns:
//   - string: the directory.
func (s *Service) Dir() string {
	return s.cfg.Dir
}

// Download returns a backup's file and records who took it.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin who downloads it.
//   - id: the backup's ID from [Service.List].
//
// Returns:
//   - []byte: the file.
//   - error: [ErrNotFound] for an ID that names no backup.
func (s *Service) Download(ctx context.Context, actor, id string) ([]byte, error) {
	data, err := s.Raw(id)
	if err != nil {
		return nil, err
	}

	s.audit(ctx, actor, actionDownloaded, id)

	return data, nil
}

// Import checks an uploaded file is a backup this gpsu can read and keeps it
// in the directory. It can then be restored like any other. The kept copy is
// marked as uploaded. Its creation time stays the time its state was taken.
//
// Parameters:
//   - ctx: carries values for logging.
//   - reader: the uploaded file.
//
// Returns:
//   - Backup: the kept backup.
//   - error: [ErrUnreadable] for a file that is not a backup, or
//     [ErrNotWritten].
func (s *Service) Import(ctx context.Context, reader io.Reader) (Backup, error) {
	file, err := Decode(reader)
	if err != nil {
		return Backup{}, err
	}

	file.header.Kind = KindUploaded

	id := s.cfg.Now().UTC().Format(idLayout) + "-" + string(KindUploaded)

	err = s.write(ctx, id, &file)
	if err != nil {
		return Backup{}, err
	}

	return s.describe(id)
}

// List returns the backups in the directory with the newest first. A file that
// cannot be read is left out.
//
// Returns:
//   - []Backup: the backups.
//   - error: a directory that cannot be read.
func (s *Service) List() ([]Backup, error) {
	entries, err := os.ReadDir(s.cfg.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("backup: list: %w", err)
	}

	var backups []Backup

	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), extension)
		if !ok || !idPattern.MatchString(id) {
			continue
		}

		made, err := s.describe(id)
		if err == nil {
			backups = append(backups, made)
		}
	}

	slices.SortFunc(backups, func(a, b Backup) int { return strings.Compare(b.ID, a.ID) })

	return backups, nil
}

// Load reads a backup in the directory.
//
// Parameters:
//   - id: the backup's ID from [Service.List].
//
// Returns:
//   - File: the backup.
//   - error: [ErrNotFound], or [ErrUnreadable].
func (s *Service) Load(id string) (File, error) {
	data, err := s.Raw(id)
	if err != nil {
		return File{}, err
	}

	return Decode(bytes.NewReader(data))
}

// Raw returns a backup's file as it is stored for a download to serve.
//
// Parameters:
//   - id: the backup's ID from [Service.List].
//
// Returns:
//   - []byte: the file.
//   - error: [ErrNotFound] for an ID that names no backup.
func (s *Service) Raw(id string) ([]byte, error) {
	if !idPattern.MatchString(id) {
		return nil, ErrNotFound
	}

	data, err := os.ReadFile(s.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("backup: read %s: %w", id, err)
	}

	return data, nil
}

// Restore applies sections of a backup. It first backs up the state it
// replaces. The restore can then be undone. It then drops every cache of
// stored state and records the restore in the audit log.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin who restores.
//   - file: the backup.
//   - sections: what to restore.
//
// Returns:
//   - Backup: the backup of the state replaced.
//   - error: [ErrNewerSchema], [store.ErrLastAdmin], [store.ErrOwner], a refusal
//     with [store.ErrBadEntry], [ErrNotWritten] before anything changed, or
//     another failure to back up or restore.
func (s *Service) Restore(ctx context.Context, actor string, file *File, sections store.Sections) (Backup, error) {
	if file.header.Schema > s.cfg.Store.Schema() {
		return Backup{}, fmt.Errorf("%w: schema %d, this gpsu knows %d", ErrNewerSchema, file.header.Schema,
			s.cfg.Store.Schema())
	}

	before, err := s.Create(ctx, KindBeforeRestore)
	if err != nil {
		return Backup{}, err
	}

	err = s.cfg.Store.Restore(ctx, actor, &file.snapshot, sections)
	if err != nil {
		return Backup{}, fmt.Errorf("backup: restore: %w", err)
	}

	for _, cache := range s.cfg.Caches {
		cache.Forget()
	}

	s.audit(ctx, actor, actionRestored, file.header.Created.UTC().Format(time.RFC3339)+" "+sectionNames(sections))

	return before, nil
}

// audit records an action in the audit log. It logs a failure to record it.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin.
//   - action: what they did.
//   - detail: adds context.
func (s *Service) audit(ctx context.Context, actor, action, detail string) {
	err := s.cfg.Audit.Audit(ctx, store.Event{
		Time: s.cfg.Now(), ID: 0, Actor: actor, Action: action, Server: "", Detail: detail,
	})
	if err != nil {
		s.cfg.Log.Warn(ctx, "A backup action could not be recorded in the audit log", keyError, err)
	}
}

// describe reads a backup in the directory and summarizes it.
//
// Parameters:
//   - id: the backup's ID.
//
// Returns:
//   - Backup: the summary.
//   - error: a file that cannot be read.
func (s *Service) describe(id string) (Backup, error) {
	info, err := os.Stat(s.path(id))
	if err != nil {
		return Backup{}, fmt.Errorf("backup: %w", err)
	}

	file, err := s.Load(id)
	if err != nil {
		return Backup{}, err
	}

	return Backup{
		Header: file.header, ID: id, Size: info.Size(), Users: len(file.snapshot.Users),
		Dashboards: len(file.snapshot.Dashboards), Tokens: len(file.snapshot.Tokens),
	}, nil
}

// path returns where a backup's file lives.
//
// Parameters:
//   - id: the backup's ID.
//
// Returns:
//   - string: the path.
func (s *Service) path(id string) string {
	return filepath.Join(s.cfg.Dir, id+extension)
}

// prune deletes the oldest backups past the number kept. Every kind counts
// toward that number. The newest backup from before an upgrade and the newest
// from before a restore stay even past it. Each is the way back from that
// change, and manual backups must never push it out. A file it cannot delete
// stays for the next time. So do all of them when the plan cannot be read.
//
// Parameters:
//   - ctx: cancellation.
func (s *Service) prune(ctx context.Context) {
	plan, err := s.cfg.Plans.Plan(ctx)
	if err != nil {
		s.cfg.Log.Warn(ctx, "Reading the backup plan failed. No backup was deleted", keyError, err)

		return
	}

	backups, err := s.List()
	if err != nil {
		return
	}

	newest := make(map[Kind]bool)

	for i, backup := range backups {
		kind := backup.Header.Kind

		way := kind.undoes() && !newest[kind]
		if way {
			newest[kind] = true
		}

		if i < plan.Keep || way {
			continue
		}

		_ = os.Remove(s.path(backup.ID))
	}
}

// write writes a backup whole or not at all. A backup is never half written. A
// failure is logged.
//
// Parameters:
//   - ctx: carries values for logging.
//   - id: the backup's ID.
//   - file: the backup.
//
// Returns:
//   - error: [ErrNotWritten].
func (s *Service) write(ctx context.Context, id string, file *File) error {
	err := os.MkdirAll(s.cfg.Dir, dirPerm)
	if err == nil {
		err = util.WriteFileAtomic(s.path(id), filePerm, file.Encode)
	}

	if err != nil {
		s.cfg.Log.Warn(ctx, "Writing a backup failed", keyBackup, id, keyError, err)

		return refusal.Wrap(ErrNotWritten, diagnosis.Backup(err), err)
	}

	return nil
}

// sectionNames names the sections a restore applies.
//
// Parameters:
//   - sections: the sections.
//
// Returns:
//   - string: their names such as "users, settings".
func sectionNames(sections store.Sections) string {
	var names []string

	for _, section := range []struct {
		name string
		on   bool
	}{
		{"users", sections.Users},
		{"settings", sections.Settings},
		{"dashboards", sections.Dashboards},
		{"tokens", sections.Tokens},
		{"curves", sections.Curves},
		{"servers", sections.Servers},
	} {
		if section.on {
			names = append(names, section.name)
		}
	}

	return strings.Join(names, ", ")
}
