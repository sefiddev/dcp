package oa

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"unicode/utf8"
)

// CheckAskAnswer checks an ask tool's answer@1 (§9.3, 2026-12-20) before an agent shows it: known fields only, text
// not blank and bounded, links https with a host and no user part, link ids unique, messages notices only. An agent
// drops an answer that fails; it never repairs one.
func CheckAskAnswer(raw []byte) error {
	var a struct {
		Plain    *string `json:"plain"`
		Status   string  `json:"status"`
		Markdown *string `json:"markdown"`
		Links    []struct {
			Title string `json:"title"`
			URL   string `json:"url"`
			ID    string `json:"id"`
			Type  string `json:"type"`
		} `json:"links"`
		Messages []struct {
			Type         string `json:"type"`
			Text         string `json:"text"`
			Presentation string `json:"presentation"`
			Code         string `json:"code"`
			Severity     string `json:"severity"`
			Path         string `json:"path"`
			URL          string `json:"url"`
		} `json:"messages"`
	}
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.DisallowUnknownFields()
	if err := d.Decode(&a); err != nil {
		return errors.New("answer: " + err.Error())
	}
	text := func(s string, max int) bool {
		return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= max
	}
	if a.Plain == nil || !text(*a.Plain, 4000) {
		return errors.New("answer: plain is blank or too long")
	}
	if a.Markdown != nil && !text(*a.Markdown, 16000) {
		return errors.New("answer: markdown is blank or too long")
	}
	switch a.Status {
	case "", "answered", "unknown", "not_performed", "needs_signin":
	default:
		return errors.New("answer: unknown status")
	}
	if len(a.Links) > 20 || len(a.Messages) > 5 {
		return errors.New("answer: too many links or messages")
	}
	ids := map[string]bool{}
	for _, l := range a.Links {
		u, err := url.Parse(l.URL)
		if !text(l.Title, 200) || err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" || u.User != nil || len(l.URL) > 2048 || strings.ContainsAny(l.URL, " \t\r\n") {
			return errors.New("answer: a link is not usable")
		}
		if l.ID != "" {
			if ids[l.ID] {
				return errors.New("answer: a link id is repeated")
			}
			ids[l.ID] = true
		}
	}
	for _, m := range a.Messages {
		if m.Presentation != "" && m.Presentation != "notice" || strings.TrimSpace(m.Text) == "" {
			return errors.New("answer: a message is not a notice")
		}
	}
	return nil
}
