package history

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Comments are kept beside the data and not in it: a step holds the
// comments on itself and on everything inside it, a History those outside
// its steps. So they travel with a step through every edit, and evaluation,
// cache keys and JSON never see them.
//
// yaml.v3 reads comments too, but gives some to the wrong neighbour (one
// under the last key of a step lands inside the next step) and cannot write
// them back into a flow collection. So the text is scanned here for the
// comments, yaml.v3 says where every key and item starts, and on save the
// comments are put into the finished text at the places of theirs.

// notes are the comments on one entry (a key with its value, or a list
// item) and on what is inside it. A tree of them is never changed once a
// Step or History holds it, so copies share it.
type notes struct {
	above []string // own lines before it, each from its #; "" is a blank line between two
	line  string   // at the end of its line
	below []string // own lines after the last thing inside it

	keys  map[string]*notes
	items map[int]*notes
	vals  []string // every item's value as JSON, when items is used: items are found again by it
}

func (t *notes) empty() bool {
	return t == nil || len(t.above) == 0 && t.line == "" && len(t.below) == 0 && len(t.keys) == 0 && len(t.items) == 0
}

func (t *notes) key(k string) *notes {
	if t.keys == nil {
		t.keys = map[string]*notes{}
	}
	if t.keys[k] == nil {
		t.keys[k] = &notes{}
	}
	return t.keys[k]
}

func (t *notes) item(i int) *notes {
	if t.items == nil {
		t.items = map[int]*notes{}
	}
	if t.items[i] == nil {
		t.items[i] = &notes{}
	}
	return t.items[i]
}

// all is every comment in the tree, for one whose place is gone.
func (t *notes) all() []string {
	out := slices.Clone(t.above)
	if t.line != "" {
		out = append(out, t.line)
	}
	for _, k := range sortedKeys(t.keys) {
		out = append(out, t.keys[k].all()...)
	}
	for _, i := range sortedKeys(t.items) {
		out = append(out, t.items[i].all()...)
	}
	return append(out, t.below...)
}

func sortedKeys[K int | string, V any](m map[K]V) []K {
	var out []K
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// pos is a place in the text: line and column from 1, columns in runes.
type pos struct{ line, col int }

func (p pos) before(q pos) bool { return p.line < q.line || p.line == q.line && p.col < q.col }

// comment is one comment in the text.
type comment struct {
	pos
	text string
	own  bool       // nothing before it on its line
	flow *yaml.Node // the innermost [ ] or { } it is in, or nil
}

// place is a key with its value, or a list item, where it stands in the
// text. The root entry is the whole document.
type place struct {
	pos
	node   *yaml.Node // the value
	parent *place
	kids   []*place
	note   *notes
}

// scanText is a parsed text: its entries in order, its comments, and where
// each flow collection ends.
type scanText struct {
	lines    [][]rune
	root     *place
	entries  []*place // in the order of the text, the root apart
	of       map[*yaml.Node]*place
	comments []comment
	ends     map[*yaml.Node]pos
}

// scan finds the entries and comments of a YAML text that yaml.v3 has
// parsed to doc.
func scan(text string, doc *yaml.Node) *scanText {
	x := &scanText{of: map[*yaml.Node]*place{}, ends: map[*yaml.Node]pos{}, root: &place{pos: pos{1, 1}, note: &notes{}}}
	text = strings.TrimPrefix(text, "\ufeff")
	for _, l := range strings.Split(text, "\n") {
		x.lines = append(x.lines, []rune(l))
	}
	if doc != nil && doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		x.root.node = doc.Content[0]
		x.enter(x.root)
	}
	sort.SliceStable(x.entries, func(i, j int) bool { return x.entries[i].pos.before(x.entries[j].pos) })
	x.findComments()
	return x
}

func isFlow(n *yaml.Node) bool { return n != nil && n.Style&yaml.FlowStyle != 0 }

