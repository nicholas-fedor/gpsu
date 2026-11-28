// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Header describes a backup.
type Header struct {
	// Created is when it was made.
	Created time.Time `json:"created"`

	// Kind is why it was made.
	Kind Kind `json:"kind"`

	// Version is the gpsu that made it.
	Version string `json:"version"`

	// Format is the file format's version.
	Format int `json:"format"`

	// Schema is the database schema version it was made from.
	Schema int `json:"schema"`
}

// File is a backup's header and the state it holds.
type File struct {
	// snapshot is the state it holds.
	snapshot store.Snapshot
	// header describes it.
	header Header
}

// Kind is why a backup was made.
type Kind string

// Kinds of backup.
const (
	// KindManual is a backup an admin asked for.
	KindManual Kind = "manual"

	// KindScheduled is a backup made on the schedule.
	KindScheduled Kind = "scheduled"

	// KindBeforeRestore is the state a restore replaced.
	KindBeforeRestore Kind = "before-restore"

	// KindUploaded is a backup an admin uploaded.
	KindUploaded Kind = "uploaded"

	// KindBeforeUpgrade is the state an upgrade of the database's schema
	// replaced.
	KindBeforeUpgrade Kind = "before-upgrade"
)

// File format.
const (
	// format is the file format this gpsu writes and reads.
	format = 1

	// maxUnzipped bounds a backup's decompressed size. A small upload then
	// cannot expand without limit.
	maxUnzipped = 64 << 20
)

// ErrUnreadable reports a file that is not a backup this gpsu can read.
var ErrUnreadable = errors.New("backup: not a backup this gpsu can read")

// Decode reads a backup.
//
// Parameters:
//   - reader: the file.
//
// Returns:
//   - File: the backup.
//   - error: [ErrUnreadable] for a file this gpsu cannot read. Such a file
//     is not a backup or comes from a newer format. It may also expand past
//     64 MiB.
func Decode(reader io.Reader) (File, error) {
	unzipped, err := gzip.NewReader(reader)
	if err != nil {
		return File{}, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}

	var stored wire

	decoder := json.NewDecoder(io.LimitReader(unzipped, maxUnzipped))
	decoder.DisallowUnknownFields()

	err = decoder.Decode(&stored)
	if err != nil {
		return File{}, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}

	if stored.Header.Format != format {
		return File{}, fmt.Errorf("%w: format %d, this gpsu reads %d", ErrUnreadable, stored.Header.Format, format)
	}

	return File{header: stored.Header, snapshot: stored.snapshot()}, nil
}

// undoes reports whether a backup of this kind is the way back from a change
// gpsu made. Those are the backups taken before an upgrade and before a
// restore.
//
// Returns:
//   - bool: true for [KindBeforeUpgrade] and [KindBeforeRestore].
func (k Kind) undoes() bool {
	return k == KindBeforeUpgrade || k == KindBeforeRestore
}

// Encode writes a backup.
//
// Parameters:
//   - writer: where it goes.
//
// Returns:
//   - error: a failure to write.
func (f *File) Encode(writer io.Writer) error {
	zipped := gzip.NewWriter(writer)

	err := json.NewEncoder(zipped).Encode(wireOf(f))
	if err != nil {
		return fmt.Errorf("backup: encode: %w", err)
	}

	err = zipped.Close()
	if err != nil {
		return fmt.Errorf("backup: compress: %w", err)
	}

	return nil
}

// Header returns what describes the backup.
//
// Returns:
//   - Header: the header.
func (f *File) Header() Header {
	return f.header
}

// Snapshot returns the state the backup holds.
//
// Returns:
//   - store.Snapshot: the state.
func (f *File) Snapshot() store.Snapshot {
	return f.snapshot
}
