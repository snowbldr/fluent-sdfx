package history

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const commented = `# A lamp foot.

# about the params
params: # all in mm
  # the height
  h: 20
  r: 12 # the outer radius
  # no more params
# above the steps
steps:
  # the base
  - name: base # its name
    op: solid.Cylinder
    # inside base
    args: {height: $h, radius: $r, round: 1} # small round
    # closes base
  # the hole
  - name: hole
    op: solid.Cylinder
    args: [30, 3, 0] # through

  # first of two

  # second of two
  - name: cut
    op: Cut
    on: base
    args:
      # which tool
      - hole # the tool
    then:
      - op: Translate
        # up a bit
        args: # one
          - [0, 0, 1]
  - name: seat
    anchor:
      on: cut
      # straight down on it
      ray: {from: [8, 0, 30], dir: [0, 0, -1]} # the lamp sits here
  # after the last step
# the end
`

// The same, as Marshal lays it out: no blank line before a step.
var saved = strings.Replace(commented, "through\n\n", "through\n", 1)

func marshalled(t testing.TB, h *History) string {
	t.Helper()
	b, err := h.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// diff fails the test at the first line that differs.
func diff(t *testing.T, got, want string) {
	t.Helper()
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		if i >= len(g) || i >= len(w) || g[i] != w[i] {
			t.Fatalf("line %d differs; got\n%s\nwant\n%s", i+1, got, want)
		}
	}
}

func without(t *testing.T, s string, lines ...string) string {
	t.Helper()
	for _, l := range lines {
		if strings.Count(s, l+"\n") != 1 {
			t.Fatalf("%q is not in the text once", l)
		}
		s = strings.Replace(s, l+"\n", "", 1)
	}
	return s
}

func between(t *testing.T, s, from, to string) string {
	t.Helper()
	i, j := strings.Index(s, from), strings.Index(s, to)
	if i < 0 || j < i {
		t.Fatalf("no text from %q to %q", from, to)
	}
	return s[i:j]
}

func TestCommentsSurviveLoadAndSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.yaml")
	if err := os.WriteFile(path, []byte(commented), 0o644); err != nil {
		t.Fatal(err)
	}
	for range 3 { // saving what was saved changes nothing more
		h, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.Save(path); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(path)
		diff(t, string(b), saved)
	}
}

func TestCommentsFollowEdits(t *testing.T) {
	base := between(t, saved, "  # the base\n", "  # the hole\n")
	hole := between(t, saved, "  # the hole\n", "  # first of two\n")
	cut := between(t, saved, "  # first of two\n", "  - name: seat\n")
	seat := between(t, saved, "  - name: seat\n", "  # after the last step\n")
	edit := func(name string, want string, change func(h *History) error) {
		t.Run(name, func(t *testing.T) {
			h := parsed(t, commented)
			before := h.Clone()
			if err := change(h); err != nil {
				t.Fatal(err)
			}
			diff(t, marshalled(t, h), want)
			diff(t, marshalled(t, before), saved) // the copy is its own
		})
	}
	edit("insert", strings.Replace(saved, hole, "  - name: new\n    op: solid.Sphere\n    args: [1]\n"+hole, 1), func(h *History) error {
		return h.Insert(1, Step{Name: "new", Op: "solid.Sphere", Args: []any{1}})
	})
	edit("remove", strings.Replace(saved, seat, "", 1), func(h *History) error { return h.Remove(3) })
	edit("remove more", strings.Replace(saved, cut+seat, "", 1), func(h *History) error {
		if err := h.Remove(3); err != nil {
			return err
		}
		return h.Remove(2)
	})
	edit("move", strings.Replace(saved, base+hole, hole+base, 1), func(h *History) error { return h.Move(0, 1) })
	edit("off", strings.Replace(saved, "    # closes base\n", "    off: true\n    # closes base\n", 1), func(h *History) error { return h.SetOff(0, true) })
	edit("off and on", saved, func(h *History) error {
		h.SetOff(0, true)
		return h.SetOff(0, false)
	})
	edit("clone", saved, func(h *History) error { *h = *h.Clone(); return nil })
	edit("cloned step", strings.Replace(saved, base, base+strings.Replace(base, "name: base", "name: base2", 1), 1), func(h *History) error {
		s := h.Steps[0].Clone()
		s.Name = "base2"
		return h.Insert(1, s)
	})

	// Set from JSON, as sculptui does, knows nothing of comments: the ones
	// on what is still there stay, the one on what is gone goes.
	set := func(change func(s *Step)) func(h *History) error {
		return func(h *History) error {
			b, err := json.Marshal(h.Steps[0])
			if err != nil {
				return err
			}
			if strings.Contains(string(b), "#") || strings.Contains(string(b), "notes") {
				return fmt.Errorf("the JSON of a step holds its comments: %s", b)
			}
			var s Step
			if err := json.Unmarshal(b, &s); err != nil {
				return err
			}
			change(&s)
			return h.Set(0, s)
		}
	}
	edit("set a value", strings.Replace(saved, "round: 1}", "round: 2}", 1), set(func(s *Step) { s.Args.(map[string]any)["round"] = 2 }))
	edit("set without args", without(t, saved, "    # inside base", "    args: {height: $h, radius: $r, round: 1} # small round"), func(h *History) error {
		return set(func(s *Step) { s.Args = nil })(h)
	})
	edit("change params", strings.Replace(saved, "r: 12 #", "r: 13 #", 1), func(h *History) error { h.Params["r"] = 13; return nil })
	edit("remove a param", without(t, saved, "  # the height", "  h: 20"), func(h *History) error { delete(h.Params, "h"); return nil })
}