func (x *scanText) enter(e *place) {
	x.of[e.node] = e
	add := func(p pos, v *yaml.Node, note *notes) {
		k := &place{pos: p, node: v, parent: e, note: note}
		e.kids = append(e.kids, k)
		x.entries = append(x.entries, k)
		x.enter(k)
	}
	switch e.node.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(e.node.Content); i += 2 {
			k, v := e.node.Content[i], e.node.Content[i+1]
			add(pos{k.Line, k.Column}, v, e.note.key(k.Value))
		}
	case yaml.SequenceNode:
		last := e.node.Line - 1
		for i, v := range e.node.Content {
			p := pos{v.Line, v.Column}
			if !isFlow(e.node) { // the item starts at its dash, which may be on a line before
				for l := v.Line; l > last && l >= 1; l-- {
					if l <= len(x.lines) && len(x.lines[l-1]) >= e.node.Column && x.lines[l-1][e.node.Column-1] == '-' {
						p = pos{l, e.node.Column}
						break
					}
				}
			}
			last = p.line
			add(p, v, e.note.item(i))
			e.note.vals = append(e.note.vals, canon(v))
		}
	}
}

// canon is a value as JSON, to know an item again by.
func canon(n *yaml.Node) string {
	var v any
	if n.Decode(&v) == nil {
		if b, err := json.Marshal(v); err == nil {
			return string(b)
		}
	}
	return fmt.Sprintf("%d %s", n.Kind, n.Value)
}

// findComments walks the text once. A # starts a comment at the start of a
// line or after a space, unless it is in a quoted or block scalar; which of
// the quotes, bars and brackets are syntax and not text, the nodes say.
func (x *scanText) findComments() {
	starts := map[pos]*yaml.Node{}
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		if n.Kind == yaml.ScalarNode && n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle|yaml.LiteralStyle|yaml.FoldedStyle) != 0 ||
			(n.Kind == yaml.MappingNode || n.Kind == yaml.SequenceNode) && isFlow(n) {
			starts[pos{n.Line, n.Column}] = n
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	if x.root.node != nil {
		walk(x.root.node)
	}

	var flow []*yaml.Node
	var next *yaml.Node // a node that starts with an anchor or a tag: its own mark is still to come
	var quote rune      // inside a quoted scalar that ends with this
	for l := 1; l <= len(x.lines); l++ {
		line := x.lines[l-1]
		block := (*yaml.Node)(nil)
		for c := 1; c <= len(line); c++ {
			ch := line[c-1]
			if quote != 0 {
				switch {
				case quote == '"' && ch == '\\':
					c++
				case ch == quote && quote == '\'' && c < len(line) && line[c] == '\'':
					c++
				case ch == quote:
					quote = 0
				}
				continue
			}
			if ch == '#' && (c == 1 || line[c-2] == ' ' || line[c-2] == '\t') {
				cm := comment{pos: pos{l, c}, text: strings.TrimRight(string(line[c-1:]), " \t"), own: strings.TrimSpace(string(line[:c-1])) == ""}
				if len(flow) > 0 {
					cm.flow = flow[len(flow)-1]
				}
				x.comments = append(x.comments, cm)
				break
			}
			if n := starts[pos{l, c}]; n != nil {
				next = n
			}
			switch {
			case next != nil && strings.ContainsRune(`"'`, ch) && next.Kind == yaml.ScalarNode:
				quote, next = ch, nil
			case next != nil && (ch == '|' || ch == '>') && next.Kind == yaml.ScalarNode:
				block, next = next, nil
			case next != nil && (ch == '[' || ch == '{') && next.Kind != yaml.ScalarNode:
				flow, next = append(flow, next), nil
			case next != nil && ch != '&' && ch != '!' && starts[pos{l, c}] == next:
				next = nil // a flow map with no braces: [a: 1]
			case len(flow) > 0 && (ch == ']' || ch == '}'):
				x.ends[flow[len(flow)-1]] = pos{l, c}
				flow = flow[:len(flow)-1]
			}
		}
		if block != nil {
			l = x.skipBlock(l, block)
		}
	}
}

