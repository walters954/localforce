# 0001. Implementation language: Go

- Status: **Accepted** (2026-12-17)
- Decision: localforce is written in Go.

## Context

The first localforce design proposed a new Apex runtime written in Rust. An
independent technical review
([rust-apex-runtime-review.md](../research/rust-apex-runtime-review.md),
section 4) compared Rust, TypeScript/Node, Kotlin/JVM, Go, and C# and
recommended Go. The revised scope
([rust-apex-runtime-scope.md](../research/rust-apex-runtime-scope.md),
section 3) followed that and proposed building on Glade.

## Decision

Use Go. Two reasons:

1. **We inherit Glade's Go code base.** Glade's parser front end, checker,
   interpreter, storage, SOQL, DML, and test runner are Apache-2.0 Go code.
   Extending them is far less work than rebuilding them in another language.
2. **The independent review recommended Go over Rust.** Garbage collection fits
   cyclic Apex object and sObject graphs without an arena or handle heap,
   arbitrary-precision decimal libraries exist, startup and single-binary
   distribution match Rust closely enough for this workload, and fast build and
   test loops help agent-driven development. Interpreter throughput is not the
   bottleneck; automation semantics are.

## Consequences

- Builds need CGO and a C compiler because Glade's tree-sitter parser uses
  them.
- The Rust-era documents in [docs/research](../research/) stay as background
  only. Their file names say "rust"; their Go recommendations are what this
  repository follows.
- No part of the code base will be rewritten into another language.
