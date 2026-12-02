package glance

import (
	"encoding/json"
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

func arrangement(p *page) ([][]string, map[string][]string) {
	l := p.currentLayout()
	return l.Columns, l.Items
}

func saveLayout(t *testing.T, app *application, groups, body string, mutate func(*http.Request)) int {
	t.Helper()

	r := httptest.NewRequest(http.MethodPost, "/api/layout/services", strings.NewReader(body))
	r.SetPathValue("page", "services")
	r.RemoteAddr = "127.0.0.1:5000"
	r.Host = "services.example.com"
	r.Header.Set("X-Auth-Request-Groups", groups)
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

func TestArrangeGroupsKeepsEveryKeyOnce(t *testing.T) {
	groups := []string{"0", "1"}
	baseline := map[string][]string{"0": {"a", "b", "c"}, "1": {"d"}}

	got := arrangeGroups(groups, baseline, map[string][]string{"0": {"c", "x", "c"}, "1": {"a", "d"}})
	want := map[string][]string{"0": {"c", "b"}, "1": {"a", "d"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	if got := arrangeGroups(groups, baseline, nil); !reflect.DeepEqual(got, baseline) {
		t.Fatalf("no arrangement: got %v, want baseline", got)
	}
}

func TestLayoutKeysAndBaseline(t *testing.T) {
	app := newLayoutTestApp(t, filepath.Join(t.TempDir(), "layout.json"))
	cols, items := arrangement(&app.Config.Pages[0])

	if !reflect.DeepEqual(cols, [][]string{{"Apps"}, {"Entry", "Note"}}) {
		t.Fatalf("columns: %v", cols)
	}
	if !reflect.DeepEqual(items["Apps"], []string{"Apps / A", "Apps / B", "Apps / C"}) {
		t.Fatalf("items: %v", items)
	}
}

func TestLayoutSaveAppliesPersistsAndReloads(t *testing.T) {
	file := filepath.Join(t.TempDir(), "layout.json")
	app := newLayoutTestApp(t, file)

	body := `{"columns":[["Note","Apps"],["Entry"]],"items":{"Apps":["Apps / B","Entry / D"],"Entry":["Apps / A"]}}`
	if code := saveLayout(t, app, "/core", body, nil); code != http.StatusNoContent {
		t.Fatalf("save: got %d", code)
	}

	wantCols := [][]string{{"Note", "Apps"}, {"Entry"}}
	wantItems := map[string][]string{"Apps": {"Apps / B", "Entry / D", "Apps / C"}, "Entry": {"Apps / A"}}
	cols, items := arrangement(&app.Config.Pages[0])
	if !reflect.DeepEqual(cols, wantCols) || !reflect.DeepEqual(items, wantItems) {
		t.Fatalf("applied: %v %v", cols, items)
	}

	// A non-admin viewer sees the new order, still filtered by group.
	_, content := requestAs(t, app.handlePageContentRequest, "/api/pages/services/content/", "services", "127.0.0.1:5000", "/qianye")
	if strings.Index(content, "note-body") > strings.Index(content, ">B<") {
		t.Fatal("moved widget not first in the first column")
	}
	if strings.Contains(content, ">C<") {
		t.Fatal("hidden site rendered after a layout change")
	}

	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("layout file: %v", err)
	}
	var saved layoutFile
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatalf("layout file json: %v", err)
	}
	if !reflect.DeepEqual(saved.Pages["services"].Columns, wantCols) {
		t.Fatalf("saved: %v", saved.Pages["services"])
	}

	// A restart (or config reload) applies the saved arrangement.
	reloaded := newLayoutTestApp(t, file)
	cols, items = arrangement(&reloaded.Config.Pages[0])
	if !reflect.DeepEqual(cols, wantCols) || !reflect.DeepEqual(items, wantItems) {
		t.Fatalf("reloaded: %v %v", cols, items)
	}

	// Reset returns to the configured arrangement and removes the page from the file.
	if code := saveLayout(t, app, "/core", `{"reset":true}`, nil); code != http.StatusNoContent {
		t.Fatalf("reset: got %d", code)
	}
	cols, _ = arrangement(&app.Config.Pages[0])
	if !reflect.DeepEqual(cols, [][]string{{"Apps"}, {"Entry", "Note"}}) {
		t.Fatalf("after reset: %v", cols)
	}
	raw, _ = os.ReadFile(file)
	if strings.Contains(string(raw), "services") {
		t.Fatalf("reset left the page in the file: %s", raw)
	}
}

func TestLayoutSaveRefusals(t *testing.T) {
	file := filepath.Join(t.TempDir(), "layout.json")
	app := newLayoutTestApp(t, file)
	body := `{"columns":[["Note","Apps"],["Entry"]]}`

	cases := map[string]struct {
		groups string
		mutate func(*http.Request)
		want   int
	}{
		"not admin":        {"/development", nil, http.StatusForbidden},
		"untrusted source": {"/core", func(r *http.Request) { r.RemoteAddr = "192.0.2.1:5000" }, http.StatusForbidden},
		"no custom header": {"/core", func(r *http.Request) { r.Header.Del("X-Glance-Layout") }, http.StatusForbidden},
		"cross-site":       {"/core", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, http.StatusForbidden},
		"other origin":     {"/core", func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }, http.StatusForbidden},
		"invalid json":     {"/core", func(r *http.Request) { r.Body = http.NoBody }, http.StatusBadRequest},
	}

	for name, c := range cases {
		if code := saveLayout(t, app, c.groups, body, c.mutate); code != c.want {
			t.Errorf("%s: got %d, want %d", name, code, c.want)
		}
	}

	if _, err := os.Stat(file); err == nil {
		t.Fatal("a refused request wrote the layout file")
	}
	cols, _ := arrangement(&app.Config.Pages[0])
	if !reflect.DeepEqual(cols, [][]string{{"Apps"}, {"Entry", "Note"}}) {
		t.Fatalf("a refused request changed the page: %v", cols)
	}
}

func TestLayoutEditorOnlyForAdmins(t *testing.T) {
	app := newLayoutTestApp(t, filepath.Join(t.TempDir(), "layout.json"))

	_, body := requestAs(t, app.handlePageRequest, "/", "", "127.0.0.1:5000", "/core")
	if !strings.Contains(body, `data-layout-action="edit"`) || !strings.Contains(body, "js/layout.js") {
		t.Fatal("admin page has no layout editor")
	}

	_, body = requestAs(t, app.handlePageRequest, "/", "", "127.0.0.1:5000", "/development")
	if strings.Contains(body, "data-layout-action") || strings.Contains(body, "js/layout.js") {
		t.Fatal("non-admin page offers the layout editor")
	}
}

func TestUnknownColumnCountIgnored(t *testing.T) {
	file := filepath.Join(t.TempDir(), "layout.json")
	os.WriteFile(file, []byte(`{"pages":{"services":{"columns":[["Entry"],["Apps"],["Note"]],"items":{"Entry":["Apps / A","Entry / D"]}}}}`), 0o644)

	app := newLayoutTestApp(t, file)
	cols, items := arrangement(&app.Config.Pages[0])
	if !reflect.DeepEqual(cols, [][]string{{"Apps"}, {"Entry", "Note"}}) {
		t.Fatalf("columns from a 3-column layout applied to 2 columns: %v", cols)
	}
	if !reflect.DeepEqual(items["Entry"], []string{"Apps / A", "Entry / D"}) {
		t.Fatalf("items still apply: %v", items)
	}
}
