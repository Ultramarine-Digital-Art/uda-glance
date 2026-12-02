package glance

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const accessTestConfig = `
auth:
  proxy:
    groups-header: X-Auth-Request-Groups
    user-header: X-Auth-Request-Email
    trusted-proxies: [127.0.0.1]
    admin-groups: [/core]
pages:
  - name: Everyone
    columns:
      - size: full
        widgets:
          - type: monitor
            title: Apps
            cache: 1h
            sites:
              - title: Open Site
                url: http://127.0.0.1:1/
              - title: Dev Site
                url: http://127.0.0.1:2/
                show-for-groups: [/development]
          - type: bookmarks
            groups:
              - title: Links
                links:
                  - title: Public Link
                    url: https://example.com/public
                  - title: Qianye Link
                    url: https://example.com/qianye
                    show-for-groups: [/qianye]
              - title: Hidden Group
                links:
                  - title: Only Dev
                    url: https://example.com/dev
                    show-for-groups: [/development]
          - type: html
            title: Dev Widget
            source: <p>dev-widget-body</p>
            show-for-groups: [/development]
          - type: group
            widgets:
              - type: html
                title: Group Child Open
                source: <p>group-child-open</p>
              - type: html
                title: Group Child Dev
                source: <p>group-child-dev</p>
                show-for-groups: [/development]
  - name: Dev Page
    show-for-groups: [/development]
    columns:
      - size: full
        widgets:
          - type: html
            source: <p>dev-page-body</p>
`

func newAccessTestApp(t *testing.T) *application {
	t.Helper()

	cfg, err := newConfigFromYAML([]byte(accessTestConfig))
	if err != nil {
		t.Fatalf("config: %v", err)
	}

	app, err := newApplication(cfg)
	if err != nil {
		t.Fatalf("application: %v", err)
	}

	return app
}

func requestAs(t *testing.T, handler http.HandlerFunc, path, slug, remote, groups string) (int, string) {
	t.Helper()

	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.SetPathValue("page", slug)
	r.RemoteAddr = remote
	if groups != "" {
		r.Header.Set("X-Auth-Request-Groups", groups)
	}

	w := httptest.NewRecorder()
	handler(w, r)
	body, _ := io.ReadAll(w.Result().Body)

	return w.Code, string(body)
}

func TestProxyAuthRejectsUntrustedSource(t *testing.T) {
	app := newAccessTestApp(t)

	code, _ := requestAs(t, app.handlePageRequest, "/", "", "192.0.2.10:5000", "/core")
	if code != http.StatusForbidden {
		t.Fatalf("page from untrusted source: got %d, want 403", code)
	}

	code, _ = requestAs(t, app.handlePageContentRequest, "/api/pages/everyone/content/", "everyone", "192.0.2.10:5000", "/core")
	if code != http.StatusForbidden {
		t.Fatalf("content from untrusted source: got %d, want 403", code)
	}
}

func TestNavigationAndPagesFollowGroups(t *testing.T) {
	app := newAccessTestApp(t)

	_, body := requestAs(t, app.handlePageRequest, "/", "", "127.0.0.1:5000", "/qianye")
	if strings.Contains(body, "Dev Page") {
		t.Fatal("navigation shows a page the viewer's groups cannot see")
	}

	code, _ := requestAs(t, app.handlePageRequest, "/dev-page", "dev-page", "127.0.0.1:5000", "/qianye")
	if code != http.StatusNotFound {
		t.Fatalf("hidden page: got %d, want 404", code)
	}

	code, _ = requestAs(t, app.handlePageContentRequest, "/api/pages/dev-page/content/", "dev-page", "127.0.0.1:5000", "/qianye")
	if code != http.StatusNotFound {
		t.Fatalf("hidden page content: got %d, want 404", code)
	}

	_, body = requestAs(t, app.handlePageRequest, "/", "", "127.0.0.1:5000", "/qianye,/development")
	if !strings.Contains(body, "Dev Page") {
		t.Fatal("navigation hides a page the viewer's groups can see")
	}
}

func TestContentFollowsGroups(t *testing.T) {
	app := newAccessTestApp(t)

	cases := []struct {
		name   string
		groups string
		want   []string
		absent []string
	}{
		{
			name:   "no groups",
			want:   []string{"Open Site", "Public Link", "group-child-open"},
			absent: []string{"Dev Site", "Qianye Link", "Hidden Group", "Only Dev", "dev-widget-body", "group-child-dev"},
		},
		{
			name:   "qianye",
			groups: "/qianye",
			want:   []string{"Open Site", "Public Link", "Qianye Link"},
			absent: []string{"Dev Site", "Hidden Group", "dev-widget-body", "group-child-dev"},
		},
		{
			name:   "development",
			groups: "/development",
			want:   []string{"Open Site", "Dev Site", "Hidden Group", "Only Dev", "dev-widget-body", "group-child-dev"},
			absent: []string{"Qianye Link"},
		},
		{
			name:   "admin",
			groups: "/core",
			want:   []string{"Dev Site", "Qianye Link", "Only Dev", "dev-widget-body", "group-child-dev"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, body := requestAs(t, app.handlePageContentRequest, "/api/pages/everyone/content/", "everyone", "127.0.0.1:5000", tc.groups)
			if code != http.StatusOK {
				t.Fatalf("got %d", code)
			}
			for _, s := range tc.want {
				if !strings.Contains(body, s) {
					t.Errorf("missing %q", s)
				}
			}
			for _, s := range tc.absent {
				if strings.Contains(body, s) {
					t.Errorf("leaked %q", s)
				}
			}
		})
	}

	// Filtering for one viewer must not change what the next viewer gets.
	_, body := requestAs(t, app.handlePageContentRequest, "/api/pages/everyone/content/", "everyone", "127.0.0.1:5000", "/core")
	if !strings.Contains(body, "Dev Site") || !strings.Contains(body, "Qianye Link") {
		t.Fatal("an earlier filtered render changed the widget for later viewers")
	}
}

func TestProxyAuthConfigValidation(t *testing.T) {
	bad := []string{
		"auth:\n  proxy:\n    groups-header: X-G\npages:\n  - name: P\n    columns:\n      - size: full\n        widgets: []\n",
		"auth:\n  proxy:\n    trusted-proxies: [127.0.0.1]\npages:\n  - name: P\n    columns:\n      - size: full\n        widgets: []\n",
		"auth:\n  proxy:\n    groups-header: X-G\n    trusted-proxies: [not-an-ip]\npages:\n  - name: P\n    columns:\n      - size: full\n        widgets: []\n",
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
