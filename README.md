# Rex Sidebars

A file tree and a git sidebar for [Rex](https://www.superlogical.com/rex), the terminal by Superlogical. Claude Code, Codex or another agent writes code in the middle, and you see what it is doing without leaving the terminal.

![Files on the left, your terminal in the middle, the branch and its changes on the right](assets/demo.gif)

- **rexplore**, on the left: a file explorer that marks what changed in git, with file search, a viewer and diffs.
- **rexrepo**, on the right: a git panel with the branch, its GitHub pull request or GitLab merge request with checks, the changed files and the commits.

These are two separate Rex plugins, and you can install just one of them. They only show things: they never edit files, commit, push or fetch.

This is an unofficial project, not made by the authors of Rex.

## Install

You need macOS or Linux, Rex 1.0.1 or later, and git. With Homebrew:

```sh
brew tap tchcd/rex-sidebars https://github.com/tchcd/rex-sidebars
brew trust tchcd/rex-sidebars
brew install --cask rexplore rexrepo
rexplore setup
rexrepo setup
```

Press **Cmd+B** in Rex, and both sidebars open.

`setup` adds one line to the end of Rex's `init.lua` and changes nothing else there. It prints the line and where the file is, so you can choose other keys. After an update, run it again.

<details>
<summary>Install with Go</summary>

```sh
go install github.com/tchcd/rex-sidebars/cmd/rexplore@latest
go install github.com/tchcd/rex-sidebars/cmd/rexrepo@latest
"$(go env GOPATH)/bin/rexplore" setup
"$(go env GOPATH)/bin/rexrepo" setup
```

</details>

### See pull and merge requests

rexrepo gets them from the official GitHub and GitLab programs, so log in to the one you use. Without a login, everything else still works.

| GitHub | GitLab |
| --- | --- |
| `brew install gh` | `brew install glab` |
| `gh auth login` | `glab auth login` |

Answer the questions and choose to log in with the browser. For a company's own GitLab, run `glab auth login` inside a repository from it: glab offers the right address. If the browser way does not work there, choose the token and paste an access token from your GitLab settings.

Something does not work? Run `rexplore doctor` or `rexrepo doctor`.

## Use

**Cmd+B** shows and hides both sidebars, **Cmd+E** only the files and **Shift+Cmd+E** only the repository.

Click a sidebar to use the keys below. Plain text does nothing there, so you cannot break anything by typing in the wrong place.

| Key | Files (rexplore) | Repository (rexrepo) |
| --- | --- | --- |
| ↑ ↓ | move | move |
| ← → | close or open a folder | switch between the agent's requests |
| Enter | view the file | view the changes or the commit |
| Tab | | uncommitted changes or the whole branch |
| Ctrl+F | find a file | |
| Ctrl+D | view the changes in the file | |
| Ctrl+E | open in your editor | open in your editor |
| Ctrl+A | put the file's path into the terminal | put the file's path into the terminal |
| Ctrl+G | show this repository on the right | |
| Ctrl+S | | choose a repository |
| Ctrl+B | | choose a branch to look at |
| Ctrl+O | | open the request in the browser |
| Ctrl+R | refresh | refresh |
| Ctrl+/ | help | help |

Esc closes an opened file and takes you back to the sidebar.

Good to know:

- When the agent prints a link to an open pull or merge request, rexrepo switches to it. If there are several, they appear in the top line.
- Choosing a branch only shows it. Nothing is checked out.
- A dot next to a file means it changed in the last five minutes.
- "Behind" is as of your last `git fetch`.
- If Rex makes all panes the same width when you open one more, turn off **Autobalance splits** in its settings.

## Options

Put these inside `setup{ }`:

| Option | What it does |
| --- | --- |
| `key` | shows and hides the sidebar |
| `both` | shows and hides both sidebars (rexplore only) |
| `icons` | set it to `"plain"` if you see boxes instead of icons |
| `editor` | the editor for Ctrl+E; by default `$VISUAL`, `$EDITOR` or `vi` |
| `bin` | the path to the program, if you moved it |

## Is it safe?

- No telemetry. Only `gh` and `glab` go online, and the sidebars never see your login.
- To notice links to requests, rexrepo reads the end of the text in your terminal. It does not send it anywhere.
- Filters and diff programs that a repository sets in its own git config are not run, so it is fine to look at a repository you do not trust.
- The builds are not signed by Apple, so the Homebrew install removes the macOS quarantine mark. If you do not want that, install with Go.

## Uninstall

Remove the two lines from `init.lua`, delete `rexplore.lua` and `rexrepo.lua` next to it, and uninstall the programs.

## Development

`make test` runs the tests, `make lint` the linter. Issues and pull requests are welcome.

## License

[MIT](LICENSE)
