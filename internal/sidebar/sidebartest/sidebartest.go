package sidebartest

import (
	"testing"

	"github.com/tchcd/rex-sidebars/internal/sidebar"
)

func Env(t *testing.T, anchor string) sidebar.Env {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("REX_BLOCK", "")
	env, err := sidebar.NewEnv(sidebar.Config{Anchor: anchor, Icons: "plain", Editor: "ed"})
	if err != nil {
		t.Fatal(err)
	}
	return env
}
