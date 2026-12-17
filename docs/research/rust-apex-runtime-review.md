# Independent technical review: Rust Apex runtime design

December 16, 2026 · Review of `rust-apex-runtime-scope.md` (read as it stood at review time; an earlier draft, since revised) · A private production Salesforce repository, read-only at a fixed HEAD, `force-app` clean.

This covers technical implementation only. Cost, staffing and schedule are out of scope.

## Summary

The scope document is mostly a build-vs-buy report. Its technical design is spread across §3 (reuse), §4 (phases and the coordinator paragraph) and §5 (risks). The design calls are sound: lower tree-sitter output into a typed AST, use one transaction coordinator, use an explicit value model, report unsupported behavior as incomplete, and use Salesforce as the oracle. The main gaps:

1. **The oracle comes last.** Conformance fixtures show up in Phase 4 and in one sentence of §4. Every other phase depends on them. Without them, nothing can tell whether a phase actually works.
2. **The save pipeline is too simple.** The doc's sequence leaves out workflow field-update re-fire, roll-up summary parent/grandparent saves, skipping steps on recursive saves, partial-success retries and Process Builder. The repo uses all of these.
3. **Standard-object schema and platform side effects are missing.** The repo holds customizations for only 9 standard objects and no base standard fields. It also has nothing for implicit behavior like Opportunity stage → probability or the standard pricebook.
4. **The interpreter is scoped wider than this codebase needs.** It has no user-defined interfaces, abstract or virtual classes, or generic classes. The hard part is dynamic sObject access, platform-interface dispatch and exact Apex value semantics.
5. **SOQL is not SQL.** Case-insensitive Unicode equality, 15/18-char Ids, multi-select `INCLUDES`, date literals in the user's time zone, formula fields evaluated on read and `ALL ROWS` all need a Salesforce-semantics evaluator. SQLite is only storage.

## 1. Spot-check of repo claims

All figures re-derived with a separate comment- and string-stripping scanner (not published).

| Claim in scope doc | Re-check | Verdict |
|---|---|---|
| 263 classes, 16 triggers, 782 flow files | 263 / 16 / 782 | Matches |
| 568 record-triggered flows, 384 active (277 after, 105 before, 2 before-delete) | 568 / 384; after 128+89+60=277, before 63+22+20=105, delete 2 | Matches |
| 142 validation rules, 123 active | 142 / 123 | Matches |
| 618 formula fields, 124 roll-up summaries | 618 / 124 (out of 4,145 field files) | Matches |
| 71 custom objects | 71 `__c` out of 87 object dirs | Matches |
| 99/279 Apex units below API 62.0 | 99 (API 54.0–61.0) | Matches |
| Element counts (519 formulas, 506 decisions, 480 updates, 249 lookups, 123 actions, 91 subflows, 88 scheduled paths) | Same | Matches |
| 13 workflow files | 13 files, but they hold **34 rules (14 active), 69 field updates, 79 outbound messages, 38 alerts** | The doc leaves out the save-order effect of field updates |
| Record-triggered flows only | **3 active Process Builder** (`processType=Workflow`) flows; 520 active flows total | Not mentioned. Process Builder runs at step 13 of the save order |
| 768 test methods | A cruder regex found 718. The doc's brace-scoped scanner handles `testMethod` and split annotations, so its count is more trustworthy | Not independently confirmed |
| Sharing: 107 combined marker hits | `with sharing` 58, `without sharing` 23, `inherited sharing` 3, `System.runAs` 23, `AccessLevel.` 21, `WITH USER_MODE` 1, `WITH SECURITY_ENFORCED` 0, `stripInaccessible` 0 | Consistent; breakdown added |

Features the doc doesn't inventory, all of which change the design:

| Signal | Files | Design consequence |
|---|---:|---|
| User-defined `interface` / `abstract` / `virtual` / generic class declarations | **0** | All 15 `extends` clauses subclass `Exception`. All 37 `implements` are platform interfaces (`Batchable`, `Queueable`, `Schedulable`, `HttpCalloutMock`, `Database.Stateful`). The interpreter needs no user-level vtables or generics. |
| Dynamic sObject `get`/`put` | ~100 / 61 | Field access by string name, case-insensitive, with describe-backed typing, is core and not a later add-on. |
| `Map<Id, …>` | 62 | Id equality and hashing must normalize 15/18-char forms. |
| `Database.*(…, false)` partial success | 23 | Triggers re-fire on retry and static state persists ([Bulk DML exception handling](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_dml_bulk_exceptions.htm)). |
| `static Boolean` recursion guards | 35 | Static state must survive across trigger re-entry and partial retries, and reset between test methods. |
| `SeeAllData=true` | 13 test files | Can't run on synthetic data. Classify them up front as org-only. |
| Custom metadata records (`.md-meta.xml`) | 375 records; 14 code files and 2 flows reference `__mdt` | CMDT records are visible in tests without `SeeAllData`. Load them as read-only queryable rows. |
| Custom settings objects | 3 | `getInstance`/`getOrgDefaults` (7 files) need hierarchy resolution (org → profile → user). |
| `PermissionSetAssignment` / `UserRole` | 12 / 3 | Setup-object DML. The runtime must raise `MIXED_DML_OPERATION` where the platform does ([docs](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_dml_non_mix_sobjects.htm)), or tests will pass locally and fail in the org. |
| `Datetime.now`/`Date.today` in Apex; `TODAY()`/`NOW()` in formulas | 24 / 28; 89 / 18 formula uses | Use one injectable clock with the running user's time zone (`TimeZone` used in 21 files). |
| Multiple triggers on one object | `Account` (2), `Team__c` (2) | Order isn't guaranteed. The runtime should flag order-dependent results, not quietly pick one order. |
| Flow `triggerOrder` | 17 flows | Respect explicit order; tie-break order isn't guaranteed. |
| Flow `AsyncAfterCommit` / scheduled paths | 73 / 16 with `timeSource` | Post-commit queue, drained at `Test.stopTest()`. |
| Flow side-effect actions | outbound message 37, Slack 28, email 14, Chatter 2 | Record calls, assert on them and count them toward limits. Never send. |
| Flow `faultConnector` | 311 active flows | Fault paths are common, so DML error typing must match closely enough to route faults correctly. |
| `formulaTreatBlanksAs` | BlankAsZero 413, BlankAsBlank 10 | Blank handling is set per field, not globally. |
| Managed package `SBQQ__` | 14 code files, 8 test files, 1 trigger on `SBQQ__Quote__c` | CPQ schema isn't in source and CPQ's own triggers will never run. These tests need explicit stubs or an org-only label. |

