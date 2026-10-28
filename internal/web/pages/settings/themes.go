// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package settings

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/nicholas-fedor/gpsu/internal/color"
	"github.com/nicholas-fedor/gpsu/internal/refusal"
	"github.com/nicholas-fedor/gpsu/internal/theme"
	"github.com/nicholas-fedor/gpsu/internal/web/authz"
	"github.com/nicholas-fedor/gpsu/internal/web/pages/frame"
	settingsUI "github.com/nicholas-fedor/gpsu/internal/web/ui/settings"
)

// Themes keeps the themes and the site's defaults.
type Themes interface {
	// Catalog returns every theme.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - []theme.Entry: the themes.
	//   - error: a failed query.
	Catalog(ctx context.Context) ([]theme.Entry, error)

	// Entry returns a theme.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - id: the theme.
	//
	// Returns:
	//   - theme.Entry: the theme.
	//   - error: [theme.ErrNotFound], or a failed query.
	Entry(ctx context.Context, id string) (theme.Entry, error)

	// Defaults returns the site's default themes.
	//
	// Parameters:
	//   - ctx: cancellation.
	//
	// Returns:
	//   - theme.Choice: the defaults.
	//   - error: a failed query.
	Defaults(ctx context.Context) (theme.Choice, error)

	// SaveDefaults replaces the site's default themes.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - defaults: the mode and a light and a dark theme.
	//
	// Returns:
	//   - error: [theme.ErrInvalid], or a failed statement.
	SaveDefaults(ctx context.Context, actor string, defaults theme.Choice) error

	// Add stores a theme an admin made or imported.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - added: the theme.
	//
	// Returns:
	//   - string: the theme's ID.
	//   - error: [theme.ErrInvalid], [theme.ErrNameTaken], or a failed
	//     statement.
	Add(ctx context.Context, actor string, added theme.Theme) (string, error)

	// Duplicate adds a copy of a theme.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - id: the theme to copy.
	//
	// Returns:
	//   - string: the copy's ID.
	//   - error: [theme.ErrNotFound], or a failed statement.
	Duplicate(ctx context.Context, actor, id string) (string, error)

	// Change replaces a theme an admin added.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - changed: the theme with its ID.
	//
	// Returns:
	//   - error: [theme.ErrBuiltin], [theme.ErrNotFound], [theme.ErrInvalid],
	//     [theme.ErrNameTaken], or a failed statement.
	Change(ctx context.Context, actor string, changed theme.Theme) error

	// Remove deletes a theme an admin added.
	//
	// Parameters:
	//   - ctx: cancellation.
	//   - actor: the admin.
	//   - id: the theme.
	//
	// Returns:
	//   - error: [theme.ErrBuiltin], [theme.ErrNotFound], or a failed
	//     statement.
	Remove(ctx context.Context, actor, id string) error
}

// Form field prefixes of the theme editor.
const (
	// paletteField starts a palette color's field.
	paletteField = "palette."

	// overrideField starts a token's override checkbox.
	overrideField = "override."

	// valueField starts a token's override color.
	valueField = "value."
)

// criticalLabel names the critical severity and the critical color.
const criticalLabel = "Critical"

// themeNotices confirm each change to the themes.
var themeNotices = map[string]string{
	"defaults":   "Default themes saved.",
	"duplicated": "Theme copied. Edit it below.",
	doneSaved:    "Theme saved.",
	"imported":   "Theme imported. Check its colors below.",
	"deleted":    "Theme deleted.",
}

// roleLabels name each palette color in the editor.
var roleLabels = map[theme.Role]string{
	theme.RoleBackground: "Page", theme.RoleSurface: "Cards", theme.RoleText: "Text", theme.RoleAccent: "Accent",
	theme.RoleNav: "Navigation", theme.RoleOK: "OK", theme.RoleWarn: "Warning", theme.RoleCritical: criticalLabel,
	theme.RoleInfo: "Info", theme.RoleCPU1: "CPU 1", theme.RoleCPU2: "CPU 2", theme.RoleInlet: "Inlet",
	theme.RoleExhaust: "Exhaust", theme.RoleFan: "Fans", theme.RolePower: "Power",
}

// sourceLabels name where each theme came from.
var sourceLabels = map[theme.Source]string{
	theme.Builtin: "Built in", theme.Added: "Added here", theme.Imported: "Imported",
}