// The comments of a list item go with the item when others come and go.
func TestCommentsFollowListItems(t *testing.T) {
	src := "steps:\n  - op: solid.Box\n    args:\n      # one\n      - 1\n      - 2 # two\n      - 3 # three\n"
	for name, c := range map[string]struct {
		args []any
		want string
	}{
		"first gone":     {[]any{2, 3}, "      - 2 # two\n      - 3 # three\n"},
		"one put before": {[]any{0, 1, 2, 3}, "      - 0\n      # one\n      - 1\n      - 2 # two\n      - 3 # three\n"},
		"swapped":        {[]any{1, 3, 2}, "      # one\n      - 1\n      - 3 # three\n      - 2 # two\n"},
		"a new value":    {[]any{1, 2.5, 3}, "      # one\n      - 1\n      - 2.5 # two\n      - 3 # three\n"},
	} {
		h := parsed(t, src)
		h.Steps[0].Args = c.args
		if got, want := marshalled(t, h), "steps:\n  - op: solid.Box\n    args:\n"+c.want; got != want {
			t.Errorf("%s: got\n%swant\n%s", name, got, want)
		}
	}
}

// What a save cannot leave where it was moves to the nearest place, and a #
// that starts no comment is none.
func TestCommentPlaces(t *testing.T) {
	for name, c := range map[string][2]string{
		"in brackets over lines": {
			"steps:\n  - op: solid.Box\n    args: [\n      # the size\n      [1, 2, 3], # xyz\n      0.5\n      # last\n    ] # closed\n",
			"steps:\n  - op: solid.Box\n    args: # closed\n      # the size\n      - [1, 2, 3] # xyz\n      - 0.5\n      # last\n",
		},
		"a step in braces": {
			"steps:\n  - {op: solid.Sphere, args: [3]} # ball\n",
			"steps:\n  # ball\n  - op: solid.Sphere\n    args: [3]\n",
		},
		"on a key that is not written back": {
			"steps:\n  # ball\n  - op: solid.Sphere\n    args: [3]\n    off: false # on for now\n",
			"steps:\n  # ball\n  # on for now\n  - op: solid.Sphere\n    args: [3]\n",
		},
		"dash on its own line": {
			"steps:\n  - # ball\n    op: solid.Sphere # round\n    args: [3]\n",
			"steps:\n  # ball\n  - op: solid.Sphere # round\n    args: [3]\n",
		},
		"in quotes, words and text blocks": {
			"steps:\n  - op: test.Label # yes\n    args: ['a # no', \"b \\\" # no\", c#no]\n  - op: test.Label\n    args:\n      - |-\n        # no\n        d # no\n      - e # yes too\n",
			"steps:\n  - op: test.Label # yes\n    args: ['a # no', \"b \\\" # no\", c#no]\n  - op: test.Label\n    args:\n      - |-\n        # no\n        d # no\n      - e # yes too\n",
		},
		"windows line ends": {
			"params: {a: 1} # p\r\nsteps:\r\n  # ball\r\n  - op: solid.Sphere\r\n    args: [3] # r\r\n",
			"params: {a: 1} # p\nsteps:\n  # ball\n  - op: solid.Sphere\n    args: [3] # r\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := parsed(t, c[0])
			got := marshalled(t, h)
			// Quoting and small maps are the encoder's business: compare the
			// comments' places, line by line, when only that differs.
			if places(got) != places(c[1]) {
				t.Errorf("got\n%swant\n%s", got, c[1])
			}
			if again := marshalled(t, parsed(t, got)); again != got {
				t.Errorf("a second save changes it from\n%sto\n%s", got, again)
			}
		})
	}
}

