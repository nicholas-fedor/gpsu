// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package theme

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/store"
)

// Store keeps the themes admins add and the site's default themes.
type Store interface {
	// Themes returns every stored theme.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - []store.Theme: the themes.
	//   - error: a failed query.
	Themes(ctx context.Context) ([]store.Theme, error)

	// CreateTheme stores a new theme.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - theme: the theme.
	//
	// Returns:
	//   - error: [store.ErrNameTaken], or a failed statement.
	CreateTheme(ctx context.Context, theme *store.Theme) error

	// UpdateTheme changes a theme's name and document.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - theme: the theme.
	//
	// Returns:
	//   - error: [store.ErrNotFound], [store.ErrNameTaken], or a failed
	//     statement.
	UpdateTheme(ctx context.Context, theme *store.Theme) error

	// DeleteTheme deletes a theme.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - id: the theme.
	//
	// Returns:
	//   - error: [store.ErrNotFound], or a failed statement.
	DeleteTheme(ctx context.Context, id string) error

	// Setting returns a setting's JSON document.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - name: the setting.
	//
	// Returns:
	//   - string: the document.
	//   - error: [store.ErrNotFound], or a failed query.
	Setting(ctx context.Context, name string) (string, error)

	// PutSetting stores a setting's JSON document.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - name: the setting.
	//   - value: the document.
	//   - at: when it changed.
	//   - by: the admin who changed it.
	//
	// Returns:
	//   - error: a failed statement.
	PutSetting(ctx context.Context, name, value string, at time.Time, by string) error

	// Audit records an event.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - event: the event.
	//
	// Returns:
	//   - error: a failed insert.
	Audit(ctx context.Context, event store.Event) error
}

// Logger records what the service could not do.
type Logger interface {
	// Warn records a failure that needs attention.
	//
	// Parameters:
	//   - ctx: the request scope.
	//   - msg: the static message.
	//   - args: key-value pairs.
	Warn(ctx context.Context, msg string, args ...any)
}

// Config is what a [Service] needs.
type Config struct {
	// Store keeps the themes and the defaults.
	Store Store

	// Log records stored themes and defaults that cannot be read.
	Log Logger

	// Now returns the current time.
	Now func() time.Time
}

// Entry is a theme ready to draw.
type Entry struct {
	// Resolved holds the theme's colors and checks.
	Resolved Resolved

	// Theme is the theme.
	Theme Theme

	// Hash names the version of the stylesheet. It changes when the colors
	// change.
	Hash string

	// CSS is the theme's stylesheet.
	CSS []byte
}

// Service keeps the themes and the site's defaults.
type Service struct {
	// catalog caches every theme and the defaults, or is nil until loaded.
	catalog atomic.Pointer[catalog]

	// cfg is the configuration.
	cfg Config
}

// catalog is every theme with the site's defaults.
type catalog struct {
	// byID finds an entry's index by its theme's ID.
	byID map[string]int

	// defaults are the site's defaults. Each names a theme of its kind.
	defaults Choice

	// entries are gpsu's themes, then the others by name.
	entries []Entry
}

// Stylesheet routes.
const (
	// SheetPrefix is the path every theme's stylesheet is served under.
	SheetPrefix = "/themes/"

	// sheetSuffix ends a stylesheet's path.
	sheetSuffix = ".css"
)

// Service settings.
const (
	// settingName is the setting that stores the defaults.
	settingName = "themes"

	// keyError is the log key of an error.
	keyError = "error"

	// hashLength is how many hex digits of the stylesheet's SHA-256 name its
	// version.
	hashLength = 12

	// idBytes is how many random bytes name a new theme.
	idBytes = 5

	// idPrefix starts the ID of a theme an admin adds.
	idPrefix = "custom-"
)