// swatchTokens are the colors a theme's row shows.
var swatchTokens = []theme.Token{
	theme.Background, theme.Surface, theme.Text, theme.Accent, theme.OK, theme.Warn, theme.Critical,
}

// deleteTheme deletes a theme an admin added.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a theme that is not there, or a failed statement.
func (s *Page) deleteTheme(c fiber.Ctx) error {
	err := s.deps.Themes.Remove(c.Context(), authz.CallerOf(c).User.Subject, c.Params("id"))

	switch {
	case errors.Is(err, theme.ErrNotFound), errors.Is(err, theme.ErrBuiltin):
		return fiber.ErrNotFound
	case err != nil:
		return fmt.Errorf("delete theme: %w", err)
	default:
		return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/themes?done=deleted")
	}
}

// drawEditor draws the theme editor.
//
// Parameters:
//   - c: the request.
//   - status: the response's status.
//   - edited: the theme as it stands or as sent.
//   - notice: a confirmation, or "".
//   - problem: why a change failed, or "".
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) drawEditor(c fiber.Ctx, status int, edited *theme.Theme, notice, problem string) error {
	view, err := s.deps.Frame.Page(c, "Settings", "settings")
	if err != nil {
		return err
	}

	page := themeEditorOf(edited)

	page.Tabs, page.CSRFToken, page.Notice, page.Error = tabsOf("themes"), view.Shell.CSRFToken, notice, problem

	c.Status(status)

	return frame.Render(c, view.Shell, settingsUI.ThemeEditorPage(page))
}

// drawThemes draws the Themes page.
//
// Parameters:
//   - c: the request.
//   - status: the response's status.
//   - notice: a confirmation, or "".
//   - problem: why a change failed, or "".
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) drawThemes(c fiber.Ctx, status int, notice, problem string) error {
	var dialog *settingsUI.ThemeImport

	if c.Query("import") != "" {
		dialog = &settingsUI.ThemeImport{Error: "", Name: "", Kind: "", Notice: "", Document: "", Swatches: nil}
	}

	return s.drawThemesWith(c, status, notice, problem, dialog)
}

// drawThemesWith draws the Themes page with the import dialog open or
// closed.
//
// Parameters:
//   - c: the request.
//   - status: the response's status.
//   - notice: a confirmation, or "".
//   - problem: why a change failed, or "".
//   - dialog: the import dialog, or nil to leave it closed.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) drawThemesWith(
	c fiber.Ctx, status int, notice, problem string, dialog *settingsUI.ThemeImport,
) error {
	view, err := s.deps.Frame.Page(c, "Settings", "settings")
	if err != nil {
		return err
	}

	entries, err := s.deps.Themes.Catalog(c.Context())
	if err != nil {
		return fmt.Errorf("list themes: %w", err)
	}

	defaults, err := s.deps.Themes.Defaults(c.Context())
	if err != nil {
		return fmt.Errorf("read default themes: %w", err)
	}

	page := settingsUI.Themes{
		Deleting: nil, Import: dialog, Notice: notice, Error: problem, CSRFToken: view.Shell.CSRFToken,
		Summary: summaryOf(entries), Tabs: tabsOf("themes"), Rows: themeRows(entries, defaults),
		Defaults: defaultsFormOf(entries, defaults),
	}

	if id := c.Query("delete"); id != "" {
		for i := range page.Rows {
			if page.Rows[i].ID == id && !page.Rows[i].Builtin {
				page.Deleting = &page.Rows[i]
			}
		}
	}

	c.Status(status)

	return frame.Render(c, view.Shell, settingsUI.ThemesPage(page))
}

// duplicateTheme adds a copy of a theme and opens it in the editor.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a theme that is not there, or a failed statement.
func (s *Page) duplicateTheme(c fiber.Ctx) error {
	id, err := s.deps.Themes.Duplicate(c.Context(), authz.CallerOf(c).User.Subject, c.Params("id"))

	switch {
	case errors.Is(err, theme.ErrNotFound):
		return fiber.ErrNotFound
	case err != nil:
		return fmt.Errorf("duplicate theme: %w", err)
	default:
		return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/themes/" + id + "?done=duplicated")
	}
}

