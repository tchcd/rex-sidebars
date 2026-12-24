package rex

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tchcd/rex-sidebars/internal/uitest"
)

func fake(t *testing.T) (Client, func() []string) {
	t.Helper()
	dir := uitest.FakeProgram(t, "rex", `
printf '%s\n' "$@" > "$FAKE_DIR/args"
case "$2 $3" in
"block list") echo '{"blocks":[{"block_id":"block:1","label":"zsh","window_id":"window:1","placement":"tiled"}]}' ;;
"block call") echo '{"foreground":{"pid":2},"ancestors":[{"pid":1,"cwd":"/work"}]}' ;;
"api call") echo '{"layer_id":"layer:1","block_ids":["block:3"],"revision":7}' ;;
"split -s") echo '{"block_ids":["block:2"]}' ;;
esac
`)
	return Client{Path: filepath.Join(dir, "rex")}, func() []string {
		data, err := os.ReadFile(filepath.Join(dir, "args"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(string(data)), "\n")
	}
}

func TestDirectoryFallsBackToTheShell(t *testing.T) {
	c, _ := fake(t)
	if dir, err := c.Directory(context.Background(), "block:1"); err != nil || dir != "/work" {
		t.Errorf("got %q, %v", dir, err)
	}
}

func TestSplit(t *testing.T) {
	c, args := fake(t)
	id, err := c.Split(context.Background(), SplitOptions{
		Beside: "block:1", Side: "left", Percent: 22, Label: "files", Dir: "/work", Command: []string{"files", "--", "/a b"},
	})
	if err != nil || id != "block:2" {
		t.Errorf("got %q, %v", id, err)
	}
	if got := args(); got[0] != "--autostart=false" || !reflect.DeepEqual(got[len(got)-4:], []string{"--", "files", "--", "/a b"}) {
		t.Errorf("arguments %q", got)
	}
}

func TestFloat(t *testing.T) {
	c, args := fake(t)
	id, err := c.Float(context.Background(), "block:1", "View", "/work", []string{"ed", `a "b".go`})
	if err != nil || id != "block:3" {
		t.Fatalf("got %q, %v", id, err)
	}
	var request struct {
		Window string `json:"window_id"`
		Layout struct {
			Block struct {
				Options struct{ Command []string }
			}
		}
	}
	got := args()
	if err := json.Unmarshal([]byte(got[len(got)-1]), &request); err != nil {
		t.Fatal(err)
	}
	if command := request.Layout.Block.Options.Command; request.Window != "window:1" || !reflect.DeepEqual(command, []string{"ed", `a "b".go`}) {
		t.Errorf("request %+v", request)
	}
	if _, err := c.Float(context.Background(), "block:gone", "View", "/", nil); err == nil {
		t.Error("no error for a pane that is gone")
	}
	if _, err := c.Float(context.Background(), "block:1", "View", "/", []string{"ed", "a\xff"}); err == nil {
		t.Error("no error for a name JSON cannot carry")
	}
}
