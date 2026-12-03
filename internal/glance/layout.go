package glance

// UDA: drag-and-drop layout.
//
// Cards (top-level widgets) move between the columns of a page. Monitor items sit in slots, like
// apps on a phone's home screen: an item can be put in any slot of its card or of another monitor
// card, empty slots stay empty, and dropping on an item swaps the two.
//
// Two levels: an admin viewer (auth.proxy admin-groups) saves the page's default arrangement for
// everyone; any signed-in viewer (auth.proxy user-header) can save a personal arrangement on top of
// it, or go back to the default. The config keeps its own order, which is the fallback for anything
// an arrangement does not mention (a card or item added to the config later appears at its
// configured position). Arrangements are stored in layout.file (JSON); personal ones under a hash
// of the viewer's user name.
//
// Cards are identified by title and items by "<card key> / <item title>", with "#2", "#3"... added
// to repeats, so a saved arrangement survives restarts and config edits that keep titles. An empty
// slot is the key layoutGap.
//
// The shared widget structs are never reordered for good: a request renders with its arrangement
// applied for the time of the render (under page.mu), then the configured order is put back.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

type layoutConfig struct {
	File string `yaml:"file"`
}

const layoutGap = "~gap"

// pageLayout is one page's arrangement: the card keys of each column, and the item keys (or
// layoutGap) of each monitor card, by card key.
type pageLayout struct {
	Columns [][]string          `json:"columns"`
	Items   map[string][]string `json:"items,omitempty"`
}

type layoutFile struct {
	Pages map[string]*pageLayout            `json:"pages"`
	Users map[string]map[string]*pageLayout `json:"users,omitempty"`
}

const (
	layoutMaxRequestBytes = 256 << 10
	layoutMaxKeys         = 2000
	layoutMaxKeyLength    = 512
	layoutMaxUsers        = 1000
)

var layoutFileMu sync.Mutex

// layoutEnabled reports whether layout editing is configured at all.
func (a *application) layoutEnabled() bool {
	return a.Config.Layout.File != "" && a.Config.Auth.Proxy.enabled()
}

// canEditLayout: the viewer may save a personal arrangement.
func (a *application) canEditLayout(v *viewer) bool {
	return a.layoutEnabled() && v != nil && v.User != ""
}

// canEditDefaultLayout: the viewer may save the arrangement everyone gets by default.
func (a *application) canEditDefaultLayout(v *viewer) bool {
	return a.layoutEnabled() && v != nil && v.admin
}

func layoutUserKey(user string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(user))))
	return hex.EncodeToString(sum[:16])
}

func uniqueKey(seen map[string]int, key string) string {
	seen[key]++
	if n := seen[key]; n > 1 {
		return key + "#" + strconv.Itoa(n)
	}
	return key
}

// initLayoutKeys gives the page's column widgets and their monitor sites stable keys and records
// the configured arrangement as the baseline and the current default.
func (p *page) initLayoutKeys() {
	baseline := &pageLayout{Columns: make([][]string, len(p.Columns)), Items: map[string][]string{}}
	widgetSeen := map[string]int{}

	for c := range p.Columns {
		baseline.Columns[c] = []string{}
		for _, w := range p.Columns[c].Widgets {
			b := w.base()
			name := strings.TrimSpace(b.Title)
			if name == "" {
				name = w.GetType()
			}
			b.LayoutKey = uniqueKey(widgetSeen, name)
			baseline.Columns[c] = append(baseline.Columns[c], b.LayoutKey)

			if m, ok := w.(*monitorWidget); ok {
				siteSeen := map[string]int{}
				keys := make([]string, 0, len(m.Sites))
				for i := range m.Sites {
					m.Sites[i].LayoutKey = uniqueKey(siteSeen, b.LayoutKey+" / "+strings.TrimSpace(m.Sites[i].Title))
					keys = append(keys, m.Sites[i].LayoutKey)
				}
				baseline.Items[b.LayoutKey] = keys
			}
		}
	}

	p.layoutBaseline = baseline
	p.layoutDefault = baseline
}