// editableTheme returns a theme an admin may edit.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - theme.Entry: the theme.
//   - error: a 404 for a theme that is not there or that gpsu ships, or a
//     failed query.
func (s *Page) editableTheme(c fiber.Ctx) (theme.Entry, error) {
	entry, err := s.deps.Themes.Entry(c.Context(), c.Params("id"))
	if errors.Is(err, theme.ErrNotFound) {
		return theme.Entry{}, fiber.ErrNotFound
	}

	if err != nil {
		return theme.Entry{}, fmt.Errorf("read theme: %w", err)
	}

	if entry.Theme.Source == theme.Builtin {
		return theme.Entry{}, fiber.ErrNotFound
	}

	return entry, nil
}

// exportTheme sends a theme as a gpsu theme file.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a theme that is not there, or a failed query.
func (s *Page) exportTheme(c fiber.Ctx) error {
	entry, err := s.deps.Themes.Entry(c.Context(), c.Params("id"))
	if errors.Is(err, theme.ErrNotFound) {
		return fiber.ErrNotFound
	}

	if err != nil {
		return fmt.Errorf("read theme: %w", err)
	}

	c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSONCharsetUTF8)
	c.Set(fiber.HeaderContentDisposition, `attachment; filename="`+fileName(entry.Theme.Name)+`.json"`)

	return c.Send(theme.Encode(&entry.Theme))
}

// importTheme imports the theme a confirmed import dialog holds. A name
// another theme has is shown again with the reason.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to write.
func (s *Page) importTheme(c fiber.Ctx) error {
	read, err := theme.Decode([]byte(c.FormValue("document")))
	if err != nil {
		return s.drawThemesWith(c, fiber.StatusBadRequest, "", "", &settingsUI.ThemeImport{
			Error: "Import failed. Choose the file again.", Name: "", Kind: "", Notice: "", Document: "",
			Swatches: nil,
		})
	}

	read.Name, read.Kind, read.Source = strings.TrimSpace(c.FormValue("name")), theme.Kind(c.FormValue("kind")),
		theme.Imported

	id, err := s.deps.Themes.Add(c.Context(), authz.CallerOf(c).User.Subject, read)

	var problem string

	switch {
	case err == nil:
		return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/themes/" + id + "?done=imported")
	case errors.Is(err, theme.ErrNameTaken):
		problem = "Nothing was imported. Another theme has that name."
	case errors.Is(err, theme.ErrInvalid):
		problem = "Nothing was imported. " + refusal.Sentence(err)
	default:
		return fmt.Errorf("import theme: %w", err)
	}

	dialog := importDialogOf(read, "")

	dialog.Error = problem

	return s.drawThemesWith(c, fiber.StatusBadRequest, "", "", &dialog)
}

// previewTheme draws the editor with the colors as sent without saving
// them.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a theme that is not there, or a failure to write.
func (s *Page) previewTheme(c fiber.Ctx) error {
	entry, err := s.editableTheme(c)
	if err != nil {
		return err
	}

	sent := themeOf(c, &entry.Theme)

	return s.drawEditor(c, fiber.StatusOK, &sent, "Preview only. Save to keep these colors.", "")
}

// readThemeFile reads an uploaded theme file. It shows what gpsu read in the
// import dialog. A file gpsu cannot read is shown with the reason.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failure to open the upload, or a failure to write.
func (s *Page) readThemeFile(c fiber.Ctx) error {
	refuse := func(reason string) error {
		return s.drawThemesWith(c, fiber.StatusBadRequest, "", "", &settingsUI.ThemeImport{
			Error: reason, Name: "", Kind: "", Notice: "", Document: "", Swatches: nil,
		})
	}

	header, err := c.FormFile("file")
	if err != nil {
		return refuse("Choose a theme file.")
	}

	upload, err := header.Open()
	if err != nil {
		return fmt.Errorf("open upload: %w", err)
	}

	defer upload.Close()

	data, err := io.ReadAll(io.LimitReader(upload, theme.MaxImport+1))
	if err != nil {
		return fmt.Errorf("read upload: %w", err)
	}

	read, err := theme.Import(header.Filename, data)
	if err != nil {
		return refuse("That file cannot be read. " + refusal.Sentence(err))
	}

	dialog := importDialogOf(read.Theme, read.Format)

	return s.drawThemesWith(c, fiber.StatusOK, "", "", &dialog)
}