// Service errors.
var (
	// ErrNotFound reports a theme that does not exist.
	ErrNotFound = errors.New("theme: no such theme")

	// ErrBuiltin reports a change to a theme gpsu ships.
	ErrBuiltin = errors.New("theme: gpsu ships this theme, so duplicate it to change it")

	// ErrNameTaken reports a name another theme has in any case.
	ErrNameTaken = errors.New("theme: another theme has the name")
)

// New returns a service.
//
// Parameters:
//   - cfg: the store, logger, and clock.
//
// Returns:
//   - *Service: the service.
func New(cfg Config) *Service {
	return &Service{catalog: atomic.Pointer[catalog]{}, cfg: cfg}
}

// SheetPath returns the path of a theme's stylesheet.
//
// Parameters:
//   - id: the theme.
//
// Returns:
//   - string: the path such as "/themes/dracula.css".
func SheetPath(id string) string {
	return SheetPrefix + id + sheetSuffix
}

// SheetID returns the theme a stylesheet path names.
//
// Parameters:
//   - name: the path's last segment such as "dracula.css".
//
// Returns:
//   - string: the theme's ID.
//   - bool: false for a name that is not a stylesheet.
func SheetID(name string) (string, bool) {
	id, found := strings.CutSuffix(name, sheetSuffix)

	return id, found && id != ""
}

// Add stores a theme an admin made or imported. gpsu gives it a new ID.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin to record in the audit log.
//   - added: the theme. Its source is [Added] or [Imported].
//
// Returns:
//   - string: the theme's ID.
//   - error: [ErrInvalid], [ErrNameTaken], or a failed statement.
func (s *Service) Add(ctx context.Context, actor string, added Theme) (string, error) {
	if added.Source != Imported {
		added.Source = Added
	}

	err := s.checkNew(&added)
	if err != nil {
		return "", err
	}

	id, now := newID(), s.cfg.Now()

	err = s.cfg.Store.CreateTheme(ctx, &store.Theme{
		Created: now, Updated: now, ID: id, Name: added.Name, Source: string(added.Source),
		Document: string(Encode(&added)), CreatedBy: actor, UpdatedBy: actor,
	})
	if errors.Is(err, store.ErrNameTaken) {
		return "", ErrNameTaken
	}

	if err != nil {
		return "", fmt.Errorf("theme: %w", err)
	}

	s.Forget()

	action := "theme-add"
	if added.Source == Imported {
		action = "theme-import"
	}

	s.audit(ctx, actor, action, added.Name)

	return id, nil
}

// Catalog returns every theme. gpsu's own come first. The others follow by
// name.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - []Entry: the themes.
//   - error: a failed query.
func (s *Service) Catalog(ctx context.Context) ([]Entry, error) {
	loaded, err := s.load(ctx)
	if err != nil {
		return nil, err
	}

	return append([]Entry(nil), loaded.entries...), nil
}

// Change replaces a theme an admin added. It keeps its ID and source.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin to record in the audit log.
//   - changed: the theme with its ID.
//
// Returns:
//   - error: [ErrBuiltin], [ErrNotFound], [ErrInvalid], [ErrNameTaken], or a
//     failed statement.
func (s *Service) Change(ctx context.Context, actor string, changed Theme) error {
	current, err := s.Entry(ctx, changed.ID)
	if err != nil {
		return err
	}

	if current.Theme.Source == Builtin {
		return ErrBuiltin
	}

	changed.Source = current.Theme.Source

	err = s.checkNew(&changed)
	if err != nil {
		return err
	}

	err = s.cfg.Store.UpdateTheme(ctx, &store.Theme{
		Created: time.Time{}, Updated: s.cfg.Now(), ID: changed.ID, Name: changed.Name, Source: "",
		Document: string(Encode(&changed)), CreatedBy: "", UpdatedBy: actor,
	})

	switch {
	case errors.Is(err, store.ErrNameTaken):
		return ErrNameTaken
	case errors.Is(err, store.ErrNotFound):
		return ErrNotFound
	case err != nil:
		return fmt.Errorf("theme: %w", err)
	default:
	}

	s.Forget()
	s.audit(ctx, actor, "theme-change", changed.Name)

	return nil
}