// skipBlock returns the last line of the block scalar whose | or > is on
// line l.
func (x *scanText) skipBlock(l int, n *yaml.Node) int {
	indentOf := func(line []rune) int {
		i := 0
		for i < len(line) && line[i] == ' ' {
			i++
		}
		return i
	}
	blank := func(line []rune) bool { return strings.TrimSpace(string(line)) == "" }
	indent := -1
	// An indent given in the header (|2) counts from the parent's.
	head := string(x.lines[l-1])
	if i := strings.LastIndexAny(head[:len(head)-len(afterHash(head))], "|>"); i >= 0 {
		for _, d := range head[i+1:] {
			if d >= '1' && d <= '9' {
				if e := x.of[n]; e != nil {
					indent = e.col - 1 + int(d-'0')
				}
			}
			if d != '+' && d != '-' && (d < '0' || d > '9') {
				break
			}
		}
	}
	end := l
	for k := l + 1; k <= len(x.lines); k++ {
		line := x.lines[k-1]
		if blank(line) {
			continue
		}
		if indent < 0 {
			parent := 0
			if e := x.of[n]; e != nil {
				parent = e.col - 1
			}
			if indent = indentOf(line); indent <= parent && e0(x.of[n]) {
				return end // the scalar is empty
			}
		}
		if indentOf(line) < indent {
			break
		}
		end = k
	}
	return end
}

// e0 says whether the entry is inside a collection, and so indented
// against something.
func e0(e *place) bool { return e != nil && e.parent != nil }

// afterHash is the part of a line from its comment on.
func afterHash(s string) string {
	if i := strings.Index(s, " #"); i >= 0 {
		return s[i:]
	}
	return ""
}

// attach gives every comment past the header to the entry it belongs to.
func (x *scanText) attach(headerLines int) {
	lastLine := map[*[]string]int{}
	add := func(to *[]string, c comment) {
		if at, ok := lastLine[to]; ok && c.line > at+1 {
			*to = append(*to, "")
		}
		*to = append(*to, c.text)
		lastLine[to] = c.line
	}
	for _, c := range x.comments {
		if c.line <= headerLines {
			continue
		}
		// i is the first entry after the comment.
		i := sort.Search(len(x.entries), func(i int) bool { return c.pos.before(x.entries[i].pos) })
		if !c.own {
			e := x.trailing(c, i)
			switch {
			case e == nil && i < len(x.entries):
				add(&x.entries[i].note.above, c)
			case e == nil:
				add(&x.root.note.below, c)
			case e.note.line == "":
				e.note.line = c.text
			case len(e.kids) > 0:
				add(&e.note.below, c)
			default:
				add(&e.note.above, c)
			}
			continue
		}
		var next *place
		if i < len(x.entries) {
			next = x.entries[i]
		}
		if f := x.of[c.flow]; c.flow != nil && f != nil {
			// Between brackets: with the next thing in them, or closing them.
			if next != nil && next.parent == f {
				add(&next.note.above, c)
			} else {
				add(&f.note.below, c)
			}
			continue
		}
		if next != nil && c.col <= next.col {
			add(&next.note.above, c)
			continue
		}
		if next == nil && c.col == 1 {
			add(&x.root.note.below, c)
			continue
		}
		// Indented deeper than what follows: it closes the deepest block
		// that reaches this far left and that what follows is not in.
		var in *place
		if i > 0 {
			for e := x.entries[i-1]; e != nil && in == nil; e = e.parent {
				if len(e.kids) > 0 && !isFlow(e.node) && e.kids[0].col <= c.col && !inside(next, e) {
					in = e
				}
			}
		}
		switch {
		case in != nil:
			add(&in.note.below, c)
		case next != nil:
			add(&next.note.above, c)
		default:
			add(&x.root.note.below, c)
		}
	}
}

func inside(e, outer *place) bool {
	for ; e != nil; e = e.parent {
		if e == outer {
			return true
		}
	}
	return false
}

// trailing is the entry a comment at the end of a line belongs to: the last
// one that starts on the line and is still open where the comment stands,
// so that args: {radius: 12} # big is about args and not radius. i is the
// first entry after the comment.
func (x *scanText) trailing(c comment, i int) *place {
	closed := func(e *place) (outer *place) {
		for p := e; p != nil && p.parent != nil; p = p.parent {
			if end, ok := x.ends[p.node]; ok && end.before(c.pos) {
				outer = p
			}
		}
		return outer
	}
	if i == 0 {
		return nil
	}
	for k := i - 1; k >= 0 && x.entries[k].line == c.line; k-- {
		if out := closed(x.entries[k]); out == nil || out == x.entries[k] {
			return x.entries[k]
		}
	}
	// Nothing starts here: a line that closes something, or goes on with it.
	e := x.entries[i-1]
	if out := closed(e); out != nil {
		return out
	}
	return e
}

