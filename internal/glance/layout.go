package glance

// UDA: drag-and-drop layout. An admin viewer (auth.proxy admin-groups) can move the widgets of a
// page between its columns and reorder them, and reorder the sites of monitor widgets or move them
// to another monitor widget on the same page. The arrangement is saved to layout.file (JSON) and
// applies to every viewer; the config keeps its own order, which is the default and the fallback
// for anything the saved arrangement does not mention (a widget or site added to the config later
// appears at its configured position).
//
// Widgets are identified by title and sites by "<widget key> / <site title>", with "#2", "#3"...
// added to repeats, so a saved arrangement survives restarts and config edits that keep titles.

import (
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

// pageLayout is one page's arrangement: the widget keys of each column, and the site keys of
// each monitor widget (by widget key).
type pageLayout struct {
	Columns [][]string          `json:"columns"`
	Items   map[string][]string `json:"items,omitempty"`
}

type layoutFile struct {
	Pages map[string]*pageLayout `json:"pages"`
}

const (
	layoutMaxRequestBytes = 256 << 10
	layoutMaxKeys         = 2000
	layoutMaxKeyLength    = 512
)

var layoutFileMu sync.Mutex

// layoutEnabled reports whether layout editing is configured at all.
func (a *application) layoutEnabled() bool {
	return a.Config.Layout.File != "" && a.Config.Auth.Proxy.enabled() && len(a.Config.Auth.Proxy.AdminGroups) > 0
}

func (a *application) canEditLayout(v *viewer) bool {
	return a.layoutEnabled() && v != nil && v.admin
}

func uniqueKey(seen map[string]int, key string) string {
	seen[key]++
	if n := seen[key]; n > 1 {
		return key + "#" + strconv.Itoa(n)
	}
	return key
}

// initLayoutKeys gives the page's column widgets and their monitor sites stable keys and records
// the configured arrangement as the baseline.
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
}

// arrangeGroups places every baseline key exactly once. Keys listed in desired keep the group and
// order given there (unknown and repeated keys are dropped); the rest go back to their baseline
// group at their baseline position, or the end of the group when it is shorter.
func arrangeGroups(groups []string, baseline, desired map[string][]string) map[string][]string {
	known := map[string]bool{}
	for _, g := range groups {
		for _, k := range baseline[g] {
			known[k] = true
		}
	}

	used := map[string]bool{}
	out := make(map[string][]string, len(groups))
	for _, g := range groups {
		list := []string{}
		for _, k := range desired[g] {
			if known[k] && !used[k] {
				used[k] = true
				list = append(list, k)
			}
		}
		out[g] = list
	}

	for _, g := range groups {
		for i, k := range baseline[g] {
			if used[k] {
				continue
			}
			used[k] = true
			list := out[g]
			at := min(i, len(list))
			out[g] = slices.Insert(list, at, k)
		}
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

// applyLayout rearranges the page to l (nil means the configured arrangement). It must be called
// with page.mu held, or before the page serves requests.
func (p *page) applyLayout(l *pageLayout) {
	base := p.layoutBaseline
	if base == nil {
		return
	}

	// Widgets across columns. A saved arrangement for a different number of columns is ignored.
	groups := columnGroups(len(p.Columns))
	baseCols, wantCols := map[string][]string{}, map[string][]string{}
	for i, g := range groups {
		baseCols[g] = base.Columns[i]
		if l != nil && len(l.Columns) == len(p.Columns) {
			wantCols[g] = l.Columns[i]
		}
	}

	widgetByKey := map[string]widget{}
	for c := range p.Columns {
		for _, w := range p.Columns[c].Widgets {
			widgetByKey[w.base().LayoutKey] = w
		}
	}

	arranged := arrangeGroups(groups, baseCols, wantCols)
	for i, g := range groups {
		ws := make(widgets, 0, len(arranged[g]))
		for _, k := range arranged[g] {
			ws = append(ws, widgetByKey[k])
		}
		p.Columns[i].Widgets = ws
	}

	// Sites across monitor widgets, in page order.
	monitors := map[string]*monitorWidget{}
	monitorKeys := []string{}
	siteByKey := map[string]monitorSite{}
	for c := range p.Columns {
		for _, w := range p.Columns[c].Widgets {
			if m, ok := w.(*monitorWidget); ok {
				key := m.LayoutKey
				monitors[key] = m
				monitorKeys = append(monitorKeys, key)
				for _, s := range m.Sites {
					siteByKey[s.LayoutKey] = s
				}
			}
		}
	}

	var wantItems map[string][]string
	if l != nil {
		wantItems = l.Items
	}

	arrangedSites := arrangeGroups(monitorKeys, base.Items, wantItems)
	for _, key := range monitorKeys {
		m := monitors[key]
		sites := make([]monitorSite, 0, len(arrangedSites[key]))
		m.HasFailing = false
		for _, k := range arrangedSites[key] {
			s := siteByKey[k]
			sites = append(sites, s)
			if s.failing {
				m.HasFailing = true
			}
		}
		m.Sites = sites
	}
}

func readLayoutFile(path string) (*layoutFile, error) {
	f := &layoutFile{Pages: map[string]*pageLayout{}}

	contents, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}

	if err := json.Unmarshal(contents, f); err != nil {
		return &layoutFile{Pages: map[string]*pageLayout{}}, err
	}
	if f.Pages == nil {
		f.Pages = map[string]*pageLayout{}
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
// saved arrangement. A missing or unreadable layout file leaves the configured arrangement.
func (a *application) initLayouts() {
	for p := range a.Config.Pages {
		a.Config.Pages[p].initLayoutKeys()
	}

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
			page.applyLayout(l)
		}
	}
}

type layoutRequest struct {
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

	// Store what was applied, so the file only holds known keys; undo it if the file cannot be written.
	previous := page.currentLayout()
	page.applyLayout(l)
	if l == nil {
		delete(f.Pages, page.Slug)
	} else {
		f.Pages[page.Slug] = page.currentLayout()
	}

	if err := writeLayoutFile(a.Config.Layout.File, f); err != nil {
		page.applyLayout(previous)
		log.Printf("Saving layout: %v", err)
		http.Error(w, "Could not save the layout", http.StatusInternalServerError)
		return
	}

	action := "saved"
	if req.Reset {
		action = "reset"
	}
	log.Printf("Layout of page %q %s by %s", page.Slug, action, viewer.User)
	w.WriteHeader(http.StatusNoContent)
}

// currentLayout returns the page's arrangement. Must be called with page.mu held.
func (p *page) currentLayout() *pageLayout {
	l := &pageLayout{Columns: make([][]string, len(p.Columns)), Items: map[string][]string{}}
	for c := range p.Columns {
		l.Columns[c] = []string{}
		for _, w := range p.Columns[c].Widgets {
			l.Columns[c] = append(l.Columns[c], w.base().LayoutKey)
			if m, ok := w.(*monitorWidget); ok {
				keys := make([]string, 0, len(m.Sites))
				for _, s := range m.Sites {
					keys = append(keys, s.LayoutKey)
				}
				l.Items[m.LayoutKey] = keys
			}
		}
	}
	return l
}