// arrangeGroups places every real key of base exactly once.
//   - A group listed in desired takes its keys and empty slots from there (unknown and repeated
//     keys are dropped).
//   - A group not listed in desired keeps base, empty slots included, minus keys desired put
//     elsewhere.
//   - Keys nobody placed go back to their base group at their base position (or the end).
//
// Trailing empty slots are dropped.
func arrangeGroups(groups []string, base, desired map[string][]string) map[string][]string {
	known := map[string]bool{}
	for _, g := range groups {
		for _, k := range base[g] {
			if k != layoutGap {
				known[k] = true
			}
		}
	}

	used := map[string]bool{}
	out := make(map[string][]string, len(groups))

	for _, g := range groups {
		list, ok := desired[g]
		if !ok {
			continue
		}
		kept := []string{}
		for _, k := range list {
			if k == layoutGap {
				kept = append(kept, k)
			} else if known[k] && !used[k] {
				used[k] = true
				kept = append(kept, k)
			}
		}
		out[g] = kept
	}

	for _, g := range groups {
		if _, ok := desired[g]; ok {
			continue
		}
		kept := []string{}
		for _, k := range base[g] {
			if k == layoutGap {
				kept = append(kept, k)
			} else if !used[k] {
				used[k] = true
				kept = append(kept, k)
			}
		}
		out[g] = kept
	}

	for _, g := range groups {
		for i, k := range base[g] {
			if k == layoutGap || used[k] {
				continue
			}
			used[k] = true
			out[g] = slices.Insert(out[g], min(i, len(out[g])), k)
		}
	}

	for _, g := range groups {
		list := out[g]
		for len(list) > 0 && list[len(list)-1] == layoutGap {
			list = list[:len(list)-1]
		}
		out[g] = list
	}

	return out
}

func columnGroups(n int) []string {
	groups := make([]string, n)
	for i := range groups {
		groups[i] = strconv.Itoa(i)
	}
	return groups
}

// arrange returns the full arrangement of l over base (l may be nil). Card keys stay cards and
// item keys stay items; a column arrangement for a different number of columns is ignored.
func arrange(base, l *pageLayout) *pageLayout {
	n := len(base.Columns)
	groups := columnGroups(n)
	baseCols, wantCols := map[string][]string{}, map[string][]string{}
	for i, g := range groups {
		baseCols[g] = base.Columns[i]
		if l != nil && len(l.Columns) == n {
			wantCols[g] = slices.DeleteFunc(slices.Clone(l.Columns[i]), func(k string) bool { return k == layoutGap })
		}
	}
	cols := arrangeGroups(groups, baseCols, wantCols)

	out := &pageLayout{Columns: make([][]string, n), Items: map[string][]string{}}
	monitorKeys := []string{}
	for i, g := range groups {
		out.Columns[i] = cols[g]
		for _, k := range cols[g] {
			if _, ok := base.Items[k]; ok {
				monitorKeys = append(monitorKeys, k)
			}
		}
	}

	var wantItems map[string][]string
	if l != nil {
		wantItems = l.Items
	}
	out.Items = arrangeGroups(monitorKeys, base.Items, wantItems)

	return out
}

// renderWithLayout runs render with the page arranged as l, then restores the configured
// arrangement. Must be called with page.mu held.
func (p *page) renderWithLayout(l *pageLayout, render func()) {
	if l == nil || p.layoutBaseline == nil {
		render()
		return
	}

	type savedMonitor struct {
		widget     *monitorWidget
		sites      []monitorSite
		hasFailing bool
	}

	savedColumns := make([]widgets, len(p.Columns))
	widgetByKey := map[string]widget{}
	savedMonitors := []savedMonitor{}
	siteByKey := map[string]monitorSite{}

	for c := range p.Columns {
		savedColumns[c] = p.Columns[c].Widgets
		for _, w := range p.Columns[c].Widgets {
			widgetByKey[w.base().LayoutKey] = w
			if m, ok := w.(*monitorWidget); ok {
				savedMonitors = append(savedMonitors, savedMonitor{m, m.Sites, m.HasFailing})
				for _, s := range m.Sites {
					siteByKey[s.LayoutKey] = s
				}
			}
		}
	}

	defer func() {
		for c := range p.Columns {
			p.Columns[c].Widgets = savedColumns[c]
		}
		for _, s := range savedMonitors {
			s.widget.Sites, s.widget.HasFailing = s.sites, s.hasFailing
		}
	}()

	for c := range p.Columns {
		ws := make(widgets, 0, len(l.Columns[c]))
		for _, k := range l.Columns[c] {
			if w, ok := widgetByKey[k]; ok {
				ws = append(ws, w)
			}
		}
		p.Columns[c].Widgets = ws
	}

	for _, s := range savedMonitors {
		m := s.widget
		slots := make([]monitorSite, 0, len(l.Items[m.LayoutKey]))
		m.HasFailing = false
		for _, k := range l.Items[m.LayoutKey] {
			if k == layoutGap {
				slots = append(slots, monitorSite{LayoutKey: layoutGap, Gap: true})
				continue
			}
			site := siteByKey[k]
			slots = append(slots, site)
			if site.failing {
				m.HasFailing = true
			}
		}
		m.Sites = slots
	}

	render()
}