// saveTheme saves the editor's form. A theme gpsu cannot use is shown again
// as sent with the reason.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a theme that is not there, or a failed statement.
func (s *Page) saveTheme(c fiber.Ctx) error {
	entry, err := s.editableTheme(c)
	if err != nil {
		return err
	}

	sent := themeOf(c, &entry.Theme)

	err = s.deps.Themes.Change(c.Context(), authz.CallerOf(c).User.Subject, sent)

	switch {
	case err == nil:
		return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/themes/" + sent.ID + "?done=saved")
	case errors.Is(err, theme.ErrNotFound), errors.Is(err, theme.ErrBuiltin):
		return fiber.ErrNotFound
	case errors.Is(err, theme.ErrNameTaken):
		return s.drawEditor(c, fiber.StatusBadRequest, &sent, "", "Nothing was saved. Another theme has that name.")
	case errors.Is(err, theme.ErrInvalid):
		return s.drawEditor(c, fiber.StatusBadRequest, &sent, "",
			"Nothing was saved. "+refusal.Sentence(err))
	default:
		return fmt.Errorf("save theme: %w", err)
	}
}

// saveThemeDefaults saves the site's default themes.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed statement, or a failure to write.
func (s *Page) saveThemeDefaults(c fiber.Ctx) error {
	chosen := theme.Choice{
		Mode: theme.Mode(c.FormValue("mode")), Light: c.FormValue("light"), Dark: c.FormValue("dark"),
	}

	err := s.deps.Themes.SaveDefaults(c.Context(), authz.CallerOf(c).User.Subject, chosen)

	switch {
	case errors.Is(err, theme.ErrInvalid):
		return s.drawThemes(c, fiber.StatusBadRequest, "", "Nothing was saved. "+refusal.Sentence(err))
	case err != nil:
		return fmt.Errorf("save default themes: %w", err)
	default:
		return c.Redirect().Status(fiber.StatusSeeOther).To("/settings/themes?done=defaults")
	}
}

// showEditor draws the editor of a theme an admin added.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a 404 for a theme that is not there, or a failure to write.
func (s *Page) showEditor(c fiber.Ctx) error {
	entry, err := s.editableTheme(c)
	if err != nil {
		return err
	}

	return s.drawEditor(c, fiber.StatusOK, &entry.Theme, themeNotices[c.Query("done")], "")
}

// showThemes draws the Themes page. ?done= names a change just made.
//
// Parameters:
//   - c: the request.
//
// Returns:
//   - error: a failed query, or a failure to write.
func (s *Page) showThemes(c fiber.Ctx) error {
	return s.drawThemes(c, fiber.StatusOK, themeNotices[c.Query("done")], "")
}

// importDialogOf builds the import dialog's second step for a theme read
// from a file.
//
// Parameters:
//   - read: the theme.
//   - format: the format it was read as, or "" when it is not known.
//
// Returns:
//   - settingsUI.ThemeImport: the dialog.
func importDialogOf(read theme.Theme, format theme.Format) settingsUI.ThemeImport {
	resolved := read.Resolve()

	notice := "gpsu read the file."
	if format != "" {
		notice = "gpsu read the file in the " + string(format) + " format."
	}

	raised := resolved.Raised()
	if len(raised) > 0 {
		names := make([]string, 0, len(raised))
		for _, adjustment := range raised {
			names = append(names, string(adjustment.Token))
		}

		notice += " It raised " + colorCount(len(raised)) + " to reach contrast: " + strings.Join(names, ", ") + "."
	}

	dialog := settingsUI.ThemeImport{
		Error: "", Name: read.Name, Kind: string(read.Kind), Notice: notice, Document: string(theme.Encode(&read)),
		Swatches: make([]string, 0, len(swatchTokens)),
	}

	for _, token := range swatchTokens {
		dialog.Swatches = append(dialog.Swatches, resolved.Colors[token].Hex())
	}

	return dialog
}

