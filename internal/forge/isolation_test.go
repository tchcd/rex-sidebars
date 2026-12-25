package forge

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tchcd/rex-sidebars/internal/uitest"
)

// glab reads settings from the repository it is started in, and they can send
// the user's login to another server.
func TestGlabDoesNotStartInTheRepository(t *testing.T) {
	isolate(t)
	fake := uitest.FakeProgram(t, "glab", `echo "$PWD|$*" >> "$FAKE_DIR/calls"
case "$1 $2" in
"mr list") echo '[{"iid":42,"state":"opened"}]' ;;
"mr view") echo '{"iid":42,"state":"opened","head_pipeline":{"id":5,"project_id":7}}' ;;
*) echo '[]' ;;
esac
`)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, origin := range []string{"git@gitlab.example.com:team/sub/api.git", "https://code.example.com:8443/team/sub/api.git"} {
		if _, err := Read(ctx, root, origin, "work"); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadNumber(ctx, root, origin, 42); err != nil {
			t.Fatal(err)
		}
	}
	got := calls(t, fake)
	for line := range strings.Lines(got) {
		dir, command, _ := strings.Cut(line, "|")
		if dir != "/" {
			t.Errorf("started in %s: %s", dir, command)
		}
		if strings.HasPrefix(command, "mr ") && !strings.Contains(command, "/team/sub/api ") {
			t.Errorf("the project is not named: %s", command)
		}
	}
	for _, want := range []string{"--repo=https://gitlab.example.com/team/sub/api ", "--repo=https://code.example.com:8443/team/sub/api "} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}
