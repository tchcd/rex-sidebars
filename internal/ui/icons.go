package ui

import (
	"path/filepath"
	"strings"
)

type Icons struct {
	Folder, FolderOpen string
	Closed, Open       string
	File               string
	Branch             string
	ChangeRequest      string
	byName             map[string]string
	byExt              map[string]string
}

func NewIcons(name string) Icons {
	if name == "plain" {
		return Icons{Folder: "", FolderOpen: "", Closed: "▸", Open: "▾", File: "", Branch: "", ChangeRequest: ""}
	}
	return Icons{
		Folder: "\U000f0256", FolderOpen: "\U000f0dcf", Closed: "▸", Open: "▾",
		File: "\U000f0224", Branch: "\ue725", ChangeRequest: "\uf407",
		byName: map[string]string{
			"dockerfile": "\ue7b0", "makefile": "\ue673", "license": "\uf4d1",
			".gitignore": "\ue702", ".gitattributes": "\ue702", ".gitmodules": "\ue702",
			"go.mod": "\ue627", "go.sum": "\ue627", "readme.md": "\uf405",
		},
		byExt: map[string]string{
			".go": "\ue627", ".py": "\ue606", ".js": "\ue60c", ".mjs": "\ue60c", ".jsx": "\ue625",
			".ts": "\ue628", ".tsx": "\ue625", ".rs": "\ue68b", ".rb": "\ue605", ".java": "\ue66d",
			".c": "\ue649", ".h": "\ue649", ".cpp": "\ue646", ".swift": "\ue699", ".lua": "\ue620",
			".php": "\ue608", ".html": "\ue60e", ".css": "\ue614", ".scss": "\ue603", ".vue": "\ue6a0",
			".json": "\ue60b", ".yaml": "\ue6a8", ".yml": "\ue6a8", ".toml": "\ue6b2", ".xml": "\ue619",
			".md": "\ue609", ".txt": "\uf15c", ".sql": "\ue706", ".sh": "\ue691", ".zsh": "\ue691",
			".png": "\uf1c5", ".jpg": "\uf1c5", ".jpeg": "\uf1c5", ".gif": "\uf1c5", ".svg": "\uf1c5",
			".pdf": "\uf1c1", ".zip": "\uf1c6", ".gz": "\uf1c6", ".lock": "\uf023", ".proto": "\ue60b",
		},
	}
}

func (i Icons) For(name string) string {
	name = strings.ToLower(name)
	if icon, ok := i.byName[name]; ok {
		return icon
	}
	if icon, ok := i.byExt[filepath.Ext(name)]; ok {
		return icon
	}
	return i.File
}

func Label(icon, text string) string {
	if icon == "" {
		return text
	}
	return icon + " " + text
}
