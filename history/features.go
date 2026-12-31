package history

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"

	"github.com/snowbldr/fluent-sdfx/anchor/feature"
	"github.com/snowbldr/fluent-sdfx/solid"
	v3 "github.com/snowbldr/fluent-sdfx/vec/v3"
)

// Feature anchors: the geometry a step's constructor knows (package
// anchor/feature), followed through what the step and later steps do to
// the solid. The evaluator and the Go export follow the same rules, all of
// them here: a constructor starts a set, a transform carries it, a
// placement moves it, and anything else loses it with a reason.

// ctor is a constructor with features: its twin in package feature, which
// takes the same arguments, and the features it can have.
type ctor struct {
	fn    any
	names []string
}

func names(s string) []string { return strings.Fields(s) }

const (
	bar   = "Axis CenterPoint TopFace BottomFace"
	block = "CenterPoint TopFace BottomFace LeftFace RightFace FrontFace BackFace"
	flats = " Flat1 Flat2 Flat3 Flat4 Flat5 Flat6"
)

// ctors are the ops that make features. A name ending in N stands for
// numbered features, Hole1 and on.
var ctors = map[string]ctor{
	"solid.Box":               {feature.Box, names(block)},
	"solid.Box3.Solid":        {feature.BoxOf, names(block)},
	"solid.Capsule":           {feature.Capsule, names("Axis CenterPoint TopEnd BottomEnd")},
	"solid.Cone":              {feature.Cone, names(bar + " Tip")},
	"solid.Cylinder":          {feature.Cylinder, names(bar)},
	"solid.Sphere":            {feature.Sphere, names("CenterPoint")},
	"solid.Torus":             {feature.Torus, names("Axis CenterPoint Ring")},
	"solid.PyramidFrustum":    {feature.PyramidFrustum, names("Axis " + block)},
	"solid.Extrude":           {feature.Extrude, names(bar)},
	"solid.ExtrudeRounded":    {feature.ExtrudeRounded, names(bar)},
	"solid.TwistExtrude":      {feature.TwistExtrude, names(bar)},
	"solid.ScaleExtrude":      {feature.ScaleExtrude, names(bar)},
	"solid.ScaleTwistExtrude": {feature.ScaleTwistExtrude, names(bar)},
	"solid.Loft":              {feature.Loft, names(bar)},
	"solid.Screw":             {feature.Screw, names(bar)},
	"solid.Revolve":           {feature.Revolve, names("Axis")},
	"solid.RevolveAngle":      {feature.RevolveAngle, names("Axis")},
	"solid.SweepHelix":        {feature.SweepHelix, names("Axis CenterPoint")},

	"shape.Shape.Extrude":           {feature.Extrude, names(bar)},
	"shape.Shape.ExtrudeRounded":    {feature.ExtrudeRounded, names(bar)},
	"shape.Shape.TwistExtrude":      {feature.TwistExtrude, names(bar)},
	"shape.Shape.ScaleExtrude":      {feature.ScaleExtrude, names(bar)},
	"shape.Shape.ScaleTwistExtrude": {feature.ScaleTwistExtrude, names(bar)},
	"shape.Shape.LoftTo":            {feature.Loft, names(bar)},
	"shape.Shape.Screw":             {feature.Screw, names(bar)},
	"shape.Shape.Revolve":           {feature.Revolve, names("Axis")},
	"shape.Shape.RevolveAngle":      {feature.RevolveAngle, names("Axis")},
	"shape.Shape.SweepHelix":        {feature.SweepHelix, names("Axis CenterPoint")},
	"shape.Shape.Through":           {feature.Through, names(bar)},

	"obj.Angle3D":             {feature.Angle3D, names(bar + " FrontFace LeftFace")},
	"obj.Arrow3D":             {feature.Arrow3D, names("Axis CenterPoint HeadEnd TailEnd")},
	"obj.DirectedArrow3D":     {feature.DirectedArrow3D, names("Axis CenterPoint HeadEnd TailEnd")},
	"obj.Axes3D":              {feature.Axes3D, names("CenterPoint XAxis YAxis ZAxis")},
	"obj.Bolt":                {feature.Bolt, names(bar + " Seat")},
	"obj.Nut":                 {feature.Nut, names(bar + flats)},
	"obj.ThreadedCylinder":    {feature.ThreadedCylinder, names(bar)},
	"obj.BoltCircle3D":        {feature.BoltCircle3D, names("Axis CenterPoint Ring HoleN")},
	"obj.ChamferedHole3D":     {feature.ChamferedHole3D, names(bar)},
	"obj.CounterSunkHole3D":   {feature.CounterSunkHole3D, names(bar)},
	"obj.CounterBoredHole3D":  {feature.CounterBoredHole3D, names(bar + " Seat")},
	"obj.KeyedHole3D":         {feature.KeyedHole3D, names(bar)},
	"obj.PanelHole3D":         {feature.PanelHole3D, names(bar)},
	"obj.CircleGrille3D":      {feature.CircleGrille3D, names(bar)},
	"obj.DrainCover":          {feature.DrainCover, names(bar)},
	"obj.Display":             {feature.Display, names("PostN Axis CenterPoint HoleN")},
	"obj.DroneMotorArm":       {feature.DroneMotorArm, names(bar + " ArmEnd")},
	"obj.DroneMotorArmSocket": {feature.DroneMotorArmSocket, names("Axis " + block)},
	"obj.Panel3D":             {feature.Panel3D, names(block)},
	"obj.EuroRackPanel3D":     {feature.EuroRackPanel3D, names(block)},
	"obj.GridfinityBase":      {feature.GridfinityBase, names(block)},
	"obj.GridfinityBody":      {feature.GridfinityBody, names(block)},
	"obj.Hex3D":               {feature.Hex3D, names(bar + flats)},
	"obj.HexHead3D":           {feature.HexHead3D, names(bar + flats)},
	"obj.Keyway3D":            {feature.Keyway3D, names(bar)},
	"obj.Knurl3D":             {feature.Knurl3D, names(bar)},
	"obj.KnurledHead3D":       {feature.KnurledHead3D, names(bar)},
	"obj.Pipe3D":              {feature.Pipe3D, names(bar)},
	"obj.StdPipe3D":           {feature.StdPipe3D, names(bar)},
	"obj.PipeConnector3D":     {feature.PipeConnector3D, names(block)},
	"obj.StdPipeConnector3D":  {feature.StdPipeConnector3D, names(block)},
	"obj.Servo3D":             {feature.Servo3D, names("Axis ShaftEnd TopFace BottomFace HoleN")},
	"obj.Spring3D":            {feature.Spring3D, names("Axis CenterPoint TopFace BottomFace LeftFace RightFace")},
	"obj.Standoff3D":          {feature.Standoff3D, names(bar)},
	"obj.TruncRectPyramid3D":  {feature.TruncRectPyramid3D, names("Axis " + block)},
	"obj.Washer3D":            {feature.Washer3D, names(bar)},
}

