package strength

import (
	"math"
	"strings"
	"testing"
)

type recorder struct {
	testing.TB
	errs []string
}

func (r *recorder) Helper()                   {}
func (r *recorder) Logf(string, ...any)       {}
func (r *recorder) Errorf(f string, _ ...any) { r.errs = append(r.errs, f) }
func about(got, want, rel float64) bool       { return math.Abs(got-want) <= rel*math.Abs(want) }
func check(t *testing.T, c Clip, m Material) ClipReport {
	t.Helper()
	r, err := c.Check(m)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The two arms in table 1 of Bayer's guide: y = 0.67 e L²/h for an even arm,
// y = 1.09 e L²/h for one that tapers to half its thickness.
func TestClipMatchesTheGuide(t *testing.T) {
	c := Clip{Length: 20, Thick: 2, Width: 6, Bend: 2}
	if r := check(t, c, PLA); !about(r.Strain, 2*2/(0.67*400), 0.01) {
		t.Errorf("even arm: strain %.4f, want %.4f", r.Strain, 2*2/(0.67*400))
	} else if want := 6 * 4 * 3427 * r.Strain / (6 * 20); !about(r.Force, want, 0.01) {
		// F = w h² E e / 6L
		t.Errorf("force %.2f N, want %.2f", r.Force, want)
	}
	c.TipThick = 1
	if r := check(t, c, PLA); !about(r.Strain, 2*2/(1.09*400), 0.01) {
		t.Errorf("tapered arm: strain %.4f, want %.4f", r.Strain, 2*2/(1.09*400))
	}
}

func TestClipLimits(t *testing.T) {
	c := Clip{Length: 20, Thick: 1.5, Bend: 1}
	once := check(t, c, PETG)
	c.Repeated = true
	if again := check(t, c, PETG); !about(again.Limit, 0.6*once.Limit, 1e-9) {
		t.Errorf("repeated limit %.4f, want 0.6 of %.4f", again.Limit, once.Limit)
	}
	c.Upright = true
	if up := check(t, c, PETG); up.Use <= once.Use/0.6 {
		t.Errorf("an arm bent across its layers uses %.2f, no worse than along them", up.Use)
	}
	// Bent exactly as far as it says it can go, it uses exactly all of it.
	c.Bend = check(t, c, PETG).MaxBend
	if r := check(t, c, PETG); !about(r.Use, 1, 1e-9) {
		t.Errorf("at MaxBend it uses %.3f, want 1", r.Use)
	}
}

func TestClipNotes(t *testing.T) {
	for _, x := range []struct {
		c    Clip
		want string
	}{
		{Clip{Length: 30, Thick: 1.5, Bend: 2}, ""},
		{Clip{Length: 30, Thick: 1.5, Bend: 12}, "far"},
		{Clip{Length: 6, Thick: 2, Bend: 0.2}, "short"},
	} {
		if r := check(t, x.c, PLA); (x.want == "") != (r.Note == "") || !strings.Contains(r.Note, x.want) {
			t.Errorf("%+v: note %q, want %q", x.c, r.Note, x.want)
		}
	}
	for _, bad := range []Clip{{}, {Length: 10}, {Length: 10, Thick: -1}, {Length: math.NaN(), Thick: 1}} {
		if _, err := bad.Check(PLA); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
}

func TestRequireClip(t *testing.T) {
	RequireClip(t, Clip{Length: 25, Thick: 1.5, Bend: 1.5}, PETG, 0.7)
	r := &recorder{TB: t}
	RequireClip(r, Clip{Length: 8, Thick: 2, Bend: 2}, PLA, 1)
	if len(r.errs) != 1 {
		t.Errorf("a stubby PLA hook bent 2 mm passed")
	}
}