// fit returns the notes that still have a place in n, with list items found
// again by their value, or by their index when the list is as long as it
// was. Everything else is gone, unless keep is set: then the comments of a
// key that is not in n move above what it was in. That is for loading,
// where a key can be missing only because it says nothing (off: false) and
// is not written back.
func (t *notes) fit(n *yaml.Node, keep bool) *notes {
	if t == nil {
		return nil
	}
	out := &notes{above: t.above, line: t.line, below: t.below}
	switch n.Kind {
	case yaml.MappingNode:
		at := map[string]*yaml.Node{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			at[n.Content[i].Value] = n.Content[i+1]
		}
		for _, k := range sortedKeys(t.keys) {
			if v := at[k]; v != nil {
				if c := t.keys[k].fit(v, keep); !c.empty() {
					if out.keys == nil {
						out.keys = map[string]*notes{}
					}
					out.keys[k] = c
				}
			} else if keep {
				out.above = append(slices.Clone(out.above), t.keys[k].all()...)
			}
		}
	case yaml.SequenceNode:
		if len(t.items) == 0 {
			break
		}
		for _, v := range n.Content {
			out.vals = append(out.vals, canon(v))
		}
		for from, to := range t.match(out.vals) {
			if c := t.items[from].fit(n.Content[to], keep); !c.empty() {
				if out.items == nil {
					out.items = map[int]*notes{}
				}
				out.items[to] = c
			}
		}
	}
	if out.empty() {
		return nil
	}
	return out
}

// match maps the items that have notes to their places among vals.
func (t *notes) match(vals []string) map[int]int {
	to, taken := map[int]int{}, map[int]bool{}
	take := func(from, at int) { to[from], taken[at] = at, true }
	from := sortedKeys(t.items)
	for _, i := range from {
		if i < len(vals) && vals[i] == t.vals[i] {
			take(i, i)
		}
	}
	for _, i := range from {
		if _, done := to[i]; done {
			continue
		}
		best := -1
		for j, v := range vals {
			if v == t.vals[i] && !taken[j] && (best < 0 || abs(j-i) < abs(best-i)) {
				best = j
			}
		}
		if best >= 0 {
			take(i, best)
		}
	}
	for _, i := range from {
		if _, done := to[i]; !done && len(vals) == len(t.vals) && !taken[i] {
			take(i, i)
		}
	}
	return to
}

func abs(n int) int { return max(n, -n) }

// oneBreak writes every line break YAML knows as a newline.
var oneBreak = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n")

// readNotes reads the comments of a file, its breaks all newlines, into the history parsed from it.
func (h *History) readNotes(text string) error {
	if !strings.Contains(text, "#") {
		return nil
	}
	var doc, enc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return err
	}
	if err := enc.Encode(h); err != nil {
		return err
	}
	x := scan(text, &doc)
	x.attach(strings.Count(h.Header, "\n"))
	t := x.root.note
	if x.root.node == nil || x.root.node.Kind != yaml.MappingNode {
		t = &notes{below: t.all()}
	}
	t = t.fit(&enc, true)
	if t == nil {
		return nil
	}
	if len(t.above) > 0 { // of a top-level key that is not written back
		steps := t.key("steps")
		steps.above, t.above = append(t.above, steps.above...), nil
	}
	if s := t.keys["steps"]; s != nil {
		for i, c := range s.items {
			h.Steps[i].notes = c
		}
		s.items, s.vals = nil, nil
	}
	h.notes = t
	return nil
}

// inherit gives s the notes of the step it replaces, those it has a place
// for, unless it brings its own.
func (s *Step) inherit(old *notes) {
	if s.notes != nil || old == nil {
		return
	}
	var n yaml.Node
	if n.Encode(s) == nil {
		s.notes = old.fit(&n, false)
	}
}