// movers are the calls that translate their receiver into place, by an
// amount only they work out.
var movers = map[string]bool{
	"solid.AnchoredSolid.At": true, "solid.AnchoredSolid.AtX": true, "solid.AnchoredSolid.AtY": true, "solid.AnchoredSolid.AtZ": true,
	"solid.AnchoredSolid.On": true, "solid.AnchoredSolid.Above": true, "solid.AnchoredSolid.Below": true,
	"solid.AnchoredSolid.RightOf": true, "solid.AnchoredSolid.LeftOf": true, "solid.AnchoredSolid.Behind": true, "solid.AnchoredSolid.InFrontOf": true,
	"solid.Solid.OnTopOf": true, "solid.Solid.UnderneathOf": true, "solid.Solid.LeftOf": true, "solid.Solid.RightOf": true,
	"solid.Solid.InFrontOf": true, "solid.Solid.BehindOf": true, "solid.Solid.Inside": true,
}

const (
	whyJoin   = "it joins or cuts solids, and what comes out of a boolean or a blend has no features"
	whyCopies = "it makes copies, and there is no one of anything any more"
	whyShape  = "it moves the surface from where the constructor put it"
	whySculpt = "a sculpted solid has no features"
	whyGrid   = "it samples the solid onto a grid, which has no features"
	whyIsGrid = "a grid has no features"
	whyField  = "it is a field or a mesh, with no geometry known by name"
	whyAttach = "it moves its argument, not the solid it is called on; place the part itself (OnTopOf, On) to keep its features"
)

