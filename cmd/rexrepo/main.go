package main

import (
	"os"

	"github.com/tchcd/rex-sidebars/internal/reposidebar"
	"github.com/tchcd/rex-sidebars/internal/sidebar"
)

func main() {
	os.Exit(sidebar.Main(sidebar.Program{
		Name: sidebar.RepoSidebar, Other: sidebar.FilesSidebar, Title: "Repo Sidebar", Key: "shift+cmd+[KeyE]",
		Tools: []sidebar.Tool{
			{Name: "gh", For: "GitHub pull requests", Install: "brew install gh", Check: []string{"auth", "status"}, Login: "gh auth login"},
			{Name: "glab", For: "GitLab merge requests", Install: "brew install glab", Check: []string{"auth", "status"}, Login: "glab auth login"},
		},
		New: reposidebar.New,
	}))
}