// allNotes is the whole history's notes for n, the history as nodes, or nil
// when it has none.
func (h *History) allNotes(n *yaml.Node) *notes {
	t := &notes{}
	if h.notes != nil {
		*t = *h.notes
		t.keys = map[string]*notes{}
		for k, v := range h.notes.keys {
			t.keys[k] = v
		}
	}
	var steps *notes
	for i, s := range h.Steps {
		if s.notes.empty() {
			continue
		}
		if steps == nil {
			steps = &notes{items: map[int]*notes{}}
			if old := t.keys["steps"]; old != nil {
				steps.above, steps.line, steps.below = old.above, old.line, old.below
			}
			for k := 0; k+1 < len(n.Content); k += 2 {
				if n.Content[k].Value == "steps" {
					for _, v := range n.Content[k+1].Content {
						steps.vals = append(steps.vals, canon(v))
					}
				}
			}
			t.key("steps")
			t.keys["steps"] = steps
		}
		steps.items[i] = s.notes
	}
	return t.fit(n, false)
}

// unflow makes every collection that has comments inside it, and what it is
// in, a block: a comment needs lines of its own.
func (t *notes) unflow(n *yaml.Node) {
	if t == nil || len(n.Content) == 0 || len(t.keys) == 0 && len(t.items) == 0 && len(t.below) == 0 {
		return
	}
	n.Style &^= yaml.FlowStyle
	for i := 0; i+1 < len(n.Content) && n.Kind == yaml.MappingNode; i += 2 {
		t.keys[n.Content[i].Value].unflow(n.Content[i+1])
	}
	for i, c := range t.items {
		c.unflow(n.Content[i])
	}
}

// write puts the notes into text, which is the YAML of what they fit.
func (t *notes) write(text string) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return "", err
	}
	x := scan(text, &doc)
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	above, below, ends := map[int][]string{}, map[int][]string{}, map[int]string{}
	put := func(m map[int][]string, line, col int, cs []string) {
		for _, c := range cs {
			if c != "" {
				c = strings.Repeat(" ", col-1) + c
			}
			m[line] = append(m[line], c)
		}
	}
	// after is the line the next thing after e starts on.
	after := func(e *place) int {
		for ; e.parent != nil; e = e.parent {
			sibs := e.parent.kids
			if i := slices.Index(sibs, e); i+1 < len(sibs) {
				return sibs[i+1].line
			}
		}
		return len(lines) + 1
	}
	var walk func(e *place, t *notes)
	walk = func(e *place, t *notes) {
		if t == nil {
			return
		}
		block := len(e.kids) > 0 && !isFlow(e.node)
		if e.parent != nil {
			// A key that shares its line with the dash of its item has no
			// line above it but the item's.
			col := e.col
			for p := e; p.parent != nil && p.line == e.line; p = p.parent {
				col = p.col
			}
			put(above, e.line, col, t.above)
			if t.line != "" && block && e.parent.node.Kind == yaml.SequenceNode {
				put(above, e.line, col, []string{t.line})
			} else if t.line != "" {
				ends[e.line] = t.line
			}
		}
		for i, k := range e.kids {
			if e.node.Kind == yaml.MappingNode {
				walk(k, t.keys[e.node.Content[2*i].Value])
			} else {
				walk(k, t.items[i])
			}
		}
		switch {
		case e.parent == nil:
			put(below, len(lines)+1, 1, t.below)
		case block:
			put(below, after(e), e.kids[0].col, t.below)
		default: // nothing in it any more to be below
			put(above, e.line, e.col, t.below)
		}
	}
	walk(x.root, t)

	var out strings.Builder
	for l := 1; l <= len(lines)+1; l++ {
		for _, c := range below[l] {
			out.WriteString(c + "\n")
		}
		if l == 1 && len(above[1]) > 0 {
			out.WriteString("\n") // or it would be part of the header
		}
		for _, c := range above[l] {
			out.WriteString(c + "\n")
		}
		if l <= len(lines) {
			out.WriteString(lines[l-1])
			if ends[l] != "" {
				out.WriteString(" " + ends[l])
			}
			out.WriteString("\n")
		}
	}
	return out.String(), nil
}