// featureless are the ops that make a solid without features, and why.
var featureless = map[string]string{
	"solid.New": whyField, "solid.Wrap": whyField, "solid.Mesh": whyField, "solid.MeshSlow": whyField, "solid.Gyroid": whyField, "obj.ImportTriMesh": whyField,
	"solid.SmoothAdd": whyJoin, "solid.SmoothCut": whyJoin, "solid.SmoothDifference": whyJoin, "solid.SmoothIntersection": whyJoin, "solid.SmoothUnion": whyJoin, "solid.UnionAll": whyJoin,
	"obj.AddTabs": whyJoin, "obj.ChamferedCylinder": whyShape,
	"sculpt.Pull": whySculpt, "sculpt.Grid.Solid": whyGrid,

	"solid.Placement.Add": whyJoin, "solid.Placement.Union": whyJoin, "solid.Placement.Cut": whyJoin, "solid.Placement.Difference": whyJoin, "solid.Placement.Intersect": whyJoin,
	"solid.Placement.SmoothAdd": whyJoin, "solid.Placement.SmoothUnion": whyJoin, "solid.Placement.SmoothCut": whyJoin, "solid.Placement.SmoothDifference": whyJoin, "solid.Placement.SmoothIntersect": whyJoin,

	"solid.Solid.Add": whyJoin, "solid.Solid.Union": whyJoin, "solid.Solid.Cut": whyJoin, "solid.Solid.Difference": whyJoin, "solid.Solid.Intersect": whyJoin, "solid.Solid.CutPlane": whyJoin, "solid.Solid.Only": whyJoin,
	"solid.Solid.SmoothAdd": whyJoin, "solid.Solid.SmoothUnion": whyJoin, "solid.Solid.SmoothCut": whyJoin, "solid.Solid.SmoothDifference": whyJoin, "solid.Solid.SmoothIntersect": whyJoin,

	"solid.Solid.Array": whyCopies, "solid.Solid.SmoothArray": whyCopies, "solid.Solid.Multi": whyCopies, "solid.Solid.LineOf": whyCopies, "solid.Solid.Orient": whyCopies,
	"solid.Solid.RotateCopyZ": whyCopies, "solid.Solid.RotateCopyAtZ": whyCopies, "solid.Solid.RotateUnionZ": whyCopies, "solid.Solid.SmoothRotateUnionZ": whyCopies,

	"solid.Solid.Shell": whyShape, "solid.Solid.Offset": whyShape, "solid.Solid.Grow": whyShape, "solid.Solid.Shrink": whyShape, "solid.Solid.Elongate": whyShape, "solid.Solid.StraightenBelow": whyShape,
	"solid.Solid.SampleGrid": whyGrid, "solid.Solid.SampleGridBounds": whyGrid,

	"solid.Solid.AttachOnTop": whyAttach, "solid.Solid.AttachUnderneath": whyAttach, "solid.Solid.AttachLeft": whyAttach, "solid.Solid.AttachRight": whyAttach, "solid.Solid.AttachInFront": whyAttach, "solid.Solid.AttachBehind": whyAttach,
	"solid.AnchoredSolid.Attach": whyAttach, "solid.AnchoredSolid.AttachAbove": whyAttach, "solid.AnchoredSolid.AttachBelow": whyAttach, "solid.AnchoredSolid.AttachLeft": whyAttach, "solid.AnchoredSolid.AttachRight": whyAttach,
	"solid.AnchoredSolid.AttachInFront": whyAttach, "solid.AnchoredSolid.AttachBehind": whyAttach,
}

type rule int

const (
	loses  rule = iota
	makes       // a constructor: a new set
	turns       // a method of feature.Set carries the set
	moves       // the receiver was translated: Set.Moved finds by how much
	passes      // the same solid in another form: an anchor on it, a finished placement
)

var setType = reflect.TypeOf((*feature.Set)(nil))

// ruleFor says what the call named by key (callable.key) and returning out
// does to the features of its receiver, and for loses, why.
func ruleFor(key string, out reflect.Type) (rule, string) {
	if _, ok := ctors[key]; ok {
		return makes, ""
	}
	if movers[key] {
		return moves, ""
	}
	if key == "solid.Placement.Solid" || (out == anchoredT && (strings.HasPrefix(key, "solid.Solid.") || strings.HasPrefix(key, "solid.AnchoredSolid."))) {
		return passes, ""
	}
	op := key[strings.LastIndex(key, ".")+1:]
	if why, ok := featureless[key]; ok {
		return loses, op + " loses them: " + why
	}
	if name, ok := strings.CutPrefix(key, "solid.Solid."); ok {
		if _, ok := setType.MethodByName(name); ok {
			return turns, ""
		}
	}
	return loses, key + " makes something the library knows no features of; they come from the library's own constructors"
}

// feats is the feature set of one value, worked out when first asked for.
type feats struct {
	once  sync.Once
	build func() (*feature.Set, error)
	set   *feature.Set
	err   error
}

func (f *feats) get() (*feature.Set, error) {
	f.once.Do(func() {
		defer func() {
			if r := recover(); r != nil {
				f.set, f.err = nil, fmt.Errorf("%v", r)
			}
			f.build = nil
		}()
		f.set, f.err = f.build()
	})
	return f.set, f.err
}

func noFeats(why string) *feats {
	return &feats{build: func() (*feature.Set, error) { return nil, fmt.Errorf("%s", why) }}
}

