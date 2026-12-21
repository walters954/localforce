# localforce architecture

localforce is a local Apex test runtime. It starts from
[Glade](https://github.com/glade-sh/glade) (Apache-2.0) and is written in Go,
Glade's language. Go was chosen because we inherit Glade's Go code base and the
independent review recommended Go over Rust:
[0001-language-go.md](decisions/0001-language-go.md).

This document brings together the research in [docs/research](research/):

- [Scope and design](research/rust-apex-runtime-scope.md) (the technical design
  file is the same document:
  [rust-apex-runtime-technical-design.md](research/rust-apex-runtime-technical-design.md))
- [Independent technical review](research/rust-apex-runtime-review.md)
- [Development pain points](research/localforce-pain-points.md)

The research file names say "rust" because the first draft proposed Rust.
They are background only. The current scope document and the review both
describe a Go runtime built on Glade, which is what this repository follows.

Glade's own package-level map is in
[GLADE_ARCHITECTURE.md](GLADE_ARCHITECTURE.md). This document covers direction:
what localforce is for, how it proves it is right, and which subsystems matter
most.

The executable entry point is `cmd/localforce`; `go build ./cmd/localforce`
produces the `localforce` binary. The Go packages under `internal/` keep
Glade's names (for example `internal/gladecli`) and the module path is still
`github.com/glade-sh/glade`.

## Goal

Run existing Apex tests offline and get the same result Salesforce would give.
The pain-point study found the hardest defects to reproduce happen at record
save: a save runs more automation than expected, test fixtures trip unrelated
validation rules, and bulk or limit behavior disappears in single-record tests.
An interpreter alone speeds up pure tests but misses those regressions. So the
target is:

1. Pure Apex tests (interpreter, standard library, exceptions).
2. Transactional tests (SOQL, DML, triggers, rollback, limits, deterministic
   async).
3. Save replay (save order, record-triggered Flow, validation rules, workflow
   re-fire), added only where oracle cases prove the behavior.

Salesforce stays the authority for deploy readiness, hosted behavior, and
anything localforce reports as unsupported.

## Principles

- **The oracle comes first.** Every behavior is checked against a result
  captured from a real Salesforce scratch org. A feature is never accepted only
  against its own tests. (Review summary item 1; scope section 4, order 0.)
- **Unsupported is never a pass.** If a test reaches behavior localforce does
  not model (a skipped automation step, unknown package behavior,
  `SeeAllData`), the result is "unsupported", not green.
- **Path not reached is different from path passed.** Report Flow and trigger
  paths that did not run separately from line coverage.
- **Determinism.** Seeded Ids, a fixed clock, and explicit ordering where the
  platform leaves order unspecified, with an optional shuffle mode to expose
  hidden order dependence.
- **Extend Glade, do not fork its subsystems.** Reuse `storage`, `dml`, `soql`,
  `vm`, `apextest`, `server` and `testreport` (see [AGENTS.md](../AGENTS.md)).

## Runtime path

```
sfdx project on disk
  -> project + metadata loader (schema, custom metadata, versioned standard objects)
  -> parser (tree-sitter Apex, CGO) -> typed tree -> semantic checks
  -> interpreter (value model: scaled Decimal, Id, case-insensitive names)
  -> save coordinator (one transaction state machine)
       -> SOQL evaluator (Salesforce semantics) over SQLite storage
       -> triggers, validation, Flow, workflow, roll-ups in platform order
       -> limits frames, async queues drained at Test.stopTest()
  -> test runner -> JSON/JUnit results, traces, coverage
```

### Parser and semantic checks

Glade's tree-sitter front end (vendored, CGO) produces the source model. The
ANTLR `apex-parser` stays an offline cross-check, not a runtime dependency.
Every unit gets a typed tree or a diagnostic.

### Interpreter and value model

The review found the hard part is not the language surface but exact value
semantics: arbitrary-precision Decimal with scale, split String equality rules,
wrapping 32/64-bit integers, a first-class 15/18-character Id, dynamic sObject
field access (including "field never selected" versus "selected and null"), and
platform-interface dispatch (`Database.Batchable`, `Queueable`, `Comparable`).
Narrow the interpreter to what real projects use and make those semantics
exact.

### Storage and SOQL

SQLite is storage only. SOQL needs its own evaluator: case-insensitive Unicode
comparison, Id handling, multi-select `INCLUDES`, date literals in the user's
time zone, formula fields evaluated on read, `ALL ROWS`, relationship and child
queries, and row counting for limits. `FOR UPDATE` must never imply realistic
locking.

### Save-order coordinator

One coordinator owns the transaction: old/new images, nested contexts, statics,
savepoints, limits, and a side-effect journal. Storage callbacks never decide
order. The coordinator follows the documented Salesforce order of execution,
including the steps the first design left out: workflow field-update re-fire of
update triggers, roll-up summary parent and grandparent saves, steps skipped on
recursive saves, partial-success retries, and Process Builder. Each executed
step is traced so a failure names the first causal validation, flow fault,
write, re-entry, rollback, or enqueue.

### Flow, formulas, validation

Build the record-triggered Flow engine from the element inventory real projects
use: before-save assignments, after-save decisions, Get/Update Records,
invocable Apex, fault connectors, a simple after-commit path. A native Go
formula evaluator covers the measured function set (`ISCHANGED`,
`PRIORVALUE`, `ISNEW`, picklist and date functions). No screen-flow renderer.

### Security

Keep record sharing, CRUD/FLS, and explicit access modes separate.
`System.runAs` changes the actor and enforces sharing, not CRUD/FLS. Enforce
`MIXED_DML_OPERATION`. Never fabricate grants for unknown metadata.

### Async and governor limits

Deterministic queues for future, queueable, batch, scheduled, flow, and
platform-event work. `Test.startTest` opens a fresh limit frame; `stopTest`
drains eligible work by job kind. Count SOQL, query rows, DML, callouts, and
enqueues at shared service boundaries across Apex and Flow. Local CPU time does
not predict Salesforce CPU time; report a deterministic work budget instead.

### Versioning

Behavior switches are keyed on each class's and flow's `apiVersion`. Glade's
support window starts at API 62; older source must be reported as blocked, not
silently run with newer semantics.

## The oracle

The oracle is how localforce knows it is right. It is local only: it uses the
developer's own `sf` login and never runs in CI. No Salesforce credentials are
stored in this repository.

```
scripts/oracle/run-oracle.sh     # local: scratch org -> deploy -> run tests -> fixture
scripts/oracle/local-check.sh    # local and CI: run in localforce -> compare to fixture
scripts/oracle/normalize.py      # sf / localforce JSON -> one normalized shape
scripts/oracle/compare.py        # fixture vs local result
examples/oracle-sample/          # sample sfdx project + oracle/expected.json
```

`run-oracle.sh` only accepts Dev Hubs on its allowlist, creates a one-day
scratch org, deploys the sample project, runs the test class, writes the
normalized result to `oracle/expected.json`, and deletes the scratch org. Raw
`sf` output goes to the git-ignored `.oracle-runs/` folder because it contains
org-specific identifiers. The committed fixture holds only outcome, exception
type, message, and failing line.

`local-check.sh` runs the same class in localforce and fails on any difference,
including a test that passes locally but fails in Salesforce. Intentional
failures are part of the sample so failure messages are compared, not only
passes.

### Growing the corpus

The research proposes a conformance layout per case:

```
conformance/<area>/<case>/
  case.apex        # anonymous Apex or a test class
  fixtures/        # minimal metadata: object, fields, trigger, flow, rule XML
  expected.json    # captured from the org
  meta.yaml        # API version, scratch-org shape, captured date, tags
```

Expected results should grow beyond pass/fail to include values emitted through
a debug marker, final record state from follow-up SOQL, `Limits.*` counters,
and normalized trace events. A live recapture produces a reviewable diff; it
never silently overwrites a fixture. Glade already has a native-capture
convention (`org.tsv` plus `native-run.md`); new localforce cases should reuse
it where it fits.

## Build order

Each step's exit criterion is "N oracle cases match", never "our own tests
pass".

| Order | Scope | Exit criterion |
|---|---|---|
| 0 | Oracle harness and unchanged Glade baseline | Positive and negative cases captured and replayed; gap matrix for unchanged Glade |
| 1 | Loader, parser, typing, pure test runner | Pure tests match exception, overload, collection, Id, field-presence, and clock fixtures |
| 2 | Transactional data, triggers, test services | Bulk saves, validation rejection, partial DML, savepoints, deterministic enqueue/drain match |
| 3 | Declarative save behavior | Ordered traces match for recursion, workflow re-fire, Flow faults, roll-up cascades |
| 4 | Conformance expansion | Security, API-version differences, async edges, package contracts; separate counts for matched, divergent, unsupported, org-only |

This repository is at order 0: the oracle harness exists with one sample class.

## What localforce will not fix

- Deploy queues, CLI polling timeouts, Metadata API transport errors, Quick
  Deploy cache misses. A client timeout is not a rejected deployment.
- Org-specific metadata problems: missing package licenses, permission
  dependencies in a target org, destructive deploys blocked by live Flow
  versions.
- Business-rule decisions. Approved examples can become fixtures; localforce
  cannot decide what the rule should be.
- Hosted services, screens, real callouts, distributed row locks, production
  CPU, and exact event delivery.

## Agent-friendly workflow

The research recommends making the repository easy for coding agents:

- One-case commands (`scripts/oracle/local-check.sh`, focused `go test -run`).
- Module boundaries sized for one task: `syntax`/`sema`/`schema`,
  `values`/`stdlib`, `store`/`soql`, `save`/`formula`/`flow`,
  `security`/`limits`/`async`/`runner`.
- Expected outputs change only with reviewed org evidence.
- Rank unexplained local passes above local failures: a local pass on an org
  failure is the worst kind of bug.

Glade's [AGENTS.md](../AGENTS.md) and [AI setup guide](AI_SETUP.md) already
follow this model.
