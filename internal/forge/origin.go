package forge

import (
	"net/url"
	"strings"
)

func hostOf(address string) string {
	host, _ := splitAddress(address)
	switch host {
	case "ssh.github.com": // for ssh over the https port
		return "github.com"
	case "altssh.gitlab.com":
		return "gitlab.com"
	}
	return host
}

func projectURL(address string) string {
	_, path := splitAddress(address)
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	return (&url.URL{Scheme: "https", Host: hostOf(address), Path: "/" + path}).String()
}

func ownerOf(address string) string {
	_, path := splitAddress(address)
	owner, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	return owner
}

func splitAddress(address string) (host, path string) {
	if strings.Contains(address, "://") {
		u, err := url.Parse(address)
		if err != nil || u.Scheme == "file" {
			return "", ""
		}
		if u.Scheme == "http" || u.Scheme == "https" {
			return strings.ToLower(u.Host), u.Path
		}
		return strings.ToLower(u.Hostname()), u.Path
	}
	// Git takes an address for a path when a slash comes before the colon.
	host, path, ok := strings.Cut(address, ":")
	if !ok || strings.Contains(host, "/") {
		return "", ""
	}
	return strings.ToLower(host[strings.LastIndex(host, "@")+1:]), path
}