// checkRows describes each contrast check.
//
// Parameters:
//   - resolved: the theme's colors.
//
// Returns:
//   - []settingsUI.CheckRow: the checks.
func checkRows(resolved *theme.Resolved) []settingsUI.CheckRow {
	adjusted := make(map[theme.Token]bool, len(resolved.Adjusted))
	for _, adjustment := range resolved.Adjusted {
		adjusted[adjustment.Token] = true
	}

	rows := make([]settingsUI.CheckRow, 0, len(resolved.Results))

	for i := range resolved.Results {
		result := &resolved.Results[i]

		state := "pass"

		switch {
		case !result.Passes():
			state = "fails"
		case adjusted[result.Check.Foreground]:
			state = "adjusted"
		default:
		}

		rows = append(rows, settingsUI.CheckRow{
			Pair:  string(result.Check.Foreground) + " on " + string(result.Against),
			Ratio: strconv.FormatFloat(result.Ratio, 'f', 2, 64) + ":1",
			Need:  strconv.FormatFloat(result.Check.Ratio, 'f', -1, 64) + ":1", State: state,
		})
	}

	return rows
}

// creditOf describes who made a bundled theme.
//
// Parameters:
//   - entry: the theme.
//
// Returns:
//   - *settingsUI.ThemeCredit: the credit, or nil for a theme gpsu made or
//     one an admin added.
func creditOf(entry *theme.Entry) *settingsUI.ThemeCredit {
	credit := entry.Theme.Credit
	if credit == nil || entry.Theme.Source != theme.Builtin {
		return nil
	}

	return &settingsUI.ThemeCredit{
		Line: credit.Author + " · " + credit.License + " License", Copyright: credit.Copyright, URL: credit.URL,
		Host: strings.TrimPrefix(credit.URL, "https://"),
	}
}

// defaultsFormOf builds the form of the site's default themes.
//
// Parameters:
//   - entries: every theme.
//   - defaults: the site's defaults.
//
// Returns:
//   - settingsUI.ThemeDefaults: the form.
func defaultsFormOf(entries []theme.Entry, defaults theme.Choice) settingsUI.ThemeDefaults {
	form := settingsUI.ThemeDefaults{
		Mode: string(defaults.Mode), Light: defaults.Light, Dark: defaults.Dark, LightOptions: nil, DarkOptions: nil,
	}

	for i := range entries {
		option := settingsUI.Option{Value: entries[i].Theme.ID, Label: entries[i].Theme.Name}

		if entries[i].Theme.Kind == theme.Dark {
			form.DarkOptions = append(form.DarkOptions, option)
		} else {
			form.LightOptions = append(form.LightOptions, option)
		}
	}

	return form
}

// themeEditorOf builds the editor of a theme.
//
// Parameters:
//   - edited: the theme.
//
// Returns:
//   - settingsUI.ThemeEditor: the editor without its tabs, token, or
//     banners.
func themeEditorOf(edited *theme.Theme) settingsUI.ThemeEditor {
	resolved := edited.Resolve()
	palette := resolved.Palette()

	page := settingsUI.ThemeEditor{
		Preview: map[string]string{}, Notice: "", Error: "", CSRFToken: "", ID: edited.ID, Name: edited.Name,
		Kind: string(edited.Kind), Adjusted: adjustedText(resolved.Adjusted), Tabs: nil, Groups: nil,
		Overrides: nil, Checks: checkRows(&resolved), Deleting: false,
	}

	for token, c := range resolved.Colors {
		page.Preview[string(token)] = c.Hex()
	}

	for _, group := range theme.Groups() {
		fields := make([]settingsUI.ColorField, 0, len(group.Roles))

		for _, role := range group.Roles {
			fields = append(fields, settingsUI.ColorField{
				Name: string(role), Label: roleLabels[role], Value: strings.ToLower(palette[role].Hex()),
			})
		}

		page.Groups = append(page.Groups, settingsUI.ColorGroup{Name: group.Name, Fields: fields})
	}

	for _, token := range theme.AllTokens() {
		_, on := edited.Overrides[token]

		page.Overrides = append(page.Overrides, settingsUI.TokenField{
			Token: string(token), Value: strings.ToLower(resolved.Colors[token].Hex()), On: on,
		})
	}

	return page
}

