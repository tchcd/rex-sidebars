package main

import (
	"os"

	"github.com/tchcd/rex-sidebars/internal/filesidebar"
	"github.com/tchcd/rex-sidebars/internal/sidebar"
)

func main() {
	os.Exit(sidebar.Main(sidebar.Program{
		Name: sidebar.FilesSidebar, Other: sidebar.RepoSidebar, Title: "Files Sidebar", Key: "cmd+[KeyE]",
		New: filesidebar.New,
	}))
}
