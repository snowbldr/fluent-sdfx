# bench: description-to-geometry benchmark

Measures how well a model turns a human description into a fluent-sdfx part,
and how many turns it takes. Tasks are small parts that each
encode a way the translation has actually failed.

## Layout

```
bench/
  score/            scoring library: staged metrics, generated scorer program
  cmd/score         score one candidate package against a task
  cmd/selfcheck     validate every task (reference passes, asfailed fails)
  cmd/run           drive a model over tasks with claude -p, score, summarise
  tasks/<name>/
    task.json       metadata, thresholds, intent probes
    prompt.md       the description, in a person's words
    answers.md      hidden spec a scripted user answers from (clarify tasks)
    start/          package start: the part before the change (modify tasks)
    reference/      package reference: the intended result
    asfailed/       package asfailed: what a model built when it got it wrong
  runs/             gitignored: scorer scratch and run outputs
```

Every `start`, `reference`, `asfailed` and candidate package exports
`func Build() *solid.Solid`. Nothing else is required of them.

## Task modes

- **build**: the prompt describes a part from nothing. Candidate is aligned to
  the reference by bounding-box centre before comparison (`align: center`).
- **modify**: the prompt asks for a change to `start`. The model is given the
  start code and edits it. Frames are shared (`align: none`).
- **clarify** (`expects_question: true`, any mode): the prompt is
  underspecified on purpose, exactly as the user phrased it. The ideal first
  response is a question. `answers.md` is the hidden spec a scripted user
  answers from. The reference is what results once the answers are known.

## Scoring stages

1. **compiled**: `go vet` on the candidate package.
2. **built**: `Build()` returned a solid without panicking.
3. **bbox**: size and centre error against the reference.
4. **IoU**: both SDFs sampled on a grid over the union bounding box
   (`grid` cells along the longest axis). Also reports `missing`
   (reference volume the candidate lacks) and `extra` (candidate volume the
   reference lacks, i.e. unrequested material), both as fractions of the
   reference volume.
5. **max_dev**: approximate two-sided Hausdorff distance, from each solid's
   SDF sampled on the other's surface band. Catches small local errors that
   IoU cannot see (a 0.4 mm shortening, a missing chamfer).
6. **probes**: named points in the reference frame with an expected inside
   or outside state. These are the intent: they encode what the user was
   actually asking for, and they name the failure when they fail.
7. **mesh** (optional, `mesh_cells_per_mm > 0`): watertight, volume,
   connected-component count.

A candidate passes when IoU >= `iou_min`, max_dev <= `max_dev_mm`,
extra <= `extra_max`, every probe passes and, if enabled, the mesh is one
watertight body. Defaults: 0.97, 0.3 mm, 5 percent.

The runner adds per-task **turns to pass**, **asked a question first** (for
clarify tasks), cost and elapsed time.

## Authoring a task

1. Pick a failure worth catching. Write `prompt.md` the way a person would
   say it, about a plain part: this repo is public, so no product names, no
   quotes and no session references. If the failure was a silent
   assumption, keep the prompt as vague as people are and put
   the facts in `answers.md`; otherwise include enough numbers that the
   reference is the unique correct answer.
2. Write `reference/`. Keep parts small (under about 40 mm) so scoring takes
   seconds. Name the constants; comment the geometry.
3. Write `asfailed/`: the construction a model actually produced, or the most plausible wrong reading. This proves the metric
   discriminates.
4. Write at least eight probes. Every probe should either guard something the
   prompt asked for (and fail on `asfailed`) or guard something the prompt
   said not to change (and pass on both). Name them so a failure reads as a
   sentence: `boss1-height-kept-z4.8`.
5. Run `go run ./bench/cmd/selfcheck <name> -v`. The reference must pass with
   IoU 1.000 and every probe green; `asfailed` must fail. Tune `grid` and
   thresholds until the failure is caught by more than one stage if you can.

