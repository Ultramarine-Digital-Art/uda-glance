package glance

// UDA: interface language switch and a theme that follows the system's light or dark setting.
//
// Language: the page is rendered on the server in the language of the "lang" cookie (or the
// configured default), so there is no flash of the other language. Text is translated after
// rendering: every text node and the title, alt, aria-label and placeholder attributes whose
// whole (trimmed) text is a key of the dictionary for the request's language is replaced. Config
// strings are written once, in any language, and translated through i18n.strings; Glance's own
// interface words are English and come with a built-in Chinese dictionary.
//
// Theme: when theme.follow-system is set and the viewer has not picked a theme, a small script
// in the head switches to the built-in preset of the other scheme before the body is painted,
// if the system prefers that scheme.

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

type i18nConfig struct {
	Default   string                       `yaml:"default"`
	Languages []string                     `yaml:"languages"`
	Labels    map[string]string            `yaml:"labels"`
	HTMLLang  map[string]string            `yaml:"html-lang"`
	Strings   map[string]map[string]string `yaml:"strings"`
}

var builtinLanguageLabels = map[string]string{"zh": "中", "en": "EN"}
var builtinHTMLLang = map[string]string{"zh": "zh-CN", "en": "en"}

// Glance's own interface words (English in the templates).
var builtinStrings = map[string]map[string]string{
	"zh": {
		"OK":                   "正常",
		"Not Found":            "未找到",
		"Forbidden":            "禁止访问",
		"Unauthorized":         "未授权",
		"Server Error":         "服务器错误",
		"Client Error":         "客户端错误",
		"Timed Out":            "超时",
		"ERROR":                "错误",
		"All sites are online": "全部在线",
		"Logout":               "退出登录",
		"Language":             "语言",
		// UDA layout editor (layout.go)
		"Edit layout":                               "调整排版",
		"Save for me":                               "保存（仅自己）",
		"Save as the default for everyone":          "保存为全员默认",
		"Use the default layout":                    "恢复默认排版",
		"Reset the default for everyone":            "重置全员默认",
		"Cancel":                                    "取消",
		"Drag cards and items to arrange this page": "拖动卡片和条目调整本页排版",
		"Drag a card by its handle. Drop an item on an empty slot to move it there, or on another item to swap them.": "拖动卡片顶部的把手移动卡片；把条目拖到空位就放在那里，拖到另一个条目上则互换位置。",
		"Could not save the layout":                                         "排版保存失败",
		"Drop your own layout and use the default?":                         "放弃自己的排版，恢复默认排版？",
		"Reset the default layout for everyone to the order in the config?": "把全员默认排版重置为配置文件里的顺序？",
		"Save this layout as the default for everyone?":                     "把当前排版保存为全员默认？",
	},
}

// Enabled reports whether the page offers a language switch.
func (c *i18nConfig) Enabled() bool {
	return len(c.Languages) > 1
}

func (c *i18nConfig) init() error {
	if len(c.Languages) == 0 {
		if c.Default != "" || len(c.Strings) > 0 {
			return fmt.Errorf("i18n needs languages")
		}
		return nil
	}

	if c.Default == "" {
		c.Default = c.Languages[0]
	}
	if !slices.Contains(c.Languages, c.Default) {
		return fmt.Errorf("i18n default %q is not in languages", c.Default)
	}

	if c.Labels == nil {
		c.Labels = map[string]string{}
	}
	if c.HTMLLang == nil {
		c.HTMLLang = map[string]string{}
	}
	if c.Strings == nil {
		c.Strings = map[string]map[string]string{}
	}

	for _, lang := range c.Languages {
		if c.Labels[lang] == "" {
			if label, ok := builtinLanguageLabels[lang]; ok {
				c.Labels[lang] = label
			} else {
				c.Labels[lang] = strings.ToUpper(lang)
			}
		}
		if c.HTMLLang[lang] == "" {
			if tag, ok := builtinHTMLLang[lang]; ok {
				c.HTMLLang[lang] = tag
			} else {
				c.HTMLLang[lang] = lang
			}
		}

		dict := c.Strings[lang]
		if dict == nil {
			dict = map[string]string{}
			c.Strings[lang] = dict
		}
		for k, v := range builtinStrings[lang] {
			if _, set := dict[k]; !set {
				dict[k] = v
			}
		}
	}

	for lang := range c.Strings {
		if !slices.Contains(c.Languages, lang) {
			return fmt.Errorf("i18n strings for %q, which is not in languages", lang)
		}
	}

	return nil
}