func readLayoutFile(path string) (*layoutFile, error) {
	f := &layoutFile{Pages: map[string]*pageLayout{}, Users: map[string]map[string]*pageLayout{}}

	contents, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}

	if err := json.Unmarshal(contents, f); err != nil {
		return &layoutFile{Pages: map[string]*pageLayout{}, Users: map[string]map[string]*pageLayout{}}, err
	}
	if f.Pages == nil {
		f.Pages = map[string]*pageLayout{}
	}
	if f.Users == nil {
		f.Users = map[string]map[string]*pageLayout{}
	}

	return f, nil
}

// writeLayoutFile replaces the file atomically (temporary file in the same directory, then rename).
func writeLayoutFile(path string, f *layoutFile) error {
	contents, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".layout-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(append(contents, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	return os.Rename(tmp.Name(), path)
}

// initLayouts runs while the application is built: keys and baselines for every page, then the
// saved default arrangements and the personal ones. A missing or unreadable layout file leaves the
// configured arrangement.
func (a *application) initLayouts() {
	for p := range a.Config.Pages {
		a.Config.Pages[p].initLayoutKeys()
	}

	a.personalLayouts = map[string]map[string]*pageLayout{}

	if a.Config.Layout.File == "" {
		return
	}

	f, err := readLayoutFile(a.Config.Layout.File)
	if err != nil {
		log.Printf("Layout file %s ignored: %v", a.Config.Layout.File, err)
		return
	}

	for p := range a.Config.Pages {
		page := &a.Config.Pages[p]
		if l, ok := f.Pages[page.Slug]; ok {
			page.layoutDefault = arrange(page.layoutBaseline, l)
		}
	}

	a.personalLayouts = f.Users
}

// layoutForViewer returns the arrangement a viewer gets on a page. Must be called with page.mu
// held.
func (a *application) layoutForViewer(p *page, v *viewer) *pageLayout {
	if p.layoutDefault == nil {
		return nil
	}

	if a.canEditLayout(v) {
		a.personalLayoutsMu.Lock()
		personal := a.personalLayouts[layoutUserKey(v.User)][p.Slug]
		a.personalLayoutsMu.Unlock()
		if personal != nil {
			return arrange(p.layoutDefault, personal)
		}
	}

	return p.layoutDefault
}

func (a *application) hasPersonalLayout(p *page, v *viewer) bool {
	if !a.canEditLayout(v) {
		return false
	}
	a.personalLayoutsMu.Lock()
	defer a.personalLayoutsMu.Unlock()
	return a.personalLayouts[layoutUserKey(v.User)][p.Slug] != nil
}

type layoutRequest struct {
	Scope   string              `json:"scope"` // "personal" (default) or "default"
	Columns [][]string          `json:"columns"`
	Items   map[string][]string `json:"items"`
	Reset   bool                `json:"reset"`
}

