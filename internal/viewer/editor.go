package viewer

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"

	tea "charm.land/bubbletea/v2"
)

type editedMsg struct{ err error }

func editorCommand(editor []string, path string, line int) []string {
	takesLine := []string{"vi", "vim", "nvim", "view", "nano", "emacs", "emacsclient", "micro", "kak"}
	command := slices.Clone(editor)
	if line > 0 && slices.Contains(takesLine, filepath.Base(editor[0])) {
		command = append(command, "+"+strconv.Itoa(line))
	}
	return append(command, path)
}

func edit(command []string, dir string) tea.Cmd {
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir = dir
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return editedMsg{err} })
}