// Defaults returns the site's defaults. Each names a theme of its kind.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - Choice: the defaults.
//   - error: a failed query.
func (s *Service) Defaults(ctx context.Context) (Choice, error) {
	loaded, err := s.load(ctx)
	if err != nil {
		return Choice{}, err
	}

	return loaded.defaults, nil
}

// Duplicate adds a copy of a theme under a name no theme has. The copy holds
// every palette color as the original resolved it. A copy of a theme gpsu
// ships drops its overrides. Its palette then drives every color. A copy of
// an added theme keeps them.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin to record in the audit log.
//   - id: the theme to copy.
//
// Returns:
//   - string: the copy's ID.
//   - error: [ErrNotFound], or a failed statement.
func (s *Service) Duplicate(ctx context.Context, actor, id string) (string, error) {
	loaded, err := s.load(ctx)
	if err != nil {
		return "", err
	}

	index, found := loaded.byID[id]
	if !found {
		return "", ErrNotFound
	}

	original := &loaded.entries[index]

	copied := original.Theme.Clone()

	copied.Palette, copied.Source = original.Resolved.Palette(), Added
	copied.Name = loaded.freeName(copied.Name)

	if original.Theme.Source == Builtin {
		copied.Overrides = nil
	}

	return s.Add(ctx, actor, copied)
}

// Entry returns a theme.
//
// Parameters:
//   - ctx: cancellation.
//   - id: the theme.
//
// Returns:
//   - Entry: the theme.
//   - error: [ErrNotFound], or a failed query.
func (s *Service) Entry(ctx context.Context, id string) (Entry, error) {
	loaded, err := s.load(ctx)
	if err != nil {
		return Entry{}, err
	}

	index, found := loaded.byID[id]
	if !found {
		return Entry{}, ErrNotFound
	}

	return loaded.entries[index], nil
}

// Forget drops the cached themes and defaults. The next read loads them
// again. A restore that replaces them calls it.
func (s *Service) Forget() {
	s.catalog.Store(nil)
}

// Pick returns the themes a page draws with. A field the choice leaves empty
// takes the site's default. So does a theme that is gone or of the other
// kind.
//
// Parameters:
//   - ctx: cancellation.
//   - choice: the themes someone picked.
//
// Returns:
//   - Selection: the themes.
//   - error: a failed query.
func (s *Service) Pick(ctx context.Context, choice Choice) (Selection, error) {
	loaded, err := s.load(ctx)
	if err != nil {
		return Selection{}, err
	}

	mode := choice.Mode
	if mode == "" || !mode.Valid() {
		mode = loaded.defaults.Mode
	}

	return Selection{
		Light: loaded.pick(choice.Light, loaded.defaults.Light, Light),
		Dark:  loaded.pick(choice.Dark, loaded.defaults.Dark, Dark),
		Mode:  mode,
	}, nil
}

// Remove deletes a theme an admin added. Users who picked it get the
// site's default. A default that named it falls back to gpsu's own.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin to record in the audit log.
//   - id: the theme.
//
// Returns:
//   - error: [ErrBuiltin], [ErrNotFound], or a failed statement.
func (s *Service) Remove(ctx context.Context, actor, id string) error {
	current, err := s.Entry(ctx, id)
	if err != nil {
		return err
	}

	if current.Theme.Source == Builtin {
		return ErrBuiltin
	}

	err = s.cfg.Store.DeleteTheme(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}

	if err != nil {
		return fmt.Errorf("theme: %w", err)
	}

	s.Forget()
	s.audit(ctx, actor, "theme-delete", current.Theme.Name)

	return nil
}