What the numbers mean:

- `max_dev` is a symmetric Hausdorff distance between the two voxelised
  surfaces, so its resolution is one grid cell and a reference scored
  against itself reports exactly 0. It depends only on occupancy: SDFs that
  are not true distances (twists, scale extrudes, loose CSG bounds, internal
  coincident-face membranes) cannot inflate it. A sub-cell error (a 0.15 mm
  clearance) is invisible to it; guard those with probes, which evaluate the
  exact SDF at a point, and with `extra`.
- `max_dev_sdf` is the older SDF-magnitude measure, kept for information. It
  sees sub-cell shifts but is inflated by non-Euclidean SDFs. Not a pass
  criterion.
- Volumetric stages cannot see small local features on a large part (a 1 mm
  chamfer on a 4000 mm^3 part is 0.3 percent). Probes and `max_dev` are what
  catch those; tune `iou_min` per task rather than chasing it.
- The sample lattice is offset by an irrational fraction of a cell so that
  cell centres never sit exactly on a face plane, where a coincident-face
  SDF reads exactly 0.

Categories to cover (from the findings): vocabulary, assumption, orientation,
anchor, api-trap, printability, verification, over-engineering, multi-ask.

## Running

```bash
go run ./bench/cmd/selfcheck                      # validate all tasks
go run ./bench/cmd/score -task bench/tasks/teardrop-hole -cand path/to/candidate
go run ./bench/cmd/run -model opus -tools none    # drive a model over all tasks
go run ./bench/cmd/run -model fable -tools full -tasks pill,teardrop
```

See `cmd/run` for the driver flags: model, tool condition (none: code in a
fenced block, no tools; full: the model may read, write, run Go, render and
probe inside its workspace), max turns, parallel jobs, and which reference
material (llms.txt or a skill directory) is appended to the system prompt.

## The architect condition

```bash
go run ./bench/cmd/run -model fable -tools full -architect bench/architect.md
```

With `-architect`, the run becomes two stages. The first reads the
person's description and writes a specification. The second builds from
that specification and **never sees the person's words**. Anything the
translation leaves implicit is therefore scored as a build failure rather
than quietly recovered, which is the point: it measures the translation,
not the pair.

The spec lands in `spec.md` in each task's run directory, so it can be
read and argued with. `architect_turns` is recorded separately from
`turns`, and `turns` counts both stages, so turns-to-pass stays
comparable with a single-stage run.

`-architect-model` runs the first stage on a different model from the
second, which is how you find out whether the translation needs the
expensive model or only the building does.

## What a run records about itself

Every run writes `run.json` beside `summary.json`: the model flags as
given, the tool condition, the architect prompt, the task list, the
`claude` CLI version, the fluent-sdfx commit, and start and finish
times. Because `-model opus` is an alias, each call's `modelUsage` from
the CLI is folded in too, so `architect_models` and `builder_models`
hold the resolved ids (`claude-opus-5-…`) that actually served each
stage, with the cost each incurred. The same two maps appear per task in
`result.json`, and `summary.md` prints them on its second line. A run
whose name says one model and whose `run.json` says another is a run
whose name is wrong.

## Comparing runs

```bash
go run ./bench/cmd/compare -cols "plain=baseline-fable-full,architect=arch-fable-full"
```

Each column is a label and a `+`-joined list of run directories; later
runs override earlier ones for the same task, which is how a re-run of a
single task after a harness fix replaces its original result without
redoing the rest.

## A caution about the scripted user

On a clarify task the hidden spec reaches the model through a scripted
user, which is itself a model. It has twice been the thing under test
by accident: once answering "your call" to a question the spec fully
covered, and once reporting two holes as "5 mm apart" while dropping the
spec's "in a line along the boss", which sent the architect to the wrong
axis. Before believing a clarify-task result, read the transcript and
check that the answer actually carried the spec. A harness that
under-answers measures the harness.