## 2. Component-by-component critique

### 2.1 Parser: tree-sitter-sfapex vs. ANTLR apex-parser

The doc picks [tree-sitter-sfapex](https://github.com/aheber/tree-sitter-sfapex) and lowers it to a typed AST. That's a reasonable choice, and there's direct prior art: [Glade](https://github.com/glade-sh/glade) (Go) ships a vendored `glade-apex-parser` built on `go-tree-sitter` ([go.mod](https://raw.githubusercontent.com/glade-sh/glade/main/third_party/glade-apex-parser/go.mod)). aer went the other way, with a forked Go ANTLR runtime (`antlr4-go/antlr/v4 v4.13.1-octoberswimmer.5` in its [third-party licenses](https://raw.githubusercontent.com/octoberswimmer/aer-dist/main/third-party-licenses.txt)).

Gaps and risks:

- **Conformance detail lives in apex-parser.** [apex-parser](https://github.com/apex-dev-tools/apex-parser) documents behavior checked against live API 68.0, including invalid escapes, `LIKE` escape tokens, raw line breaks allowed in SOQL strings but not Apex strings, and multiline string continuation. It also keeps a [differences file](https://github.com/apex-dev-tools/apex-parser/blob/main/doc/SalesforceDifferences.md). tree-sitter grammars aim for editor tolerance, not compiler rejection. Treat apex-parser's test corpus and differences file as the spec for lexing edge cases.
- **Error recovery hides failures.** tree-sitter always produces a tree. Lowering must fail closed on any `ERROR`/`MISSING` node, and the doc already says so. Also run apex-parser (Java or npm) in CI over all 279 source units and the conformance corpus, and fail on any disagreement over parse success.
- **Embedded SOQL.** tree-sitter-sfapex has separate `apex`, `soql` and `sosl` languages. Dynamic SOQL (21 files use `Database.query`/`getQueryLocator`) must go through the same SOQL lowering as inline queries so both share one query IR.
- **ANTLR in Rust.** No supported apex-parser Rust target exists. The third-party `antlr-rust` runtime is far behind upstream. Choosing Rust effectively commits you to tree-sitter.

### 2.2 Interpreter and value model

The doc's value-model list (case-insensitive identifiers, typed nulls, exact decimal, sObject identity, reference vs. value) is right but incomplete:

- **Decimal must be arbitrary precision with scale.** Apex Decimal is "an arbitrary precision number" whose scale comes from its source: the field metadata for query results, the digits after the point for string literals ([Primitive Data Types](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/langCon_apex_primitives.htm)). `1.1` and `1.10` hash differently ([Decimal class](https://developer.salesforce.com/docs/atlas.en-us.apexref.meta/apexref/apex_methods_system_decimal.htm)). In Rust that means a `BigDecimal`-style type ([bigdecimal](https://crates.io/crates/bigdecimal)). [rust_decimal](https://docs.rs/rust_decimal) is a fixed 96-bit mantissa (28 digits), which doesn't match. aer uses [shopspring/decimal](https://github.com/shopspring/decimal), which is arbitrary precision.
- **String equality is split.** `==` on Strings is case-insensitive, while `equals()`, `Set<String>` and `Map<String, …>` keys are case-sensitive. sObject field and object names are case-insensitive everywhere. Encode these as separate operations in the IR. A global "case-insensitive" flag gets this wrong.
- **Integer/Long overflow wraps** silently, like Java. Use explicit `wrapping_*` operations; Rust's default panics in debug builds.
- **Ids** are their own type: 15/18-char comparison, key prefix → sObject type mapping, deterministic generation per object.
- **Scope cut.** The codebase has no user interfaces, abstract or virtual classes, or generics (§1). Phase 1 can drop user-level virtual dispatch and generic classes. Focus on platform-interface dispatch, exception subclass hierarchies, inner classes, statics and `Type.forName` (1 file).
- **Static state lifecycle.** Statics persist for the whole transaction (trigger re-entry, partial retries, flow → invocable Apex) and reset between test methods. Model this explicitly as transaction-scoped storage owned by the coordinator.

### 2.3 SQLite data layer and SOQL

aer uses in-memory SQLite by default, with persistent SQLite or PostgreSQL options ([server docs](https://www.octoberswimmer.com/tools/aer/docs/server-data/); `pgx` appears in its licenses). Glade uses pure-Go [modernc.org/sqlite](https://gitlab.com/cznic/sqlite) ([go.mod](https://raw.githubusercontent.com/glade-sh/glade/main/go.mod)). So SQLite is proven prior art. The design should still state where SQL stops and Salesforce semantics begin:

- **Comparison semantics.** SOQL text `=` and `LIKE` are case-insensitive for all of Unicode. SQLite's built-in `NOCASE` folds ASCII only ([SQLite collation](https://sqlite.org/datatype3.html#collation)). Register a custom collation, or evaluate predicates in Rust.
- **Formula fields are computed on read.** 618 formulas, some cross-object. `WHERE` on a formula field needs the formula engine inside the query path, so pure SQL translation fails here.
- **Multi-select picklists** (42 fields; `INCLUDES` used 60 times in formulas): `;`-delimited set semantics.
- **Date literals** (`LAST_N_DAYS:n`, `THIS_FISCAL_QUARTER`) resolve in the user's time zone using fiscal-year settings, which need an org-settings fixture.
- **Soft delete.** `ALL ROWS` (2 files), `undelete` (3) and the `IsDeleted` filter need a recycle-bin model.
- **Aggregates** (`GROUP BY` in 5 files) return `AggregateResult` with alias rules and Decimal/Integer typing.
- **`FOR UPDATE`** (3) parses and is otherwise ignored, without error.
- **Relationship projection** returns nested sObjects (`a.Owner.Name`, child subqueries as lists). A missing parent gives a null relationship, not a join failure.
- **Isolation design.** Test data volumes are tiny (dozens to hundreds of rows). A persistent (structurally shared) in-memory row store makes the `@TestSetup` snapshot, per-test reset and `Database.setSavepoint` stack O(1) clones, and each test class can run on its own thread without file I/O. SQLite savepoints work too, but per-test reset then needs `sqlite3_backup`/`deserialize` copies. Decide by benchmark, behind a storage trait, rather than committing to SQLite up front.

### 2.4 Transaction and save-order coordinator

The doc rightly says "one transaction coordinator, do not let storage callbacks decide order". Its simplified sequence leaves out steps the repo uses. The coordinator must implement the [Salesforce order of execution](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_triggers_order_of_execution.htm) as an explicit state machine:

| Step | Repo exposure | Note |
|---|---|---|
| 2: system validation (FKs, formats, max length, restricted picklists) | All DML | Error codes must match (`STRING_TOO_LONG`, `INVALID_OR_NULL_FOR_RESTRICTED_PICKLIST`). |
| 3: before-save flows | 105 active | They may only change `$Record`; no DML. |
| 4: before triggers | 16 triggers | Order of several triggers on one object isn't guaranteed. |
| 5: system and custom validation | 123 active rules | `ISCHANGED`/`PRIORVALUE`/`ISNEW` need old-value context. |
| 6: duplicate rules | 0 in source | Can be deferred; check org settings. |
| 7–8: save, after triggers | | |
| 11: workflow rules → field update → before/after **update** triggers re-fire once | 14 active rules, 69 field updates | `Trigger.old` still holds the pre-DML value. Custom validation and flows do not run again. |
| 13: Process Builder | 3 active | Order not guaranteed relative to each other. |
| 14: after-save flows | 277 active | Before API 54.0 they ran after entitlements; 15 flows are at API 49–53. |
| 16–17: roll-up summary → parent save → grandparent save | 124 roll-ups, 38 master-detail fields | Parent goes through the full save pipeline. This is a major source of cascade behavior. |
| Recursive save skips steps 9–17 | Any automation that does DML | Must be explicit in the state machine. |
| 19–20: commit, then post-commit async, email, async flow paths | 73 async-after-commit flows, 16 queueable-heavy files | In tests, everything drains at `stopTest`. |
| Partial success | 23 files | Up to three attempts; triggers re-fire; statics persist. |

Also: governor counters, the static-state store, the savepoint stack and the post-commit queue should all belong to the coordinator. Storage stays passive.

### 2.5 Flow XML, formulas and validation rules

- **Flow element scope is measurable.** Active flows use decisions, assignments, record CRUD, loops, subflows, Apex actions (42), custom errors (20), collection processors (3) and one transform. They have no screens, waits or orchestrations. Build exactly that set, and report anything else as unsupported when it is reached.
- **Entry semantics.** `doesRequireRecordChangedToMeetCriteria` (52 flows) means entry criteria must be checked against both prior and new values. `filterFormula` (75) uses the formula engine. `$Record__Prior` (35).
- **Run context.** `runInMode` (18) sets system vs. user context for flow DML and queries.
- **Bulk interviews.** Record-triggered flows run as a batch across the triggering records, which affects SOQL/DML counts. Count limits per batched element, not per record.
- **Global variables.** `$User` (38), `$Label` (17), `$Profile` (9), `$Permission` (8), `$Setup` (4), `$Organization` (4), `$UserRole` (4). Custom labels are in one checked-in labels file. Profile, role and organization values need fixtures.
- **Formula engine.** The repo uses about 45 distinct functions, mostly `ISPICKVAL`, `AND`, `ISBLANK`, `NOT`, `TEXT`, `ISCHANGED` (105), `TODAY`, `CONTAINS`, `ISNEW` (64), `INCLUDES`, `CASE`, `PRIORVALUE` (51), `CASESAFEID`, `HYPERLINK`. That set is small enough for a native evaluator driven by an inventory of the functions actually used. The doc's suggested Java sidecar running [salesforce/formula-engine](https://github.com/salesforce/formula-engine) at runtime would add a JVM process, IPC and type marshaling to every DML. It is better used offline: as a reference for parse trees and typing, and as a source of test fixtures. [Jetstream sf-formula-parser](https://github.com/jetstreamapp/sf-formula-parser) works as a second offline cross-check.
- **Formula-specific semantics.** Per-field `formulaTreatBlanksAs`. Return types (Text 282, Checkbox 95, Number 92, Currency 76, Percent 30, Date 29, DateTime 14) control rounding to the field's scale. `TEXT(picklist)` returns the API value, not the label. `TODAY()` uses the user's time zone.

### 2.6 Governor limits

The doc's position is fine: match counter ownership and reset boundaries, and treat CPU and heap as advisory. Additions:

- `Test.startTest()` opens a fresh limit context. Async work drained at `stopTest()` runs with its own async limits.
- Flow and Process Builder DML/SOQL count against the same transaction.
- In tests, `Database.executeBatch` runs one `execute` scope (default 200). Inserting more records than one scope and expecting several batches behaves differently ([Batch Apex testing](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_batch_interface.htm)).
- `Limits.*` is used in 20 files, so tests can assert on counters. Counters must be exact for SOQL, DML, rows, queueable jobs, futures and callouts.

### 2.7 Sharing, CRUD/FLS and runAs

- **`System.runAs` enforces record sharing, not user permissions or FLS** ([Using the runAs method](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_testing_tools_runas.htm)). The doc lists runAs, CRUD/FLS and user mode as separate axes, which is correct. The implementation must follow this exact rule.
- **User mode** (`AccessLevel.USER_MODE` in 21 files, `WITH USER_MODE` in 1) does enforce CRUD and FLS. That needs a permission model built from 60 profiles and 252 permission sets, plus `PermissionSetAssignment` rows (12 files insert them).
- **Record-level sharing in this org is narrow.** Sharing models are ReadWrite 36, ControlledByParent 31, Read 3, Private 2. There are no criteria-based sharing rules and no `__Share` DML. A minimal model covers it: org-wide default, owner, role hierarchy and parent-controlled access. Defer criteria-based sharing (step 18) and teams.
- **Mixed DML.** Tests use runAs to separate setup-object DML from other DML. Enforce `MIXED_DML_OPERATION`.

### 2.8 Managed package stubs

aer's [managed class mocks](https://www.octoberswimmer.com/tools/aer/docs/mock-managed-package-classes/) and Glade's package shims/contracts (`@glade/orgpackage` in [Glade Tools](https://github.com/glade-sh/glade-tools)) both model only the signatures and schema of package code; neither reproduces hidden package logic. For this repo:

- `SBQQ__` objects (CPQ) need a describe snapshot for their schema. The trigger on `SBQQ__Quote__c` is local code and will run. CPQ's own package triggers and quote calculation won't. Tests that rely on CPQ-calculated fields belong on the org lane.
- An e-signature package namespace (2 files) needs `global` class signature stubs only.
- Flow XML references actions from two contract/marketplace package namespaces. Treat them as recorded invocable stubs with declared output shapes.

### 2.9 Parity testing

The doc mentions "replayable Salesforce conformance fixtures" and puts parity hardening in the last phase. That order should be reversed (Improvement #1 below, and §5).

## 3. Ranked improvements

| # | Improvement | Rationale | Source |
|---|---|---|---|
| 1 | **Build the conformance corpus and scratch-org differential harness first.** Every phase's exit criteria then become "N corpus cases match the org". | Without an oracle, every phase passes against its own tests. The C-compiler agent project only worked once a known-good oracle (GCC) was in the loop. | [Order of execution](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_triggers_order_of_execution.htm); [Building a C compiler with parallel Claudes](https://www.anthropic.com/research/building-c-compiler) |
| 2 | **Model the full save-order state machine**, including workflow field-update re-fire, Process Builder, roll-up parent/grandparent saves, skipped steps on recursive saves and partial-success retries. | The repo has 14 active workflow rules (69 field updates), 3 active Process Builder flows, 124 roll-ups and 23 partial-success call sites. Leaving any out produces tests that pass locally and fail in the org. | [Order of execution](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_triggers_order_of_execution.htm); [Bulk DML exceptions](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_dml_bulk_exceptions.htm) |
| 3 | **Add a versioned standard-object schema and a platform-behavior catalog** from `sf sobject describe` snapshots: base fields, lengths, picklists, defaults, key prefixes, required fields. Implement standard side effects explicitly (Opportunity stage → probability/forecast category, line items → amount, standard pricebook, User/Profile/RecordType setup rows). | Source holds only 9 customized standard objects (`Account`, `Opportunity`, `Contact`, `Case`, `User`, …) and no base fields. Most tests insert standard objects first. | [Opportunity object reference](https://developer.salesforce.com/docs/atlas.en-us.object_reference.meta/object_reference/sforce_api_objects_opportunity.htm); repo scan §1 |
| 4 | **Separate SOQL semantics from storage.** Use a query IR with a Rust predicate evaluator (Unicode case folding, Id normalization, `INCLUDES`, date literals, formula fields on read, soft delete) over a storage trait. Benchmark persistent in-memory snapshots against SQLite for per-test isolation. | SQLite `NOCASE` is ASCII-only. Formula-field filters can't be expressed as stored SQL. Test datasets are tiny. | [SQLite collation](https://sqlite.org/datatype3.html#collation); [aer server data](https://www.octoberswimmer.com/tools/aer/docs/server-data/) |
| 5 | **Narrow the interpreter to what the repo uses**, and expand the value model: arbitrary-precision scaled Decimal, split String equality semantics, wrapping 32/64-bit integers, a first-class Id type, transaction-scoped statics, an injectable clock and time zone. Drop user generics and virtual dispatch from the first phases. | The repo has 0 user interfaces/abstract/virtual/generic classes, ~100 files with dynamic `get`/`put`, and 62 with `Map<Id,…>`. Decimal scale affects equality and hashing. | [Primitive types](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/langCon_apex_primitives.htm); [Decimal](https://developer.salesforce.com/docs/atlas.en-us.apexref.meta/apexref/apex_methods_system_decimal.htm) |
| 6 | **Classify org-only tests statically before running anything.** These are `SeeAllData=true` (13 files), tests that depend on CPQ internals (8 test files touch `SBQQ__`), and hosted actions. Exclude them from the reach denominator, labeled with the reason. | Stops reach numbers from counting tests that can't be meaningful locally, and gives honest denominators. | Repo scan §1; [Glade known limitations](https://glade.sh/guide/known-limitations) |
| 7 | **Build the flow engine from the measured element inventory**, with prior/new entry evaluation, `runInMode`, batched interviews for limit counting, fault connectors and recorded stubs for side-effect actions. | 311 active flows have fault connectors, 52 use "only when changed to meet criteria", and 70+ actions call Slack, outbound messages or email. | Repo scan §1; [Flow trigger docs](https://help.salesforce.com/s/articleView?id=platform.flow_concepts_trigger.htm&type=5) |
| 8 | **Native formula evaluator for the ~45 functions in use**, differential-tested offline against `salesforce/formula-engine` and the org. Don't run a JVM sidecar per DML. | Keeps the save path in one process. The function surface is small and measured. Blank handling is set per field (413 BlankAsZero vs 10 BlankAsBlank). | [formula-engine](https://github.com/salesforce/formula-engine); [sf-formula-parser](https://github.com/jetstreamapp/sf-formula-parser) |
| 9 | **CRUD/FLS from profiles and permission sets plus a minimal record-sharing model**, and the exact runAs rule (sharing only). Enforce `MIXED_DML_OPERATION`. | No criteria-based sharing rules or `__Share` DML in source. User mode (22 files) and runAs (23) are the real exposure. | [runAs](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_testing_tools_runas.htm); [Mixed DML](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_dml_non_mix_sobjects.htm) |
| 10 | **Run apex-parser as a CI cross-check of tree-sitter parse acceptance** across all source and the corpus. Fail closed on `ERROR`/`MISSING` nodes. | tree-sitter is built for editor tolerance. apex-parser records behavior checked against live API 68.0. | [apex-parser](https://github.com/apex-dev-tools/apex-parser); [tree-sitter-sfapex](https://github.com/aheber/tree-sitter-sfapex) |
| 11 | **Versioned behavior switches** keyed on each class's and flow's `apiVersion` (classes 54–68, flows 49–68). | After-save flow position changed at API 54. Other versioned behavior exists in the Apex guide. | [Order of execution, versioned note](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_triggers_order_of_execution.htm) |
| 12 | **Determinism controls.** Seeded Id generation, a fixed clock, and an optional "shuffle" mode for unspecified orders: rows without `ORDER BY`, several triggers on one object, flows without `triggerOrder`. | Exposes tests that only pass because of one particular order, which the org won't guarantee. | [Order of execution, trigger-order note](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_triggers_order_of_execution.htm) |

## 4. Is Rust the best implementation language?

### What existing runtimes and tools use

| Project | Language | Parser | Storage / numerics | Source |
|---|---|---|---|---|
| aer (commercial) | Go, inferred from its Go module attributions | Forked Go ANTLR runtime (`antlr4-go v4.13.1-octoberswimmer.5`) | `shopspring/decimal`; `pgx` (PostgreSQL option); SQLite default per docs | [third-party-licenses.txt](https://raw.githubusercontent.com/octoberswimmer/aer-dist/main/third-party-licenses.txt), [server docs](https://www.octoberswimmer.com/tools/aer/docs/server-data/) |
| Glade (Apache-2.0) | Go (CGO needed) | tree-sitter via `go-tree-sitter`, vendored `glade-apex-parser` | `modernc.org/sqlite` (pure Go) | [go.mod](https://raw.githubusercontent.com/glade-sh/glade/main/go.mod), [README](https://github.com/glade-sh/glade) |
| apexgov (MIT) | Zig | Own | In-memory CRUD/SOQL | [repo](https://github.com/soyukke/apexgov) |
| epex (no license found) | Go | ANTLR | SQLite | [repo](https://github.com/ipavlic/epex) |
| apex-ls / ApexLink | Scala (JVM + Scala.js) | apex-parser | Full type resolution, dependency analysis | [apex-ls](https://github.com/apex-dev-tools/apex-ls) |
| apex-parser | ANTLR4 grammar, shipped for Java and JS/TS | | | [apex-parser](https://github.com/apex-dev-tools/apex-parser) |
| Salesforce Apex Language Server | Java (needs a local JDK) | Internal (Jorje) | | [Java setup for VS Code](https://developer.salesforce.com/tools/vscode/en/vscode-desktop/java-setup) |
| Salesforce formula-engine | Java | Own | | [repo](https://github.com/salesforce/formula-engine) |

Every working open local runtime found is in Go or Zig. None is in Rust.

### Comparison

| Criterion | Rust | TypeScript/Node | Kotlin/JVM | Go | C# |
|---|---|---|---|---|---|
| 1. Parser and tooling reuse | tree-sitter-sfapex native crate. No supported ANTLR apex-parser target; apex-ls/formula-engine only through a subprocess. | apex-parser npm, tree-sitter-sfapex npm/WASM, soql-parser-js, sf-formula-parser. apex-ls via its Scala.js build (reduced features). | apex-parser Java, apex-ls (JVM, full type checker), formula-engine Java, all in process. Strongest reuse. | tree-sitter via go-tree-sitter (Glade). ANTLR Go target (aer forked it). **Glade's whole runtime is Apache-2.0 and reusable.** | ANTLR has a C# [target](https://github.com/antlr/antlr4/blob/master/doc/targets.md), but apex-parser's embedded actions would need porting. tree-sitter .NET bindings are community-maintained. Weakest reuse. |
| 2a. Exact decimal | `bigdecimal` crate (arbitrary precision). `rust_decimal` is fixed at 28 digits, so not a match. | No native decimal; [decimal.js](https://github.com/MikeMcl/decimal.js). Every numeric operation goes through a library object. | `java.math.BigDecimal`, the same model Apex follows (scale, `RoundingMode`). Best fit. | [shopspring/decimal](https://github.com/shopspring/decimal) or [cockroachdb/apd](https://github.com/cockroachdb/apd), both arbitrary precision. | `System.Decimal` is 128-bit with 28–29 significant digits ([docs](https://learn.microsoft.com/dotnet/api/system.decimal)); arbitrary precision needs a library. |
| 2b. Case-insensitive identifiers | Interned symbols with folded keys; straightforward. | Straightforward. | `TreeMap(String.CASE_INSENSITIVE_ORDER)`. | Straightforward. | `StringComparer.OrdinalIgnoreCase`. |
| 2c. Apex exceptions | `Result`-based unwinding; Apex `try/catch/finally` mapped to explicit control-flow values. Clean but more code. | Host exceptions map directly. | Host exceptions map directly. Closest to Apex, whose runtime is JVM-derived. | Return-value unwinding or panic/recover. Workable; aer and Glade both do it. | Host exceptions map directly. |
| 2d. Cyclic object/sObject graphs | No GC. Needs arena/handle heaps (e.g. [slotmap](https://docs.rs/slotmap)) or `Rc<RefCell>` with leak risk. Freeing the arena per test is simple, but every value access goes through handles. Most design friction. | GC | GC | GC | GC |
| 3. SQLite / in-memory DB | [rusqlite](https://github.com/rusqlite/rusqlite) is mature. Persistent collections ([im](https://docs.rs/im)) for snapshot stores. | [better-sqlite3](https://github.com/WiseLibs/better-sqlite3), built-in [`node:sqlite`](https://nodejs.org/api/sqlite.html). | sqlite-jdbc, H2 in-memory; JDBC adds overhead. | modernc (pure Go, no CGO) or mattn (CGO). | Microsoft.Data.Sqlite, mature. |
| 4. Startup, throughput, parallel classes | Native binary, ms startup, highest interpreter throughput, threads with no GC pauses. Slowest compile-edit loop of the five. | ~50–100 ms startup. JIT helps, but a tree-walking interpreter with boxed decimal values is slower. Parallelism via worker threads with no shared heap, so each worker reloads metadata. | Slow JVM cold start unless [GraalVM native-image](https://www.graalvm.org/latest/reference-manual/native-image/). Excellent warm throughput and real threads. | Native binary, fast startup, goroutines per test class, fast compile loop. | [Native AOT](https://learn.microsoft.com/dotnet/core/deploying/native-aot/) gives fast startup; good threads. |
| 5. Distribution and integration | Single static binary per platform. sf CLI plugin and VS Code extension are TS wrappers over it (the aer model). | Native to sf CLI ([oclif plugins](https://github.com/salesforcecli/plugin-template-sf)) and VS Code; tree-sitter native modules complicate installs. | Needs JRE or native-image build; Salesforce's own LSP already requires a JDK. | Single binary; TS wrapper for sf/VS Code (aer and Glade both ship this way). | Single binary with AOT; TS wrapper. |
| 6. AI coding agents | Strictest compiler feedback: flagged 53–56% of wrong first attempts in one small study, but lowest final pass rate there ([23N Labs, Oct 2026](https://23nlabs.com/research/compiler-keeps-it-honest)). Agents have built a 100k-line Rust compiler ([Anthropic](https://www.anthropic.com/research/building-c-compiler)), with code quality noted as below expert level. Borrow-checker churn around interpreter heaps. Slow builds lengthen agent loops. | Most training data, fastest loop, weaker type guarantees for numeric semantics. | Good compiler feedback (45% flagged in the same study); slower Gradle loop. | Simple language, fast builds and tests. Less type guidance (26% flagged). Glade already ships [AGENTS.md](https://github.com/glade-sh/glade/blob/main/AGENTS.md) and an [AI setup guide](https://github.com/glade-sh/glade/blob/main/docs/AI_SETUP.md). | Good feedback, less Salesforce-adjacent prior art. |

### Recommendation

**Go is the better choice on technical criteria.** Rust is viable but not the best fit here.

- **Reuse:** Go is the only language with two working Apex runtimes as prior art. One, Glade, is Apache-2.0 and can be extended rather than rewritten. aer shows Go holds up at production depth.
- **Value model:** Garbage collection removes the arena/handle design Rust needs for cyclic sObject and object graphs. Arbitrary-precision decimal libraries exist.
- **Runtime:** Startup, single-binary distribution and running test classes in parallel match Rust closely enough for this suite size (hundreds of tests, small datasets). Interpreter throughput isn't the bottleneck; automation semantics are.
- **Agents:** Fast compile and test loops and existing agent-facing repo conventions (Glade) help more than Rust's stricter compiler, given that every toolchain still accepted wrong programs at similar rates in the cited study.

Kotlin/JVM is the strongest alternative if in-process reuse of apex-ls type checking and formula-engine matters more than startup and distribution. Rust remains reasonable only if a Rust codebase is a hard requirement. In that case, keep the scope doc's choices and add the arena heap, `bigdecimal`, and offline JVM cross-checks.

### Design changes if Go is chosen instead of Rust

1. **Start from Glade.** Fork it, or contribute upstream and keep a thin layer for repo-specific behavior. Do a gap analysis of Glade against this repo's inventory (§1), with special attention to its API 62–68 window: 99 units here are below 62.
2. **Parser:** reuse Glade's tree-sitter parser (CGO) or `go-tree-sitter` directly. Keep the apex-parser CI cross-check.
3. **Value model:** drop the arena/handle heap and use ordinary pointers. Use `cockroachdb/apd` (explicit context precision and rounding) or `shopspring/decimal`, and carry scale explicitly to match Apex hashing.
4. **Storage:** `modernc.org/sqlite` for pure-Go builds, or an in-memory store with copy-on-write maps behind the same storage interface. The SOQL semantics layer (§2.3) doesn't change.
5. **Parallelism:** one goroutine per test class with its own store and static-state store. Share the parsed AST and schema as read-only.
6. **Integration:** single Go binary plus a TypeScript sf plugin and VS Code extension that run it and read JSON results.
7. **Formulas:** native Go evaluator for the measured function set. formula-engine stays an offline reference.
8. **Unchanged:** the coordinator state machine, conformance corpus, differential harness, security model and flow engine design are independent of language.

## 5. Making this buildable by AI coding agents

The main lesson from agent-built language implementations: agents make progress against a near-perfect verifier and drift without one. In Anthropic's C-compiler project, the author spent most of his time on tests, test output shaped for agents, and a known-good oracle (GCC). That oracle split one monolithic failure into many independent tasks ([Building a C compiler with parallel Claudes](https://www.anthropic.com/research/building-c-compiler)). A Salesforce org is the equivalent oracle here, and the C-compiler harness patterns carry over directly. Further prior art: [test262](https://github.com/tc39/test262) (an executable conformance suite for JS engines), [sqllogictest](https://www.sqlite.org/sqllogictest/doc/trunk/about.wiki) (differential SQL testing across engines), and apex-parser's grammar decisions checked against live API probes ([apex-parser](https://github.com/apex-dev-tools/apex-parser)).

### 5.1 Executable spec: a conformance corpus captured from an org

Layout, one directory per case:

```
conformance/
  save-order/workflow-field-update-refires-update-trigger/
    case.apex          # anonymous Apex or a test class body
    fixtures/          # minimal metadata: object, fields, trigger, flow, rule XML
    expected.json      # captured from the org
    meta.yaml          # api_version, scratch-org shape hash, captured_at, tags, oracle: org|doc
```

- **What `expected.json` records:** outcome (pass, or exception type and message), values emitted through a `System.debug('@@CASE ' + JSON.serialize(...))` marker, final record state via follow-up SOQL, `Limits.*` counters at the marker points, and **an execution trace pulled from the debug log**. Debug log events (`CODE_UNIT_STARTED` for triggers, `FLOW_START_INTERVIEW_*`, `VALIDATION_RULE`, `WF_RULE_EVAL_*`, `DML_BEGIN`) record the actual order of execution, which makes them an oracle for the coordinator. See [debug log event types](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_debugging_debug_log.htm).
- **Capture:** `sf project deploy start` for the fixtures, then `sf apex run --file case.apex --json`, or `sf apex run test --synchronous --json` for test-shaped cases, against a scratch org built from a pinned definition file. Normalize Ids, timestamps and user names before storing.
- **Seed sources:** (a) one case per row of the save-order table in §2.4. (b) Per-function formula cases from the measured function inventory, including blank-as-zero vs. blank-as-blank. (c) SOQL semantics cases (Unicode case folding, `INCLUDES`, date literals, null relationships). (d) Decimal scale and rounding. (e) Reduced versions of real repo tests.
- **Tags** (`area:soql`, `feature:partial-success`, `api:<62`) let agents pick a slice and let reports show supported/attempted counts per area.

### 5.2 Differential harness agents can run themselves

- `rt case run <path>` runs locally and diffs against `expected.json`.
- `rt case run --live <path>` re-captures from a scratch org, only when an agent believes the stored expectation is wrong. Gate this behind a flag so it can't overwrite expectations unattended.
- `rt suite --fast` runs a deterministic sample per agent (different per agent, stable for each), following the C-compiler harness.
- `rt repo-tests --diff` runs the real `force-app` tests locally and compares them with the latest org run (`sf apex run test --json`). It classifies each result as match, local-only pass, local-only fail, unsupported or org-only. Local-only passes are the top-priority bucket.
- **Output for agents:** at most a few summary lines on stdout. Full detail goes to a log file, with each failure on one line starting `FAIL <case> <reason>` so it can be grepped. Precompute per-area totals ([same source](https://www.anthropic.com/research/building-c-compiler)).
- **Narrowing failures:** when a real repo test fails, the harness reports the first trace event where local and org diverge, such as "org ran flow X before trigger Y". One big failure then becomes a single task an agent can fix.

### 5.3 Module boundaries sized for agent tasks

| Module | Narrow interface | Its own tests |
|---|---|---|
| `syntax` | `parse(src, kind) -> Cst \| ParseError` | tree-sitter corpus, apex-parser cross-check |
| `ast` | `lower(Cst) -> Ast` with spans; fails on error nodes | Golden AST snapshots per construct |
| `sema` | Symbol tables, type resolution, overloads; `resolve(Ast, SchemaView) -> TypedAst` | Diagnostic snapshots; real repo source must resolve with no errors |
| `values` | Decimal, Id, String semantics, collections | Property tests (Decimal scale/hash, Id 15/18 equality) |
| `interp` | `eval(TypedAst, Env, &mut dyn Platform)` | Pure-logic corpus cases |
| `stdlib` | One module per Apex class, generated from a signature ledger | One test file per class (Glade keeps a [stdlib ledger](https://github.com/glade-sh/glade/blob/main/docs/STDLIB_COVERAGE.md) as prior art) |
| `schema` | `SchemaView` from metadata plus describe snapshots | Snapshot tests of describe output |
| `soql` | `parse -> QueryIr`; `execute(QueryIr, &dyn Storage, &SecurityCtx)` | SOQL corpus slice |
| `store` | `Storage` trait: get/put/scan/snapshot/restore | Trait conformance tests run against every backend |
| `formula` | `eval(expr, &dyn FormulaContext) -> Value` | Per-function corpus cases |
| `flow` | `run(FlowIr, Trigger, &mut dyn DmlPort)` | Per-element corpus cases |
| `save` | Save-order state machine; owns limits, statics, savepoints, post-commit queue | Trace-equality cases from §5.1 |
| `security`, `limits`, `async` | Small traits consumed by `save`/`soql`/`interp` | Their own corpus slices |
| `runner` | Test discovery, isolation, parallelism, JSON/JUnit output | End-to-end on repo tests |

Rules: a module may depend only on the interfaces of the modules listed above it. Cross-module behavior is tested only through corpus cases. Stdlib breadth is the most parallel work. Generate one task per Apex class from the methods the repo actually calls.

### 5.4 Repo setup for agents

- **`AGENTS.md` at the root** ([agents.md](https://agents.md), read by Codex: [docs](https://developers.openai.com/codex/guides/agents-md)), with **`CLAUDE.md` importing it** for Claude Code ([best practices](https://code.claude.com/docs/en/best-practices)) and a matching Cursor rule ([Cursor rules](https://docs.cursor.com/context/rules)). Keep it short. Record only what an agent can't discover from the code: the oracle rule ("never edit `expected.json` without `--live`"), the single-test commands, the module dependency rule, and the definition of done ("corpus slice green, no new local-only passes").
- **Per-module `AGENTS.md`** pointing to that module's corpus slice and its section of the design doc.
- **Design docs and ADRs** under `docs/adr/`. One ADR per semantic decision (string equality split, Decimal scale, recursive-save skip, runAs sharing-only), each citing its Salesforce doc and the corpus cases that pin it down.
- **Fast single-test commands:** `rt case run <path>`; `cargo nextest run -p soql <name>` ([nextest](https://nexte.st)) or `go test ./soql -run <name>`.
- **Snapshot/golden tests:** [insta](https://insta.rs) (Rust) or [testscript](https://pkg.go.dev/github.com/rogpeppe/go-internal/testscript) and golden files (Go) for ASTs, diagnostics, query plans and traces.
- **Fuzzing:** [cargo-fuzz](https://rust-fuzz.github.io/book/cargo-fuzz.html) or [Go native fuzzing](https://go.dev/doc/security/fuzz) on the parser (no panics, round-trips spans), on formula parse/eval and on SOQL parsing. Also differential fuzzing of the formula evaluator against formula-engine offline.
- **Strict linting as deterministic gates:** `clippy -D warnings` or `golangci-lint`, `deny(unsafe_code)` outside FFI, formatting. Enforce them with hooks or CI rather than prose, as the Claude Code guidance suggests for rules that must always hold.
- **Progress files:** a `STATUS.md` per module listing supported, partial and unsupported features. Agents update it in the same change. (The C-compiler agents kept similar running notes.)

### 5.5 Helpful tooling

- **Metadata lookup CLI/MCP tool:** `rt meta field Account.Industry` and `rt meta flows --object Opportunity --trigger after-update` return describe data, flows and validation rules from the repo plus describe snapshots. This saves agents from grepping 4,145 field files.
- **Usage inventory:** `rt inventory stdlib|flow-elements|formula-functions` regenerates the counts in §1, so the agent working on a module knows which behavior is actually exercised.
- **Run tools exposed over MCP:** `run_case`, `run_repo_test`, `explain_divergence` (first differing trace event). Salesforce's [DX MCP server](https://github.com/salesforcecli/mcp) covers org-side operations (deploy, run tests, query) for the `--live` path.
- **Trace viewer:** `rt trace <case>` prints local and org event sequences side by side.

### 5.6 Language choice and agents (summary of §4)

- Rust gives the most precise compiler feedback, but has slower build loops and borrow-checker churn around interpreter heaps.
- Go gives fast loops, a simple language and existing agent-facing prior art (Glade), with weaker static guarantees.
- In the cited study, every toolchain still accepted roughly the same number of wrong programs ([23N Labs](https://23nlabs.com/research/compiler-keeps-it-honest)). The conformance corpus and differential harness matter more than the language.

## 6. Reusable components

| Component | Use | License |
|---|---|---|
| [Glade](https://github.com/glade-sh/glade) | Base runtime (if Go), or reference architecture and stdlib ledger | Apache-2.0 |
| [tree-sitter-sfapex](https://github.com/aheber/tree-sitter-sfapex) | Parser (Rust/Go/Node) | MIT |
| [apex-parser](https://github.com/apex-dev-tools/apex-parser) | CI parse cross-check; lexing edge-case spec | BSD-3-Clause |
| [apex-ls](https://github.com/apex-dev-tools/apex-ls) | Offline type-resolution cross-check; `test-classes --mode impacted` for test selection | See repo |
| [salesforce/formula-engine](https://github.com/salesforce/formula-engine) | Offline formula reference and differential fuzzing | BSD-3-Clause |
| [sf-formula-parser](https://github.com/jetstreamapp/sf-formula-parser) | Second formula cross-check | MIT |
| [soql-parser-js](https://github.com/jetstreamapp/soql-parser-js) | SOQL parse cross-check; corpus generation | MIT |
| Salesforce debug logs | Order-of-execution oracle for traces | n/a |

Not reusable as code: aer (commercial license), Renmy (commercial EULA), epex (no license found).