func (r *layoutRequest) validate() error {
	count := 0
	check := func(keys []string) error {
		for _, k := range keys {
			count++
			if len(k) > layoutMaxKeyLength {
				return fmt.Errorf("key too long")
			}
		}
		if count > layoutMaxKeys {
			return fmt.Errorf("too many keys")
		}
		return nil
	}

	if r.Scope != "" && r.Scope != "personal" && r.Scope != "default" {
		return fmt.Errorf("unknown scope")
	}
	if len(r.Columns) > 3 {
		return fmt.Errorf("too many columns")
	}
	for _, c := range r.Columns {
		if err := check(c); err != nil {
			return err
		}
	}
	for w, keys := range r.Items {
		if err := check(append([]string{w}, keys...)); err != nil {
			return err
		}
	}

	return nil
}

// sameOrigin refuses cross-site requests: browsers send Sec-Fetch-Site and Origin with fetch().
// The required custom header also makes any cross-origin request need a CORS preflight, which
// this server never grants.
func sameOrigin(r *http.Request) bool {
	if r.Header.Get("X-Glance-Layout") != "1" {
		return false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		host := strings.TrimPrefix(strings.TrimPrefix(origin, "https://"), "http://")
		if host != r.Host {
			return false
		}
	}
	return true
}

func (a *application) handleLayoutSaveRequest(w http.ResponseWriter, r *http.Request) {
	viewer, handled := a.handleUntrustedRequest(w, r)
	if handled {
		return
	}

	if !a.canEditLayout(viewer) || !sameOrigin(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	page, exists := a.pageForViewer(r.PathValue("page"), viewer)
	if !exists {
		a.handleNotFound(w, r)
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, layoutMaxRequestBytes))
	if err != nil {
		http.Error(w, "Request too large", http.StatusRequestEntityTooLarge)
		return
	}

	var req layoutRequest
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "Invalid layout", http.StatusBadRequest)
		return
	}
	if err := req.validate(); err != nil {
		http.Error(w, "Invalid layout: "+err.Error(), http.StatusBadRequest)
		return
	}

	isDefault := req.Scope == "default"
	if isDefault && !a.canEditDefaultLayout(viewer) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	var l *pageLayout
	if !req.Reset {
		l = &pageLayout{Columns: req.Columns, Items: req.Items}
	}

	layoutFileMu.Lock()
	defer layoutFileMu.Unlock()

	f, err := readLayoutFile(a.Config.Layout.File)
	if err != nil {
		log.Printf("Layout file %s unreadable, it will be replaced: %v", a.Config.Layout.File, err)
	}

	page.mu.Lock()
	defer page.mu.Unlock()

	userKey := layoutUserKey(viewer.User)
	newDefault := page.layoutDefault

	if isDefault {
		// Saving or resetting the default also drops the admin's own personal arrangement of the
		// page, so the admin sees what everyone sees.
		if l == nil {
			newDefault = page.layoutBaseline
			delete(f.Pages, page.Slug)
		} else {
			newDefault = arrange(page.layoutBaseline, l)
			f.Pages[page.Slug] = newDefault
		}
		if f.Users[userKey] != nil {
			delete(f.Users[userKey], page.Slug)
		}
	} else {
		if l == nil {
			if f.Users[userKey] != nil {
				delete(f.Users[userKey], page.Slug)
			}
		} else {
			if f.Users[userKey] == nil {
				if len(f.Users) >= layoutMaxUsers {
					http.Error(w, "Too many personal layouts", http.StatusInsufficientStorage)
					return
				}
				f.Users[userKey] = map[string]*pageLayout{}
			}
			// Keep only known keys and slots, as arranged over the current default.
			f.Users[userKey][page.Slug] = arrange(page.layoutDefault, l)
		}
	}
	if f.Users[userKey] != nil && len(f.Users[userKey]) == 0 {
		delete(f.Users, userKey)
	}

	if err := writeLayoutFile(a.Config.Layout.File, f); err != nil {
		log.Printf("Saving layout: %v", err)
		http.Error(w, "Could not save the layout", http.StatusInternalServerError)
		return
	}

	page.layoutDefault = newDefault
	a.personalLayoutsMu.Lock()
	a.personalLayouts = f.Users
	a.personalLayoutsMu.Unlock()

	scope, action := "personal", "saved"
	if isDefault {
		scope = "default"
	}
	if req.Reset {
		action = "reset"
	}
	log.Printf("Layout of page %q: %s %s by %s", page.Slug, scope, action, viewer.User)
	w.WriteHeader(http.StatusNoContent)
}
