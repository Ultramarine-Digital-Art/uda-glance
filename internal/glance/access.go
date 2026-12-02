package glance

// UDA: identity from a trusted reverse proxy and per-group visibility.
//
// When auth.proxy is configured, Glance trusts the groups (and optionally the user) that an
// authenticating reverse proxy such as oauth2-proxy puts into request headers. Pages, widgets,
// monitor sites and bookmark links can then carry show-for-groups; anything a viewer's groups do
// not match is left out on the server, so it never reaches the browser.

import (
	"fmt"
	"html/template"
	"net"
	"net/http"
	"slices"
	"strings"
)

type proxyAuthConfig struct {
	GroupsHeader    string   `yaml:"groups-header"`
	GroupsSeparator string   `yaml:"groups-separator"`
	UserHeader      string   `yaml:"user-header"`
	TrustedProxies  []string `yaml:"trusted-proxies"`
	AdminGroups     []string `yaml:"admin-groups"`

	trustedNets []*net.IPNet `yaml:"-"`
}

func (c *proxyAuthConfig) enabled() bool {
	return c.GroupsHeader != ""
}

func (c *proxyAuthConfig) init() error {
	if !c.enabled() {
		if len(c.TrustedProxies) > 0 || c.UserHeader != "" || len(c.AdminGroups) > 0 {
			return fmt.Errorf("auth.proxy needs groups-header")
		}
		return nil
	}

	if len(c.TrustedProxies) == 0 {
		return fmt.Errorf("auth.proxy needs at least one trusted-proxies entry")
	}

	if c.GroupsSeparator == "" {
		c.GroupsSeparator = ","
	}

	for _, entry := range c.TrustedProxies {
		if !strings.Contains(entry, "/") {
			if strings.Contains(entry, ":") {
				entry += "/128"
			} else {
				entry += "/32"
			}
		}

		_, ipNet, err := net.ParseCIDR(entry)
		if err != nil {
			return fmt.Errorf("auth.proxy trusted-proxies: %v", err)
		}
		c.trustedNets = append(c.trustedNets, ipNet)
	}

	return nil
}

func (c *proxyAuthConfig) isTrusted(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}

	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}

	for _, ipNet := range c.trustedNets {
		if ipNet.Contains(ip) {
			return true
		}
	}

	return false
}

// viewer is who a request renders for. A nil viewer sees everything: auth.proxy is not configured.
type viewer struct {
	User   string
	Groups []string
	admin  bool
}

func (v *viewer) canSee(groups []string) bool {
	if v == nil || v.admin || len(groups) == 0 {
		return true
	}

	for _, g := range groups {
		if slices.Contains(v.Groups, g) {
			return true
		}
	}

	return false
}

// viewerForRequest returns the viewer and true, or false when the request did not come through a
// trusted proxy.
func (a *application) viewerForRequest(r *http.Request) (*viewer, bool) {
	c := &a.Config.Auth.Proxy
	if !c.enabled() {
		return nil, true
	}

	if !c.isTrusted(r.RemoteAddr) {
		return nil, false
	}

	v := &viewer{}
	if c.UserHeader != "" {
		v.User = strings.TrimSpace(r.Header.Get(c.UserHeader))
	}

	for _, value := range r.Header.Values(c.GroupsHeader) {
		for _, g := range strings.Split(value, c.GroupsSeparator) {
			if g = strings.TrimSpace(g); g != "" && !slices.Contains(v.Groups, g) {
				v.Groups = append(v.Groups, g)
			}
		}
	}

	for _, g := range c.AdminGroups {
		if slices.Contains(v.Groups, g) {
			v.admin = true
			break
		}
	}

	return v, true
}

// handleUntrustedRequest writes 403 and returns true when auth.proxy is on and the request did
// not come through a trusted proxy.
func (a *application) handleUntrustedRequest(w http.ResponseWriter, r *http.Request) (*viewer, bool) {
	v, ok := a.viewerForRequest(r)
	if !ok {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte("Forbidden"))
		return nil, true
	}

	return v, false
}

func (a *application) pagesForViewer(v *viewer) []*page {
	pages := make([]*page, 0, len(a.Config.Pages))
	for i := range a.Config.Pages {
		if v.canSee(a.Config.Pages[i].ShowForGroups) {
			pages = append(pages, &a.Config.Pages[i])
		}
	}

	return pages
}

