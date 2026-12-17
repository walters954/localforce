# License check: building localforce from Glade

Checked on 2026-12-17, before this repository was created.

## Upstream

| Item | Value |
|---|---|
| Repository | https://github.com/glade-sh/glade |
| Description | "Local Apex runtime and tooling for Salesforce teams." |
| Source commit used | `78ba4003e46da1ed4a6df0d448e00a9c72678327` (after release v0.4.3) |
| License (GitHub API `repos/glade-sh/glade/license`) | `Apache-2.0`, file `LICENSE` |
| Upstream NOTICE | Present. Names "Glade, Copyright 2026 Matt Simonis" and the Go Authors notice for `internal/stablemath`. |
| Third-party notices | `THIRD_PARTY_NOTICES.md` and per-directory licenses under `third_party/` and `internal/stablemath/` |

## Does Apache-2.0 allow a public derivative?

Yes. Section 2 grants a copyright license to "reproduce, prepare Derivative
Works of, publicly display, publicly perform, sublicense, and distribute the
Work and such Derivative Works in Source or Object form". Section 3 grants a
matching patent license.

## Conditions and how this repository meets them (Section 4)

| Condition | How it is met |
|---|---|
| 4(a) Give recipients a copy of the License | `LICENSE` is Glade's Apache-2.0 text, unchanged. |
| 4(b) Modified files carry prominent notices of change | `NOTICE` lists every added, moved, modified, and removed path. Moved Glade files say so in a header note. |
| 4(c) Keep copyright, patent, trademark, and attribution notices | All Glade source headers, `THIRD_PARTY_NOTICES.md`, `third_party/` licenses, and `internal/stablemath/LICENSE` are kept unchanged. |
| 4(d) Include the NOTICE text in a NOTICE file | `NOTICE` reproduces Glade's NOTICE in full below localforce's own lines. |
| 6. No trademark grant | The project uses its own name, localforce. Glade is named only for attribution. The README states localforce is not endorsed by the Glade project. |

## Result

The license allows a public derivative. The repository was created with fresh
history (one starting commit) that credits Glade, rather than as a GitHub fork.
