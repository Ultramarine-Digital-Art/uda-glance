package glance

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTranslateHTML(t *testing.T) {
	dict := map[string]string{
		"团队应用":           "Team apps",
		"群晖 DS1621+":     "Synology DS1621+",
		"上报":             "reported",
		"Show <b>":       "never used",
		"pageData.theme": "must not change",
	}

	in := `<h2> 团队应用 </h2><a title="团队应用">群晖 DS1621&#43;</a>` +
		`<script>var x = "团队应用"; pageData.theme</script><style>.a{content:"团队应用"}</style>` +
		`<span>上报</span> <span data-x="团队应用">other</span><input checked>`
	out := string(translateHTML([]byte(in), dict))

	for _, want := range []string{
		`<h2> Team apps </h2>`,
		`title="Team apps"`,
		`>Synology DS1621+</a>`,
		`<script>var x = "团队应用"; pageData.theme</script>`,
		`<style>.a{content:"团队应用"}</style>`,
		`<span>reported</span>`,
		`data-x="团队应用"`,
		`<input checked>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
}

const i18nTestConfig = `
i18n:
  default: zh
  languages: [zh, en]
  strings:
    en:
      服务: Services
      团队应用: Team apps
theme:
  follow-system: true
pages:
  - name: 服务
    columns:
      - size: full
        widgets:
          - type: html
            title: 团队应用
            source: <p>团队应用</p>
`

func requestWithCookies(t *testing.T, handler http.HandlerFunc, path, slug string, cookies map[string]string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.SetPathValue("page", slug)
	for k, v := range cookies {
		r.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	w := httptest.NewRecorder()
	handler(w, r)
	return w, w.Body.String()
}

func newI18nTestApp(t *testing.T) *application {
	t.Helper()
	cfg, err := newConfigFromYAML([]byte(i18nTestConfig))
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	app, err := newApplication(cfg)
	if err != nil {
		t.Fatalf("application: %v", err)
	}
	return app
}

func TestLanguageFollowsCookie(t *testing.T) {
	app := newI18nTestApp(t)

	_, body := requestWithCookies(t, app.handlePageRequest, "/", "", nil)
	if !strings.Contains(body, `<html lang="zh-CN"`) || !strings.Contains(body, ">服务<") {
		t.Fatal("default language is not Chinese")
	}
	if !strings.Contains(body, `data-lang="en"`) || !strings.Contains(body, `aria-label="语言"`) {
		t.Fatal("language switch missing or untranslated")
	}

	w, body := requestWithCookies(t, app.handlePageRequest, "/", "", map[string]string{"lang": "en"})
	if !strings.Contains(body, `<html lang="en"`) || !strings.Contains(body, ">Services<") || strings.Contains(body, ">服务<") {
		t.Fatal("page not rendered in English")
	}
	if w.Header().Get("Content-Language") != "en" {
		t.Fatalf("Content-Language %q", w.Header().Get("Content-Language"))
	}

	_, body = requestWithCookies(t, app.handlePageContentRequest, "/api/pages/服务/content/", app.Config.Pages[0].Slug, map[string]string{"lang": "en"})
	if !strings.Contains(body, "Team apps") {
		t.Fatalf("content not rendered in English: %.600s", body)
	}

	_, body = requestWithCookies(t, app.handlePageRequest, "/", "", map[string]string{"lang": "fr"})
	if !strings.Contains(body, `<html lang="zh-CN"`) {
		t.Fatal("unknown language should fall back to the default")
	}
}

func TestThemeFollowsSystemUntilPicked(t *testing.T) {
	app := newI18nTestApp(t)

	_, body := requestWithCookies(t, app.handlePageRequest, "/", "", nil)
	if !strings.Contains(body, "prefers-color-scheme: light") {
		t.Fatal("no system theme script without a theme cookie")
	}

	_, body = requestWithCookies(t, app.handlePageRequest, "/", "", map[string]string{"theme": "default-light"})
	if strings.Contains(body, "prefers-color-scheme") {
		t.Fatal("system theme script present although the viewer picked a theme")
	}
}

func TestI18nConfigValidation(t *testing.T) {
	bad := []string{
		"i18n:\n  default: fr\n  languages: [zh, en]\npages:\n  - name: P\n    columns:\n      - size: full\n        widgets: []\n",
		"i18n:\n  languages: [zh]\n  strings:\n    en: {a: b}\npages:\n  - name: P\n    columns:\n      - size: full\n        widgets: []\n",
	}
	for i, y := range bad {
		cfg, err := newConfigFromYAML([]byte(y))
		if err != nil {
			continue
		}
		if _, err := newApplication(cfg); err == nil {
			t.Errorf("case %d: expected a configuration error", i)
		}
	}
}
