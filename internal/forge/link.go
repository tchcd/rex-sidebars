package forge

import (
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type Link struct {
	Host    string
	Project string
	Number  int
}

var (
	// A link in text, or in the escape sequence that makes other text one.
	linkPattern = regexp.MustCompile(`https?://[^\s\x00-\x1f\x7f"'<>()\[\]` + "`" + `]+?/(?:pull|merge_requests)/[0-9]+`)
	// After a link that a program broke in two at the end of a line.
	brokenOff = regexp.MustCompile(`^(?:\x1b\[[0-9;:]*[A-Za-z]| )*\r?\n(?:\x1b\[[0-9;:]*[A-Za-z]| )*[0-9]`)
)

func LastLinks(text string, limit int) []Link {
	var links []Link
	found := linkPattern.FindAllStringIndex(text, -1)
	for i := len(found) - 1; i >= 0 && len(links) < limit; i-- {
		if brokenOff.MatchString(text[found[i][1]:]) {
			continue // its number may go on
		}
		link, ok := parseLink(text[found[i][0]:found[i][1]])
		if ok && !slices.Contains(links, link) {
			links = append(links, link)
		}
	}
	slices.Reverse(links)
	return links
}

func parseLink(address string) (Link, bool) {
	u, err := url.Parse(address)
	if err != nil {
		return Link{}, false
	}
	path := strings.Trim(u.Path, "/")
	slash := strings.LastIndex(path, "/")
	if slash < 0 { // what looked like a link was in the query
		return Link{}, false
	}
	number, err := strconv.Atoi(path[slash+1:])
	if err != nil {
		return Link{}, false
	}
	project := path[:slash]
	for _, kind := range []string{"/-/merge_requests", "/merge_requests", "/pull"} {
		if rest, ok := strings.CutSuffix(project, kind); ok {
			return Link{Host: strings.ToLower(u.Host), Project: strings.ToLower(rest), Number: number}, strings.Contains(rest, "/")
		}
	}
	return Link{}, false
}

func (l Link) Of(originURL string) bool {
	_, path := splitAddress(originURL)
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	return l.Number > 0 && l.Host == hostOf(originURL) && strings.EqualFold(l.Project, path)
}