// SaveDefaults replaces the site's defaults.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin to record in the audit log.
//   - defaults: the mode and a light and a dark theme.
//
// Returns:
//   - error: [ErrInvalid] for a missing mode or a theme that is gone or of
//     the other kind, or a failed statement.
func (s *Service) SaveDefaults(ctx context.Context, actor string, defaults Choice) error {
	loaded, err := s.load(ctx)
	if err != nil {
		return err
	}

	err = defaults.Validate()
	if err != nil {
		return err
	}

	light, dark := loaded.find(defaults.Light, Light), loaded.find(defaults.Dark, Dark)

	switch {
	case defaults.Mode == "":
		return refusal.Newf(ErrInvalid, "pick a mode")
	case light == nil:
		return refusal.Newf(ErrInvalid, "pick a light theme")
	case dark == nil:
		return refusal.Newf(ErrInvalid, "pick a dark theme")
	default:
	}

	value, err := json.Marshal(defaults) //nolint:errchkjson // A choice holds only strings.
	if err != nil {
		return fmt.Errorf("theme: encode defaults: %w", err)
	}

	err = s.cfg.Store.PutSetting(ctx, settingName, string(value), s.cfg.Now(), actor)
	if err != nil {
		return fmt.Errorf("theme: %w", err)
	}

	s.Forget()
	s.audit(ctx, actor, "theme-defaults-change",
		fmt.Sprintf("Mode %s, light %s, dark %s.", defaults.Mode, light.Theme.Name, dark.Theme.Name))

	return nil
}

// Href returns the link to the entry's stylesheet. The link names the
// stylesheet's version. A changed theme therefore gets a new link.
//
// Returns:
//   - string: the link such as "/themes/dracula.css?v=0123456789ab".
func (e *Entry) Href() string {
	return SheetPath(e.Theme.ID) + "?v=" + e.Hash
}

// audit records a change. It logs a failure to record it.
//
// Parameters:
//   - ctx: cancellation.
//   - actor: the admin.
//   - action: what happened.
//   - detail: the change.
func (s *Service) audit(ctx context.Context, actor, action, detail string) {
	err := s.cfg.Store.Audit(ctx, store.Event{
		Time: s.cfg.Now(), ID: 0, Actor: actor, Action: action, Server: "", Detail: detail,
	})
	if err != nil {
		s.cfg.Log.Warn(ctx, "Recording an audit event failed", keyError, err)
	}
}

// checkNew reports a theme an admin may not store. Its name may not match
// a theme gpsu ships in any case.
//
// Parameters:
//   - candidate: the theme.
//
// Returns:
//   - error: [ErrInvalid], or [ErrNameTaken].
func (s *Service) checkNew(candidate *Theme) error {
	err := candidate.Validate()
	if err != nil {
		return err
	}

	for _, builtin := range bundled() {
		if strings.EqualFold(builtin.Name, candidate.Name) {
			return ErrNameTaken
		}
	}

	return nil
}

// load returns every theme and the defaults. It reads them once. A stored
// theme or default that cannot be read is logged and left out.
//
// Parameters:
//   - ctx: cancellation.
//
// Returns:
//   - *catalog: the themes and the defaults.
//   - error: a failed query.
func (s *Service) load(ctx context.Context) (*catalog, error) {
	if cached := s.catalog.Load(); cached != nil {
		return cached, nil
	}

	stored, err := s.cfg.Store.Themes(ctx)
	if err != nil {
		return nil, fmt.Errorf("theme: %w", err)
	}

	loaded := &catalog{byID: map[string]int{}, entries: nil, defaults: DefaultChoice()}

	for _, builtin := range bundled() {
		loaded.add(builtin)
	}

	for _, row := range stored {
		decoded, decodeErr := Decode([]byte(row.Document))
		if decodeErr != nil {
			s.cfg.Log.Warn(ctx, "A stored theme is invalid, so it is left out", keyError, decodeErr)

			continue
		}

		decoded.ID, decoded.Source = row.ID, Source(row.Source)
		loaded.add(decoded)
	}

	err = s.loadDefaults(ctx, loaded)
	if err != nil {
		return nil, err
	}

	s.catalog.CompareAndSwap(nil, loaded)

	return s.catalog.Load(), nil
}

