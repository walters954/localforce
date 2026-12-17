# Research (background only)

These documents shaped localforce's design. They are background, not the
current plan; see [../ARCHITECTURE.md](../ARCHITECTURE.md) for that. The
language is decided: Go ([../decisions/0001-language-go.md](../decisions/0001-language-go.md)).

| File | What it is |
|---|---|
| [rust-apex-runtime-scope.md](rust-apex-runtime-scope.md) | Scope and technical design. The first draft proposed Rust; this revision proposes Go on Glade. |
| [rust-apex-runtime-technical-design.md](rust-apex-runtime-technical-design.md) | Same content as the scope document (the two source files were identical at copy time). |
| [rust-apex-runtime-review.md](rust-apex-runtime-review.md) | Independent technical review. Section 4 recommends Go over Rust. |
| [localforce-pain-points.md](localforce-pain-points.md) | Salesforce development pain points from a private production repository's history. |

## What was changed for this public copy

The research was done against a private production Salesforce repository.
Before publishing, these were removed or generalized: links to the private
repository, CI run IDs, commit hashes, local agent session and thread IDs,
local file paths, vendor and internal team names in class, flow, and package
names, and business details such as pay and payment terms. PR numbers remain
as plain-text labels only. Source-inventory counts were kept because they
explain the design choices.

Public third-party projects (other Apex runtimes, parsers, and libraries) are
named and cited on purpose, since comparing them is part of the research. This
folder is an exception to the third-party-names rule in
[AGENTS.md](../../AGENTS.md).
