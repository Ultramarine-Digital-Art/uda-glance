package glance

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const layoutTestConfig = `
auth:
  proxy:
    groups-header: X-Auth-Request-Groups
    user-header: X-Auth-Request-Email
    trusted-proxies: [127.0.0.1]
    admin-groups: [/core]
layout:
  file: LAYOUT_FILE
pages:
  - name: Services
    slug: services
    columns:
      - size: full
        widgets:
          - type: monitor
            title: Apps
            cache: 1h
            sites:
              - title: A
                url: http://127.0.0.1:1/
              - title: B
                url: http://127.0.0.1:2/
              - title: C
                url: http://127.0.0.1:3/
                show-for-groups: [/development]
      - size: small
        widgets:
          - type: monitor
            title: Entry
            cache: 1h
            sites:
              - title: D
                url: http://127.0.0.1:4/
          - type: html
            title: Note
            source: <p>note-body</p>
`

var configuredColumns = [][]string{{"Apps"}, {"Entry", "Note"}}

func newLayoutTestApp(t *testing.T, file string) *application {
	t.Helper()

	cfg, err := newConfigFromYAML([]byte(strings.Replace(layoutTestConfig, "LAYOUT_FILE", filepath.ToSlash(file), 1)))
	if err != nil {
		t.Fatalf("config: %v", err)
	}

	app, err := newApplication(cfg)
	if err != nil {
		t.Fatalf("application: %v", err)
	}

	return app
}

func layoutOf(app *application, user, groups string) *pageLayout {
	v := &viewer{User: user, Groups: strings.Split(groups, ",")}
	v.admin = strings.Contains(groups, "/core")
	return app.layoutForViewer(&app.Config.Pages[0], v)
}

