// Package obj provides parametric helper constructors for parts you'd
// otherwise build by hand. Each helper takes a Parms struct and returns a
// ready-to-use *solid.Solid (or *shape.Shape for 2D).
//
// Index by category:
//
// Fasteners
//   - Bolt, Nut, Washer3D: hex-head or knurled bolts, matching nuts, washers
//   - HexHead3D, KnurledHead3D: bare bolt heads
//   - CounterBoredHole3D, CounterSunkHole3D: drilled holes with relief
//
// Threads
//   - ThreadedCylinder: a threaded rod by thread name. The profiles
//     (ISOThread, AcmeThread, ...) are in package shape.
//
// Enclosures and panels
//   - Panel2D, Panel3D: flat panels with corner radii and hole patterns
//   - PanelBox3D: box in three pieces, an end panel and two halves joined by tabs
//   - Standoff3D: PCB-mounting pillars with hole + chamfer
//   - EuroRackPanel3D: Eurorack synth module panels (HP × U)
//   - PanelHole3D: generic panel cutout with optional indent
//
// Mechanical
//   - Angle3D: angle bracket with chamfered root
//   - InvoluteGear: gear profile (2D, then Extrude)
//   - Pipe3D, StdPipe3D: through-bore tubing
//   - DrainCover: drain covers with optional cross-bar
//
// Storage
//   - GridfinityBase, GridfinityBody: Gridfinity-compatible bases and bodies
//
// Miscellaneous
//   - Arrow3D, BoltCircle3D: utility shapes
//   - Servo3D, ServoHorn: servo bodies and horns by name (see ServoLookup)
//
// See the API reference (https://snowbldr.github.io/fluent-sdfx/api-reference/)
// for the full list and per-helper Parms struct documentation.
package obj
