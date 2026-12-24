package sidebar

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/tchcd/rex-sidebars/internal/uitest"
)

// A Rex with "Autobalance splits" on: a while after a pane opened or closed,
// all are equally wide.
const balancingRex = `
echo "$@" >> "$FAKE_DIR/calls"
shift
cd "$FAKE_DIR"
case "$1 $2 $5" in
"block list "*)
	printf '{"blocks":[{"block_id":"block:agent","label":"shell","window_id":"window:1"}'
	[ -f left ] && printf ',{"block_id":"block:left","label":"rexplore","window_id":"window:1"}'
	[ -f right ] && printf ',{"block_id":"block:right","label":"rexrepo","window_id":"window:1"}'
	echo ']}' ;;
"block call "*) case "$*" in *size) echo "{\"columns\":$COLUMNS_NOW}" ;; *) echo '{"foreground":{"cwd":"/work"}}' ;; esac ;;
"block close "*) rm "${5#block:}"; echo 3 > soon ;;
"split "*)
	case "$*" in *"--split left"*) side=left ;; *) side=right ;; esac
	echo 0.5 > $side; echo 3 > soon
	echo "{\"block_ids\":[\"block:$side\"]}" ;;
"api call session.view")
	if [ -f soon ]; then
		n=$(cat soon)
		if [ "$n" -gt 0 ]; then echo $((n-1)) > soon; else
			rm soon
			[ -f right ] && { [ -f left ] && echo 0.6666667 > right || echo 0.5 > right; }
			[ -f left ] && echo 0.5 > left
		fi
	fi
	l=0; r=1; [ -f left ] && l=$(cat left); [ -f right ] && r=$(cat right)
	awk -v l=$l -v r=$r 'BEGIN {
		agent = sprintf("{\"rect\":[%f,0,%f,1],\"block_id\":\"block:agent\"}", l*r, (1-l)*r)
		if (l > 0) agent = sprintf("{\"rect\":[0,0,%f,1],\"split\":{\"direction\":\"horizontal\",\"before\":{\"rect\":[0,0,%f,1],\"block_id\":\"block:left\"},\"after\":%s}}", r, l*r, agent)
		if (r < 1) agent = sprintf("{\"rect\":[0,0,1,1],\"split\":{\"direction\":\"horizontal\",\"before\":%s,\"after\":{\"rect\":[%f,0,%f,1],\"block_id\":\"block:right\"}}}", agent, r, 1-r)
		printf "{\"windows\":[{\"layers\":[{\"layout\":%s}]}]}\n", agent
	}' ;;
"api call session.resize_pane")
	ratio=$(echo "$6" | sed 's/.*"ratio":\([0-9.]*\).*/\1/')
	case "$6" in *'"after_block_id":"block:right"'*) echo "$ratio" > right ;; *) echo "$ratio" > left ;; esac ;;
esac
`

func tabWidths(t *testing.T, fake string) (left, right float64) {
	t.Helper()
	read := func(name string, none float64) float64 {
		data, err := os.ReadFile(filepath.Join(fake, name))
		if err != nil {
			return none
		}
		value, err := strconv.ParseFloat(strings.TrimSpace(string(data)), 64)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	border := read("right", 1)
	return read("left", 0) * border, 1 - border
}

func TestSidebarsStayNarrow(t *testing.T) {
	testEnv(t, "")
	t.Setenv("COLUMNS_NOW", "300")
	fake := uitest.FakeProgram(t, "rex", balancingRex)
	repo := Program{Name: RepoSidebar, Other: FilesSidebar}
	want := func(when string, left, right float64) {
		t.Helper()
		if l, r := tabWidths(t, fake); math.Abs(l-left) > 0.01 || math.Abs(r-right) > 0.01 {
			t.Errorf("%s: the widths are %.3f and %.3f, want %.3f and %.3f", when, l, r, left, right)
		}
	}
	toggle := func(p Program) {
		t.Helper()
		if err := p.run([]string{"toggle", "--block=block:agent"}, nil); err != nil {
			t.Fatal(err)
		}
	}

	toggle(program)
	want("one open", 0.17, 0)
	uitest.Write(t, fake, "left", "0.25")
	toggle(repo)
	want("both open", 0.25, 0.20)
	toggle(repo)
	want("one closed", 0.25, 0)
}

func TestWidthOfASmallTab(t *testing.T) {
	for columns, want := range map[float64]float64{0: 0.2, 330: 0.2, 160: 0.25, 80: most} {
		if got := places[RepoSidebar].width(columns); got != want {
			t.Errorf("%v columns: got %v, want %v", columns, got, want)
		}
	}
}
