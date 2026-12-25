package forge

import (
	"slices"
	"testing"
)

func TestLastLinks(t *testing.T) {
	const mr = "https://gitlab.example.com/team/sub/api/-/merge_requests/"
	tests := []struct {
		name, text string
		number     int
		project    string
	}{
		{"none", "see https://example.com/pull and !7", 0, ""},
		{"text", "opened " + mr + "12, later", 12, "team/sub/api"},
		{"last of several", mr + "12 then https://github.com/Octo/Web/pull/7\r\n", 7, "octo/web"},
		{"behind other text", "\x1b]8;id=1;" + mr + "1173\x1b\\!1173\x1b]8;;\x1b\\", 1173, "team/sub/api"},
		{"deeper page", mr + "12/diffs", 12, "team/sub/api"},
		{"broken in two", mr + "5 and " + mr + "11\x1b[m\r\n  73 opened", 5, "team/sub/api"},
		{"end of a line", mr + "11\r\n  Then", 11, "team/sub/api"},
		{"no project", "https://example.com/pull/7", 0, ""},
		{"huge number", mr + "99999999999999999999999", 0, ""},
	}
	for _, tt := range tests {
		var got Link
		if links := LastLinks(tt.text, 1); len(links) > 0 {
			got = links[0]
		}
		if got.Number != tt.number || got.Project != tt.project {
			t.Errorf("%s: got %+v", tt.name, got)
		}
	}
}

func TestSeveralLinks(t *testing.T) {
	const mr = "https://gitlab.example.com/team/api/-/merge_requests/"
	var got []int
	for _, link := range LastLinks(mr+"1 "+mr+"2 "+mr+"3 "+mr+"4 "+mr+"2 ", 3) {
		got = append(got, link.Number)
	}
	if want := []int{3, 4, 2}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestLinkOf(t *testing.T) {
	link := Link{Host: "gitlab.example.com", Project: "team/api", Number: 7}
	for origin, want := range map[string]bool{
		"git@gitlab.example.com:Team/api.git":           true,
		"https://gitlab.example.com/team/api":           true,
		"ssh://git@gitlab.example.com:22/team/api.git/": true,
		"git@gitlab.example.com:team/web.git":           false,
		"git@other.example.com:team/api.git":            false,
		"/srv/team/api.git":                             false,
		"":                                              false,
	} {
		if got := link.Of(origin); got != want {
			t.Errorf("%s: got %v", origin, got)
		}
	}
}

func TestAnyTextIsSafeToSearchForLinks(t *testing.T) {
	for _, text := range []string{
		"https://example.com/5?a/pull/1", "https://example.com/5#a/merge_requests/1", "https://example.com?/pull/1",
		"https://5/pull/1", "https:///pull/1", "https://%/a/pull/1", "https://example.com/pull/99999999999999999999",
	} {
		if links := LastLinks(text, 5); len(links) > 0 {
			t.Errorf("%s: %+v", text, links)
		}
	}
}

func FuzzLastLinks(f *testing.F) {
	f.Add("https://example.com/team/api/pull/1")
	f.Add("https://example.com/5?a/-/merge_requests/1\r\n2")
	f.Fuzz(func(_ *testing.T, text string) { LastLinks(text, 5) })
}