// next is the features of out, which the call named by key made from a
// value with features f. args is everything the call took, the receiver of
// a method apart.
func (f *feats) next(key string, recv reflect.Value, args []reflect.Value, out reflect.Value) *feats {
	if out.Type() == gridType {
		return noFeats(whyIsGrid)
	}
	r, why := ruleFor(key, out.Type())
	if f == nil && (r == turns || r == moves || r == passes) {
		r, why = loses, "what it was made from has no features"
	}
	switch r {
	case makes:
		if recv.IsValid() {
			args = append([]reflect.Value{recv}, args...)
		}
		return &feats{build: func() (*feature.Set, error) {
			return reflect.ValueOf(ctors[key].fn).Call(args)[0].Interface().(*feature.Set), nil
		}}
	case turns:
		return &feats{build: func() (*feature.Set, error) {
			s, err := f.get()
			if err != nil {
				return nil, err
			}
			m := reflect.ValueOf(s).MethodByName(strings.TrimPrefix(key, "solid.Solid."))
			return m.Call(args)[0].Interface().(*feature.Set), nil
		}}
	case moves:
		return &feats{build: func() (*feature.Set, error) {
			s, err := f.get()
			if err != nil {
				return nil, err
			}
			if p, ok := out.Interface().(solid.Placement); ok {
				return s.Moved(p.Moved), nil
			}
			return s.Moved(out.Interface().(*solid.Solid)), nil
		}}
	case passes:
		return f
	}
	return noFeats(why)
}

// featRef is a feature a step refers to, and the solid it is on.
type featRef struct {
	F     feature.Feature
	Solid *solid.Solid
}

var featType = reflect.TypeOf(featRef{})

func (r featRef) anchored() solid.AnchoredSolid {
	return solid.AnchoredSolid{Solid: r.Solid, Point: r.F.Pos}
}

// featMember is a value written out of a feature: boss.Ring.Radius.
func featMember(f feature.Feature, name string) error {
	switch name {
	case "Pos":
	case "Dir":
		if f.Dir == v3.Zero {
			return fmt.Errorf("a %s has no direction", f.Kind)
		}
	case "Radius":
		if f.Kind != feature.Ring {
			return fmt.Errorf("a %s has no radius; only a ring has", f.Kind)
		}
	default:
		return fmt.Errorf("a feature has Pos, Dir and Radius, not %s%s", name, suggest(name, []string{"Pos", "Dir", "Radius"}))
	}
	return nil
}

// knownFeature says whether any constructor uses this name.
func knownFeature(name string) bool {
	stem := strings.TrimRight(name, "0123456789")
	for _, c := range ctors {
		for _, n := range c.names {
			if n == name || (stem != name && n == stem+"N") {
				return true
			}
		}
	}
	return false
}

// feature finds the feature called name on the value of ref, whose own
// members do not include it (noMember says so).
func (f *feats) feature(ref, name string, noMember error) (feature.Feature, error) {
	var set *feature.Set
	var err error
	if f == nil {
		err = fmt.Errorf("nothing in it came from a constructor with features")
	} else {
		set, err = f.get()
	}
	if err != nil {
		if !knownFeature(name) {
			return feature.Feature{}, noMember
		}
		return feature.Feature{}, fmt.Errorf("%s has no feature %s. %v. Use a body anchor (%s.Top), a surface anchor (a step with anchor: {on: %s, ray: ...}), or the feature on an earlier step that still has it", ref, name, err, ref, ref)
	}
	out, err := set.Lookup(name)
	if err != nil {
		return out, fmt.Errorf("%v%s", err, suggest(name, set.Names()))
	}
	return out, nil
}

// isDirection says whether a vector parameter is a direction and not a
// place, so that a feature there gives its Dir.
func isDirection(key, param string) bool {
	switch p := strings.ToLower(param); p {
	case "axis", "dir", "direction", "directions", "normal", "up":
		return true
	case "from", "to":
		return key == "solid.Solid.RotateToVector"
	case "a", "b":
		return key == "solid.RotateToVector"
	case "base":
		return key == "solid.Solid.Orient"
	}
	return false
}

// featureAnchors lists the features of a named step for Result.Anchors.
func featureAnchors(name string, step int, f *feats) []AnchorInfo {
	if f == nil {
		return nil
	}
	set, err := f.get()
	if err != nil {
		return nil
	}
	var out []AnchorInfo
	for _, n := range set.Names() {
		ft := set.At(n)
		a := AnchorInfo{Ref: name + "." + n, Step: step, Pos: ft.Pos.Add(v3.Zero), Radius: ft.Radius, Feature: string(ft.Kind)}
		if ft.Dir != v3.Zero {
			d := ft.Dir.Add(v3.Zero) // adding zero turns -0 into 0
			a.Dir = &d
		}
		out = append(out, a)
	}
	return out
}

// featureOps lists the ops with features, sorted.
func featureOps() []string {
	var out []string
	for k := range ctors {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