func saveLayout(t *testing.T, app *application, user, groups, body string, mutate func(*http.Request)) int {
	t.Helper()

	r := httptest.NewRequest(http.MethodPost, "/api/layout/services", strings.NewReader(body))
	r.SetPathValue("page", "services")
	r.RemoteAddr = "127.0.0.1:5000"
	r.Host = "services.example.com"
	r.Header.Set("X-Auth-Request-Groups", groups)
	if user != "" {
		r.Header.Set("X-Auth-Request-Email", user)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Glance-Layout", "1")
	r.Header.Set("Origin", "https://services.example.com")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	if mutate != nil {
		mutate(r)
	}

	w := httptest.NewRecorder()
	app.handleLayoutSaveRequest(w, r)
	return w.Code
}

func contentAs(t *testing.T, app *application, user, groups string) string {
	t.Helper()

	r := httptest.NewRequest(http.MethodGet, "/api/pages/services/content/", nil)
	r.SetPathValue("page", "services")
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("X-Auth-Request-Groups", groups)
	if user != "" {
		r.Header.Set("X-Auth-Request-Email", user)
	}
	w := httptest.NewRecorder()
	app.handlePageContentRequest(w, r)
	body, _ := io.ReadAll(w.Result().Body)
	return string(body)
}

func TestArrangeGroupsSlots(t *testing.T) {
	groups := []string{"0", "1"}
	base := map[string][]string{"0": {"a", "b", "c"}, "1": {"d"}}

	got := arrangeGroups(groups, base, map[string][]string{"0": {"c", layoutGap, "x", "c", layoutGap, layoutGap}, "1": {"a", "d"}})
	want := map[string][]string{"0": {"c", "b"}, "1": {"a", "d"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	if got := arrangeGroups(groups, base, nil); !reflect.DeepEqual(got, base) {
		t.Fatalf("no arrangement: got %v, want base", got)
	}

	// A group the arrangement does not list keeps its slots, minus keys placed elsewhere.
	base = map[string][]string{"0": {"a", layoutGap, "b"}, "1": {"d"}}
	got = arrangeGroups(groups, base, map[string][]string{"1": {"b", "d"}})
	want = map[string][]string{"0": {"a"}, "1": {"b", "d"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unlisted group: got %v, want %v", got, want)
	}
}

func TestLayoutKeysAndBaseline(t *testing.T) {
	app := newLayoutTestApp(t, filepath.Join(t.TempDir(), "layout.json"))
	l := layoutOf(app, "", "")

	if !reflect.DeepEqual(l.Columns, configuredColumns) {
		t.Fatalf("columns: %v", l.Columns)
	}
	if !reflect.DeepEqual(l.Items["Apps"], []string{"Apps / A", "Apps / B", "Apps / C"}) {
		t.Fatalf("items: %v", l.Items)
	}
}

func TestDefaultLayoutAppliesPersistsAndReloads(t *testing.T) {
	file := filepath.Join(t.TempDir(), "layout.json")
	app := newLayoutTestApp(t, file)

	body := `{"scope":"default","columns":[["Note","Apps"],["Entry"]],"items":{"Apps":["Apps / B","~gap","Entry / D","~gap"],"Entry":["Apps / A"]}}`
	if code := saveLayout(t, app, "admin@example.com", "/core", body, nil); code != http.StatusNoContent {
		t.Fatalf("save: got %d", code)
	}

	wantCols := [][]string{{"Note", "Apps"}, {"Entry"}}
	wantItems := map[string][]string{"Apps": {"Apps / B", layoutGap, "Apps / C", "Entry / D"}, "Entry": {"Apps / A"}}
	l := layoutOf(app, "member@example.com", "/qianye")
	if !reflect.DeepEqual(l.Columns, wantCols) || !reflect.DeepEqual(l.Items, wantItems) {
		t.Fatalf("applied: %v %v", l.Columns, l.Items)
	}

	// Another viewer gets the new order and an empty slot, still filtered by group; the shared
	// widgets are back in the configured order after the render.
	content := contentAs(t, app, "member@example.com", "/qianye")
	if strings.Index(content, "note-body") > strings.Index(content, ">B<") {
		t.Fatal("moved card not first in the first column")
	}
	if !strings.Contains(content, `class="monitor-gap"`) || strings.Index(content, ">B<") > strings.Index(content, "monitor-gap") || strings.Index(content, "monitor-gap") > strings.Index(content, ">D<") {
		t.Fatal("empty slot not between B and D")
	}
	if strings.Contains(content, ">C<") {
		t.Fatal("hidden site rendered after a layout change")
	}
	if app.Config.Pages[0].Columns[0].Widgets[0].base().LayoutKey != "Apps" {
		t.Fatal("render left the shared widgets rearranged")
	}

	raw, _ := os.ReadFile(file)
	var saved layoutFile
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatalf("layout file json: %v", err)
	}
	if !reflect.DeepEqual(saved.Pages["services"].Columns, wantCols) {
		t.Fatalf("saved: %v", saved.Pages["services"])
	}

	reloaded := newLayoutTestApp(t, file)
	l = layoutOf(reloaded, "", "")
	if !reflect.DeepEqual(l.Columns, wantCols) || !reflect.DeepEqual(l.Items, wantItems) {
		t.Fatalf("reloaded: %v %v", l.Columns, l.Items)
	}

	if code := saveLayout(t, app, "admin@example.com", "/core", `{"scope":"default","reset":true}`, nil); code != http.StatusNoContent {
		t.Fatalf("reset: got %d", code)
	}
	if l := layoutOf(app, "", ""); !reflect.DeepEqual(l.Columns, configuredColumns) {
		t.Fatalf("after reset: %v", l.Columns)
	}
	raw, _ = os.ReadFile(file)
	if strings.Contains(string(raw), "services") {
		t.Fatalf("reset left the page in the file: %s", raw)
	}
}

func TestPersonalLayoutOnlyForItsOwner(t *testing.T) {
	file := filepath.Join(t.TempDir(), "layout.json")
	app := newLayoutTestApp(t, file)

	body := `{"columns":[["Apps"],["Note","Entry"]],"items":{"Apps":["~gap","Apps / B","Apps / A"]}}`
	if code := saveLayout(t, app, "Member@Example.com", "/qianye", body, nil); code != http.StatusNoContent {
		t.Fatalf("personal save: got %d", code)
	}

	mine := layoutOf(app, "member@example.com", "/qianye")
	if !reflect.DeepEqual(mine.Columns, [][]string{{"Apps"}, {"Note", "Entry"}}) {
		t.Fatalf("own columns: %v", mine.Columns)
	}
	// The hidden item C goes back to its default position, invisible to this viewer.
	if !reflect.DeepEqual(mine.Items["Apps"], []string{layoutGap, "Apps / B", "Apps / C", "Apps / A"}) {
		t.Fatalf("own items: %v", mine.Items["Apps"])
	}
	if other := layoutOf(app, "other@example.com", "/qianye"); !reflect.DeepEqual(other.Columns, configuredColumns) {
		t.Fatalf("another viewer got a personal layout: %v", other.Columns)
	}

	raw, _ := os.ReadFile(file)
	if strings.Contains(strings.ToLower(string(raw)), "member@example.com") {
		t.Fatal("layout file stores the user name in clear")
	}

	// A new default does not override a personal layout; resetting the personal one returns to it.
	if code := saveLayout(t, app, "admin@example.com", "/core", `{"scope":"default","columns":[["Note","Apps"],["Entry"]]}`, nil); code != http.StatusNoContent {
		t.Fatal("default save failed")
	}
	if l := layoutOf(app, "member@example.com", "/qianye"); !reflect.DeepEqual(l.Columns, [][]string{{"Apps"}, {"Note", "Entry"}}) {
		t.Fatalf("personal layout lost after a default change: %v", l.Columns)
	}
	if code := saveLayout(t, app, "member@example.com", "/qianye", `{"reset":true}`, nil); code != http.StatusNoContent {
		t.Fatal("personal reset failed")
	}
	if l := layoutOf(app, "member@example.com", "/qianye"); !reflect.DeepEqual(l.Columns, [][]string{{"Note", "Apps"}, {"Entry"}}) {
		t.Fatalf("after personal reset: %v", l.Columns)
	}
}

func TestLayoutSaveRefusals(t *testing.T) {
	file := filepath.Join(t.TempDir(), "layout.json")
	app := newLayoutTestApp(t, file)
	body := `{"columns":[["Note","Apps"],["Entry"]]}`
	defaultBody := `{"scope":"default","columns":[["Note","Apps"],["Entry"]]}`

	cases := map[string]struct {
		user, groups, body string
		mutate             func(*http.Request)
		want               int
	}{
		"default by non-admin": {"m@example.com", "/development", defaultBody, nil, http.StatusForbidden},
		"no user name":         {"", "/core", body, nil, http.StatusForbidden},
		"untrusted source":     {"a@example.com", "/core", body, func(r *http.Request) { r.RemoteAddr = "192.0.2.1:5000" }, http.StatusForbidden},
		"no custom header":     {"a@example.com", "/core", body, func(r *http.Request) { r.Header.Del("X-Glance-Layout") }, http.StatusForbidden},
		"cross-site":           {"a@example.com", "/core", body, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, http.StatusForbidden},
		"other origin":         {"a@example.com", "/core", body, func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }, http.StatusForbidden},
		"invalid json":         {"a@example.com", "/core", body, func(r *http.Request) { r.Body = http.NoBody }, http.StatusBadRequest},
		"unknown scope":        {"a@example.com", "/core", `{"scope":"all"}`, nil, http.StatusBadRequest},
	}

	for name, c := range cases {
		if code := saveLayout(t, app, c.user, c.groups, c.body, c.mutate); code != c.want {
			t.Errorf("%s: got %d, want %d", name, code, c.want)
		}
	}

	if _, err := os.Stat(file); err == nil {
		t.Fatal("a refused request wrote the layout file")
	}
	if l := layoutOf(app, "", ""); !reflect.DeepEqual(l.Columns, configuredColumns) {
		t.Fatalf("a refused request changed the page: %v", l.Columns)
	}
}

func TestLayoutEditorButtons(t *testing.T) {
	app := newLayoutTestApp(t, filepath.Join(t.TempDir(), "layout.json"))

	page := func(user, groups string) string {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = "127.0.0.1:5000"
		r.Header.Set("X-Auth-Request-Groups", groups)
		if user != "" {
			r.Header.Set("X-Auth-Request-Email", user)
		}
		w := httptest.NewRecorder()
		app.handlePageRequest(w, r)
		body, _ := io.ReadAll(w.Result().Body)
		return string(body)
	}

	const saveDefault = `<button type="button" data-layout-action="save-default"`
	if body := page("a@example.com", "/core"); !strings.Contains(body, saveDefault) || !strings.Contains(body, "js/layout.js") {
		t.Fatal("admin page has no default-layout editor")
	}
	body := page("m@example.com", "/development")
	if !strings.Contains(body, `<button type="button" data-layout-action="save">`) || strings.Contains(body, saveDefault) {
		t.Fatal("member page should offer a personal layout only")
	}
	if body := page("", "/development"); strings.Contains(body, "data-layout-action") {
		t.Fatal("a viewer without a user name is offered the editor")
	}
}

func TestUnknownColumnCountIgnored(t *testing.T) {
	file := filepath.Join(t.TempDir(), "layout.json")
	os.WriteFile(file, []byte(`{"pages":{"services":{"columns":[["Entry"],["Apps"],["Note"]],"items":{"Entry":["Apps / A","Entry / D"]}}}}`), 0o644)

	app := newLayoutTestApp(t, file)
	l := layoutOf(app, "", "")
	if !reflect.DeepEqual(l.Columns, configuredColumns) {
		t.Fatalf("columns from a 3-column layout applied to 2 columns: %v", l.Columns)
	}
	if !reflect.DeepEqual(l.Items["Entry"], []string{"Apps / A", "Entry / D"}) {
		t.Fatalf("items still apply: %v", l.Items)
	}
}