// languageForRequest returns the language a request renders in, or "" when the switch is off.
func (a *application) languageForRequest(r *http.Request) string {
	c := &a.Config.I18n
	if !c.Enabled() {
		return ""
	}

	if cookie, err := r.Cookie("lang"); err == nil && slices.Contains(c.Languages, cookie.Value) {
		return cookie.Value
	}

	return c.Default
}

// writeTranslated writes a rendered page or page content in the request's language.
func (a *application) writeTranslated(w http.ResponseWriter, lang string, body []byte) {
	if lang != "" {
		body = translateHTML(body, a.Config.I18n.Strings[lang])
		w.Header().Set("Content-Language", a.Config.I18n.HTMLLang[lang])
		w.Header().Add("Vary", "Cookie")
	}

	w.Write(body)
}

var translatableAttributes = map[string]bool{"title": true, "alt": true, "aria-label": true, "placeholder": true}
var innerWhitespacePattern = regexp.MustCompile(`\s+`)

func lookupTranslation(dict map[string]string, text string) (string, bool) {
	if t, ok := dict[text]; ok {
		return t, true
	}

	collapsed := innerWhitespacePattern.ReplaceAllString(text, " ")
	if collapsed != text {
		if t, ok := dict[collapsed]; ok {
			return t, true
		}
	}

	return "", false
}

func translateTextNode(raw []byte, dict map[string]string) []byte {
	text := html.UnescapeString(string(raw))
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return raw
	}

	translated, ok := lookupTranslation(dict, trimmed)
	if !ok {
		return raw
	}

	lead := text[:strings.Index(text, trimmed)]
	trail := text[len(lead)+len(trimmed):]

	return []byte(lead + html.EscapeString(translated) + trail)
}

// translateHTML replaces dictionary keys in text nodes and translatable attributes. Script and
// style contents are left alone. On a tokenizer error the input is returned unchanged.
func translateHTML(src []byte, dict map[string]string) []byte {
	if len(dict) == 0 {
		return src
	}

	z := html.NewTokenizer(bytes.NewReader(src))
	var out bytes.Buffer
	out.Grow(len(src) + len(src)/8)
	inRawText := false

	for {
		tt := z.Next()

		switch tt {
		case html.ErrorToken:
			if z.Err() == io.EOF {
				return out.Bytes()
			}
			return src

		case html.TextToken:
			if inRawText {
				out.Write(z.Raw())
			} else {
				out.Write(translateTextNode(z.Raw(), dict))
			}

		case html.StartTagToken, html.SelfClosingTagToken:
			raw := append([]byte(nil), z.Raw()...)
			name, hasAttr := z.TagName()
			tagName := string(name)
			inRawText = tt == html.StartTagToken && (tagName == "script" || tagName == "style")

			if !hasAttr {
				out.Write(raw)
				continue
			}

			changed := false
			attrs := make([]html.Attribute, 0, 4)
			for {
				k, v, more := z.TagAttr()
				attr := html.Attribute{Key: string(k), Val: string(v)}
				if translatableAttributes[attr.Key] {
					if t, ok := lookupTranslation(dict, strings.TrimSpace(attr.Val)); ok {
						attr.Val = t
						changed = true
					}
				}
				attrs = append(attrs, attr)
				if !more {
					break
				}
			}

			if !changed {
				out.Write(raw)
				continue
			}

			token := html.Token{Type: tt, Data: tagName, Attr: attrs}
			out.WriteString(token.String())

		case html.EndTagToken:
			inRawText = false
			out.Write(z.Raw())

		default:
			out.Write(z.Raw())
		}
	}
}

// systemTheme is the preset a page switches to, before it is painted, when the system prefers
// the other scheme and the viewer has not picked a theme.
type systemTheme struct {
	Key         string
	Scheme      string
	CSS         string
	PreviewHTML string
}

func (a *application) systemThemeForRequest(r *http.Request) *systemTheme {
	t := &a.Config.Theme
	if !t.FollowSystem || t.DisablePicker {
		return nil
	}

	if cookie, err := r.Cookie("theme"); err == nil && cookie.Value != "" {
		return nil
	}

	key, scheme := "default-light", "light"
	if t.Light {
		key, scheme = "default-dark", "dark"
	}

	preset, ok := t.Presets.Get(key)
	if !ok {
		return nil
	}

	return &systemTheme{
		Key:         key,
		Scheme:      scheme,
		CSS:         string(preset.CSS),
		PreviewHTML: string(preset.PreviewHTML),
	}
}