// pageForViewer resolves a slug for a viewer: the empty slug is the first page the viewer can see.
func (a *application) pageForViewer(slug string, v *viewer) (*page, bool) {
	if slug == "" {
		pages := a.pagesForViewer(v)
		if len(pages) == 0 {
			return nil, false
		}
		return pages[0], true
	}

	page, exists := a.slugToPage[slug]
	if !exists || !v.canSee(page.ShowForGroups) {
		return nil, false
	}

	return page, true
}

// viewerAwareWidget is implemented by widgets whose own items carry show-for-groups.
type viewerAwareWidget interface {
	renderForViewer(v *viewer) template.HTML
}

func renderWidgetForViewer(w widget, v *viewer) (template.HTML, bool) {
	if !v.canSee(w.getShowForGroups()) {
		return "", false
	}

	if aware, ok := w.(viewerAwareWidget); ok && v != nil && !v.admin {
		return aware.renderForViewer(v), true
	}

	return w.Render(), true
}

type renderedColumn struct {
	Size    string
	Widgets []template.HTML
}

type renderedPage struct {
	HeadWidgets []template.HTML
	Columns     []renderedColumn
}

// renderPageForViewer must be called with page.mu held.
func renderPageForViewer(p *page, v *viewer) renderedPage {
	var out renderedPage

	for _, w := range p.HeadWidgets {
		if html, ok := renderWidgetForViewer(w, v); ok {
			out.HeadWidgets = append(out.HeadWidgets, html)
		}
	}

	for c := range p.Columns {
		column := renderedColumn{Size: p.Columns[c].Size}
		for _, w := range p.Columns[c].Widgets {
			if html, ok := renderWidgetForViewer(w, v); ok {
				column.Widgets = append(column.Widgets, html)
			}
		}
		out.Columns = append(out.Columns, column)
	}

	return out
}

// filterForViewer keeps the items a viewer can see.
func filterForViewer[T any](items []T, v *viewer, groupsOf func(*T) []string) []T {
	kept := make([]T, 0, len(items))
	for i := range items {
		if v.canSee(groupsOf(&items[i])) {
			kept = append(kept, items[i])
		}
	}

	return kept
}

// Monitor: hide sites. Rendering runs under the page lock, so swapping the slice is safe.
func (widget *monitorWidget) renderForViewer(v *viewer) template.HTML {
	all, hasFailing := widget.Sites, widget.HasFailing
	widget.Sites = filterForViewer(all, v, func(s *monitorSite) []string { return s.ShowForGroups })

	widget.HasFailing = false
	for i := range widget.Sites {
		if widget.Sites[i].failing {
			widget.HasFailing = true
		}
	}

	html := widget.Render()
	widget.Sites, widget.HasFailing = all, hasFailing

	return html
}

// Bookmarks: hide links, and groups left without links.
func (widget *bookmarksWidget) renderForViewer(v *viewer) template.HTML {
	all := widget.Groups
	kept := make([]bookmarkGroup, 0, len(all))
	for _, group := range all {
		group.Links = filterForViewer(group.Links, v, func(l *bookmarkLink) []string { return l.ShowForGroups })
		if len(group.Links) > 0 {
			kept = append(kept, group)
		}
	}

	widget.Groups = kept
	html := widget.renderTemplate(widget, bookmarksWidgetTemplate)
	widget.Groups = all

	return html
}

// Containers: hide child widgets and render the visible ones for the same viewer.
func (widget *containerWidgetBase) withChildrenForViewer(v *viewer, render func() template.HTML) template.HTML {
	all := widget.Widgets
	kept := make(widgets, 0, len(all))
	for _, child := range all {
		if v.canSee(child.getShowForGroups()) {
			if aware, ok := child.(viewerAwareWidget); ok {
				kept = append(kept, &prerenderedWidget{widget: child, html: aware.renderForViewer(v)})
			} else {
				kept = append(kept, child)
			}
		}
	}

	widget.Widgets = kept
	html := render()
	widget.Widgets = all

	return html
}

func (widget *groupWidget) renderForViewer(v *viewer) template.HTML {
	return widget.withChildrenForViewer(v, widget.Render)
}

func (widget *splitColumnWidget) renderForViewer(v *viewer) template.HTML {
	return widget.withChildrenForViewer(v, widget.Render)
}

// prerenderedWidget stands in for a child widget whose HTML was already rendered for a viewer.
type prerenderedWidget struct {
	widget
	html template.HTML
}

func (w *prerenderedWidget) Render() template.HTML {
	return w.html
}