// places normalises what the encoder may choose: quotes and brace style.
func places(s string) string {
	return strings.NewReplacer(`"`, "", `'`, "", `\`, "", "params:\n  a: 1 # p", "params: {a: 1} # p", "params: # p\n  a: 1", "params: {a: 1} # p").Replace(s)
}

// Every place of every example file: a comment at the end of each line and
// one above each line, at its own indent, one at a time. Each is saved, once,
// the data is the same, and a second save changes nothing.
func TestCommentsAnywhere(t *testing.T) {
	files, _ := filepath.Glob("testdata/*.yaml")
	if len(files) < 3 {
		t.Fatalf("only %d example files", len(files))
	}
	tried := 0
	check := func(where, src string, want *History, marks ...string) {
		tried++
		h, err := Parse([]byte(src))
		if err != nil {
			t.Errorf("%s: %v", where, err)
			return
		}
		b, err := h.Marshal()
		if err != nil {
			t.Errorf("%s: %v", where, err)
			return
		}
		got := string(b)
		for _, m := range marks {
			if n := strings.Count(got+"\n", m+"\n"); n != 1 {
				t.Errorf("%s: %q is there %d times in\n%s", where, m, n, got)
				return
			}
		}
		again, err := Parse(b)
		if err != nil {
			t.Errorf("%s: what was saved does not parse: %v\n%s", where, err, got)
			return
		}
		if !reflect.DeepEqual(bare(again), bare(want)) {
			t.Errorf("%s: the data changed; saved as\n%s", where, got)
		}
		if b2, _ := again.Marshal(); string(b2) != got {
			t.Errorf("%s: a second save changes\n%sto\n%s", where, got, b2)
		}
	}
	for _, f := range append(files, "") {
		src := []byte(commented)
		if f != "" {
			var err error
			if src, err = os.ReadFile(f); err != nil {
				t.Fatal(err)
			}
		}
		want, err := Parse(src)
		if err != nil {
			continue // an example of a fault
		}
		lines := strings.Split(strings.TrimRight(string(src), "\n"), "\n")
		all, marks := []string{}, []string{}
		for i, l := range lines {
			indent := l[:len(l)-len(strings.TrimLeft(l, " "))]
			with := func(put ...string) string {
				return strings.Join(slices.Concat(lines[:i], put, lines[i+1:]), "\n") + "\n"
			}
			at := fmt.Sprintf("%s:%d", f, i+1)
			if !strings.Contains(l, "#") && strings.TrimSpace(l) != "" {
				check(at+" end", with(l+" # MARK"), want, "# MARK")
				l += fmt.Sprintf(" # END%d.", i)
				marks = append(marks, fmt.Sprintf("# END%d.", i))
			}
			check(at+" above", with(indent+"# MARK", lines[i]), want, "# MARK")
			all = append(all, fmt.Sprintf("%s# ABOVE%d.", indent, i), l)
			marks = append(marks, fmt.Sprintf("# ABOVE%d.", i))
		}
		check(f+" everywhere", strings.Join(all, "\n")+"\n", want, marks...)
	}
	if tried < 200 {
		t.Errorf("only %d places tried", tried)
	}
}

// bare is a history without its comments, through YAML, so that only the
// data is compared.
func bare(h *History) *History {
	c := h.Clone()
	c.Header, c.notes = "", nil
	for i := range c.Steps {
		c.Steps[i].notes = nil
	}
	b, err := yaml.Marshal(c)
	if err != nil {
		panic(err)
	}
	var out History
	if err := yaml.Unmarshal(b, &out); err != nil {
		panic(err)
	}
	return &out
}

// Comments are not part of what a step is: nothing is computed again for
// them, and the result's JSON and the history's are the same.
func TestCommentsChangeNoResult(t *testing.T) {
	plain := bare(parsed(t, commented))
	rt := NewRuntime(Options{})
	a := rt.Eval(plain)
	if err := a.Err(); err != nil {
		t.Fatal(err)
	}
	b := rt.Eval(parsed(t, commented))
	for _, s := range b.Steps {
		if !s.Cached {
			t.Errorf("step %s was computed again because of a comment", s.Name)
		}
	}
	x, _ := json.Marshal(plain)
	h := parsed(t, commented)
	h.Header = ""
	y, _ := json.Marshal(h)
	if string(x) != string(y) {
		t.Errorf("the history's JSON changed:\n%s\n%s", x, y)
	}
	// And that JSON is still a history file, a # in a string included.
	h.Params["note"] = "not a # comment"
	y, _ = json.MarshalIndent(h, "", "  ")
	back, err := Parse(y)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(bare(back), bare(h)) || strings.Count(marshalled(t, back), "#") != 1 {
		t.Errorf("JSON did not come back as it was:\n%s", marshalled(t, back))
	}
}

// Whatever parses must save, come back as the same data, and save the same
// again. go test ./history -fuzz FuzzComments looks for more.
func FuzzComments(f *testing.F) {
	f.Add(commented)
	f.Add("# only a header\n")
	f.Add("steps: []\n# end\n")
	f.Add("params: {a: [1, {b: 2} ] # c\n } # d\nsteps: [{op: x, args: &k [1]}, {op: y, args: *k}] # e\n")
	f.Add("steps:\n- op: x\n  args: |2 # c\n    # text\n   more\n  # d\n- op: !!str y # e\n  args: >-\n\n")
	f.Add("steps:\n  - op: x\n    args: [a: 1, 'it''s # no', \"\\\" # no\"] # c\n\n\n  # d\n\n\n# e")
	f.Fuzz(func(t *testing.T, src string) {
		h, err := Parse([]byte(src))
		if err != nil {
			return
		}
		plain, err := bareText(h)
		if err != nil {
			return
		}
		if p, err := Parse([]byte(plain)); err != nil {
			return // the encoder's own trouble, comments or not
		} else if again, err := bareText(p); err != nil || again != plain {
			return
		}
		b, err := h.Marshal()
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		h2, err := Parse(b)
		if err != nil {
			t.Fatalf("%q was saved as\n%s\nwhich does not parse: %v", src, b, err)
		}
		if again, err := bareText(h2); err != nil || again != plain {
			t.Fatalf("%q was saved as\n%s\nwhich is other data", src, b)
		}
		if b2, err := h2.Marshal(); err != nil || string(b2) != string(b) {
			t.Fatalf("%q was saved as\n%s\nand then as\n%s", src, b, b2)
		}
	})
}

// bareText is what Marshal writes when there are no comments.
func bareText(h *History) (string, error) {
	c := h.Clone()
	c.Header, c.notes = "", nil
	for i := range c.Steps {
		c.Steps[i].notes = nil
	}
	b, err := c.Marshal()
	return string(b), err
}
