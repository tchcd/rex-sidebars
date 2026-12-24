package main

import (
	"os"

	"github.com/tchcd/rex-sidebars/internal/reposidebar"
	"github.com/tchcd/rex-sidebars/internal/sidebar"
)

func main() {
	os.Exit(sidebar.Main(sidebar.Program{
		Name: sidebar.RepoSidebar, Other: sidebar.FilesSidebar, Title: "Repo Sidebar", Key: "shift+cmd+e",
		Tools: []sidebar.Tool{
			{Name: "gh", For: "GitHub pull requests", Check: []string{"auth", "status"}, Fix: "Run: gh auth login"},
			{Name: "glab", For: "GitLab merge requests", Check: []string{"auth", "status"}, Fix: "Run: glab auth login"},
		},
		New: reposidebar.New,
	}))
}