// loadDefaults reads the site's defaults into a catalog. A default that
// names a theme that is gone or of the other kind takes gpsu's own.
//
// Parameters:
//   - ctx: cancellation.
//   - loaded: the catalog with every theme.
//
// Returns:
//   - error: a failed query.
func (s *Service) loadDefaults(ctx context.Context, loaded *catalog) error {
	value, err := s.cfg.Store.Setting(ctx, settingName)

	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil
	case err != nil:
		return fmt.Errorf("theme: %w", err)
	default:
	}

	var stored Choice

	err = json.Unmarshal([]byte(value), &stored)
	if err == nil {
		err = stored.Validate()
	}

	if err != nil {
		s.cfg.Log.Warn(ctx, "Stored theme defaults are invalid, so gpsu's own apply", keyError, err)

		return nil
	}

	if stored.Mode != "" {
		loaded.defaults.Mode = stored.Mode
	}

	if loaded.find(stored.Light, Light) != nil {
		loaded.defaults.Light = stored.Light
	}

	if loaded.find(stored.Dark, Dark) != nil {
		loaded.defaults.Dark = stored.Dark
	}

	return nil
}

// add resolves a theme into the catalog.
//
// Parameters:
//   - added: the theme with its ID.
func (c *catalog) add(added Theme) {
	resolved := added.Resolve()
	sheet := resolved.CSS()
	sum := sha256.Sum256(sheet)

	c.byID[added.ID] = len(c.entries)
	c.entries = append(c.entries, Entry{
		Resolved: resolved, Theme: added, Hash: hex.EncodeToString(sum[:])[:hashLength], CSS: sheet,
	})
}

// find returns a theme of a kind.
//
// Parameters:
//   - id: the theme.
//   - kind: the kind it must be.
//
// Returns:
//   - *Entry: a copy of the theme, or nil when it is gone or of the other
//     kind.
func (c *catalog) find(id string, kind Kind) *Entry {
	index, found := c.byID[id]
	if !found || c.entries[index].Theme.Kind != kind {
		return nil
	}

	entry := c.entries[index]

	return &entry
}

// freeName returns a name for a copy that no theme has in any case. It is
// the original's name with " copy" and a number after it when needed.
//
// Parameters:
//   - name: the original's name.
//
// Returns:
//   - string: the name, at most [MaxName] characters.
func (c *catalog) freeName(name string) string {
	taken := make(map[string]bool, len(c.entries))
	for i := range c.entries {
		taken[strings.ToLower(c.entries[i].Theme.Name)] = true
	}

	for number := 1; ; number++ {
		suffix := " copy"
		if number > 1 {
			suffix += " " + strconv.Itoa(number)
		}

		base := []rune(name)
		if room := MaxName - utf8.RuneCountInString(suffix); len(base) > room {
			base = base[:room]
		}

		candidate := strings.TrimSpace(string(base)) + suffix
		if !taken[strings.ToLower(candidate)] {
			return candidate
		}
	}
}

// pick returns the first theme of a kind that exists. It tries the chosen
// theme, then the default, then gpsu's own.
//
// Parameters:
//   - chosen: the theme someone picked, or "".
//   - fallback: the site's default.
//   - kind: the kind.
//
// Returns:
//   - *Entry: a copy of the theme.
func (c *catalog) pick(chosen, fallback string, kind Kind) *Entry {
	for _, id := range []string{chosen, fallback, DefaultID(kind)} {
		if entry := c.find(id, kind); entry != nil {
			return entry
		}
	}

	return nil
}

// newID returns a new theme's ID.
//
// Returns:
//   - string: the ID such as "custom-0a1b2c3d4e".
func newID() string {
	var random [idBytes]byte

	_, _ = rand.Read(random[:]) // It never fails. It crashes the program instead.

	return idPrefix + hex.EncodeToString(random[:])
}
