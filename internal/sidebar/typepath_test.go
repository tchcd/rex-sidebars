package sidebar

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/tchcd/rex-sidebars/internal/uitest"
)

func TestTypedPathsAreOneWordForAShell(t *testing.T) {
	env := testEnv(t, "block:agent")
	fake := uitest.FakeProgram(t, "rex", fakeRex)
	env.rex.Path = filepath.Join(fake, "rex")

	for path, want := range map[string]string{
		"/work/shop/app/(group)/[id].tsx": `-- @"app/(group)/[id].tsx" `,
		"/work/shop/a*b":                  `-- @"a*b" `,
		"/work/shop/it's":                 `-- @"it's" `,
		"/work/shop/имя.go":               "-- @имя.go ",
		"/work/shop/a-b_c+d@2x.png":       "-- @a-b_c+d@2x.png ",
	} {
		if msg, ok := env.TypePath(path)().(NoticeMsg); !ok || msg.Error {
			t.Errorf("%s: %+v", path, msg)
		}
		if got := calls(t, fake); !strings.Contains(got, want) {
			t.Errorf("%s: no %q in:\n%s", path, want, got)
		}
	}
	before := calls(t, fake)
	for _, name := range []string{"a!b", "a$[b]", "a$(b)", "a${b}", "a`b", `a"b`, `a\b`, "a;b", "a\u2028b"} {
		if msg, ok := env.TypePath("/work/shop/" + name)().(NoticeMsg); !ok || !msg.Error {
			t.Errorf("%q was typed", name)
		}
	}
	if calls(t, fake) != before {
		t.Error("rex was called for a name that is not safe to type")
	}
}