// adjustedText says which colors gpsu raised for contrast.
//
// Parameters:
//   - adjusted: the colors gpsu changed.
//
// Returns:
//   - string: the sentence, or "" when gpsu changed nothing.
func adjustedText(adjusted []theme.Adjustment) string {
	if len(adjusted) == 0 {
		return ""
	}

	names := make([]string, 0, len(adjusted))
	for _, adjustment := range adjusted {
		names = append(names, string(adjustment.Token))
	}

	return "gpsu raised " + colorCount(len(adjusted)) + " to reach contrast: " + strings.Join(names, ", ") + "."
}

// colorCount says how many colors there are.
//
// Parameters:
//   - count: the number.
//
// Returns:
//   - string: the count such as "1 color" or "3 colors".
func colorCount(count int) string {
	if count == 1 {
		return "1 color"
	}

	return strconv.Itoa(count) + " colors"
}

// fileName turns a theme's name into a safe file name.
//
// Parameters:
//   - name: the name.
//
// Returns:
//   - string: lower case letters, digits, and dashes, or "theme".
func fileName(name string) string {
	var out strings.Builder

	dash := false

	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			out.WriteRune(r)

			dash = false
		case !dash && out.Len() > 0:
			out.WriteByte('-')

			dash = true
		default:
		}
	}

	file := strings.TrimSuffix(out.String(), "-")
	if file == "" {
		return "theme"
	}

	return file
}

// summaryOf counts the themes.
//
// Parameters:
//   - entries: every theme.
//
// Returns:
//   - string: the counts such as "27 themes · 25 built in · 2 added here".
func summaryOf(entries []theme.Entry) string {
	builtin := 0

	for i := range entries {
		if entries[i].Theme.Source == theme.Builtin {
			builtin++
		}
	}

	return strconv.Itoa(len(entries)) + " themes · " + strconv.Itoa(builtin) + " built in · " +
		strconv.Itoa(len(entries)-builtin) + " added here"
}

// themeOf reads the editor's form into a theme. A color that does not parse
// keeps the theme's own.
//
// Parameters:
//   - c: the request.
//   - current: the theme as stored.
//
// Returns:
//   - theme.Theme: the theme as sent.
func themeOf(c fiber.Ctx, current *theme.Theme) theme.Theme {
	sent := current.Clone()

	sent.Name, sent.Kind = strings.TrimSpace(c.FormValue("name")), theme.Kind(c.FormValue("kind"))
	sent.Palette, sent.Overrides = make(theme.Palette), make(theme.Colors)

	resolved := current.Resolve()
	stored := resolved.Palette()

	for _, group := range theme.Groups() {
		for _, role := range group.Roles {
			parsed, err := color.ParseHex(c.FormValue(paletteField + string(role)))
			if err != nil {
				parsed = stored[role]
			}

			sent.Palette[role] = parsed
		}
	}

	for _, token := range theme.AllTokens() {
		if c.FormValue(overrideField+string(token)) != "on" {
			continue
		}

		parsed, err := color.ParseHex(c.FormValue(valueField + string(token)))
		if err == nil {
			sent.Overrides[token] = parsed
		}
	}

	return sent
}

// themeRows builds the list's rows.
//
// Parameters:
//   - entries: every theme.
//   - defaults: the site's defaults.
//
// Returns:
//   - []settingsUI.ThemeRow: the rows.
func themeRows(entries []theme.Entry, defaults theme.Choice) []settingsUI.ThemeRow {
	rows := make([]settingsUI.ThemeRow, 0, len(entries))

	for i := range entries {
		entry := &entries[i]

		row := settingsUI.ThemeRow{
			Credit: creditOf(entry), ID: entry.Theme.ID, Name: entry.Theme.Name, Note: "", Kind: "Light",
			Source: sourceLabels[entry.Theme.Source], Fixed: "", Swatches: make([]string, 0, len(swatchTokens)),
			Builtin: entry.Theme.Source == theme.Builtin,
		}

		if entry.Theme.Kind == theme.Dark {
			row.Kind = "Dark"
		}

		switch entry.Theme.ID {
		case defaults.Light:
			row.Note = "Default light"
		case defaults.Dark:
			row.Note = "Default dark"
		default:
		}

		if fixed := len(entry.Resolved.Raised()); fixed > 0 {
			row.Fixed = colorCount(fixed) + " fixed"
		}

		for _, token := range swatchTokens {
			row.Swatches = append(row.Swatches, entry.Resolved.Colors[token].Hex())
		}

		rows = append(rows, row)
	}

	return rows
}
