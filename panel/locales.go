package panel

import (
	"fmt"
	"regexp"
	"strings"
)

// LocaleDef registers an extra interface language at runtime.
// Core ships en and ru only; host applications may register additional locales via AddLocale.
type LocaleDef struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	// Dir is "ltr" or "rtl". Empty lets the panel infer it from the language.
	Dir      string            `json:"dir,omitempty"`
	Messages map[string]string `json:"messages,omitempty"`
}

// LocaleInfo is one entry of the locale list the UI receives from /api/meta.
type LocaleInfo struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	Dir   string `json:"dir"`
}

// rtlLanguages are the languages written right to left, keyed by primary subtag.
var rtlLanguages = map[string]bool{"he": true, "fa": true, "ur": true, "yi": true, "ps": true, "dv": true}

func localeDir(code, dir string) string {
	if dir == "rtl" || dir == "ltr" {
		return dir
	}
	primary, _, _ := strings.Cut(strings.ToLower(code), "-")
	if rtlLanguages[primary] {
		return "rtl"
	}
	return "ltr"
}

var localeCodeRe = regexp.MustCompile(`^[a-z]{2,3}(?:-[a-zA-Z0-9]{2,8})*$`)

// AddLocale registers an additional interface language and optional message overrides.
func (p *Panel) AddLocale(loc LocaleDef) error {
	loc.Code = strings.ToLower(strings.TrimSpace(loc.Code))
	if !localeCodeRe.MatchString(loc.Code) {
		return fmt.Errorf("invalid locale code %q", loc.Code)
	}
	if strings.TrimSpace(loc.Label) == "" {
		loc.Label = strings.ToUpper(loc.Code)
	}
	loc.Dir = localeDir(loc.Code, strings.ToLower(strings.TrimSpace(loc.Dir)))
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, existing := range p.locales {
		if existing.Code == loc.Code {
			p.locales[i] = loc
			return nil
		}
	}
	p.locales = append(p.locales, loc)
	return nil
}

func (p *Panel) isAllowedLocale(code string) bool {
	if code == "en" || code == "ru" {
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, l := range p.locales {
		if l.Code == code {
			return true
		}
	}
	return false
}

func (p *Panel) localeList() ([]LocaleInfo, map[string]map[string]string) {
	list := []LocaleInfo{
		{Code: "en", Label: "English", Dir: "ltr"},
		{Code: "ru", Label: "Русский", Dir: "ltr"},
	}
	msgs := map[string]map[string]string{}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, l := range p.locales {
		if l.Code != "en" && l.Code != "ru" {
			list = append(list, LocaleInfo{Code: l.Code, Label: l.Label, Dir: localeDir(l.Code, l.Dir)})
		}
		if len(l.Messages) > 0 {
			msgs[l.Code] = l.Messages
		}
	}
	return list, msgs
}
