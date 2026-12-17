# localforce

Run Apex tests locally and check the result against real Salesforce.

localforce is a local Apex test runtime. It is built on
[Glade](https://github.com/glade-sh/glade), an open-source local Apex runtime
by Matt Simonis, used under the Apache License 2.0. localforce is written in
Go, like Glade ([why](docs/decisions/0001-language-go.md)).

> **Credit:** localforce is derived from [Glade](https://github.com/glade-sh/glade)
> (Copyright 2026 Matt Simonis, Apache-2.0). The runtime, parser, test runner,
> and most of this code base are Glade's work. See [NOTICE](NOTICE) and
> [docs/LICENSE_CHECK.md](docs/LICENSE_CHECK.md).

localforce is not affiliated with, sponsored by, or endorsed by Salesforce or
by the Glade project. Salesforce and Apex are trademarks of Salesforce, Inc.

## What is here

| Path | What it is |
|---|---|
| `cmd/localforce`, `internal/` | The runtime, derived from Glade (Go, CGO). `go build ./cmd/localforce` produces the `localforce` binary. Internal Go package names, the Go module path, `glade.yml` config, and `GLADE_*` environment variables are unchanged from Glade for now. |
| `examples/oracle-sample/` | A small sfdx project with a trigger, a service, and a test class. |
| `examples/oracle-sample/oracle/expected.json` | The result Salesforce gave for that test class in a scratch org. |
| `scripts/oracle/` | The oracle: record Salesforce results locally, compare localforce results to them. |
| `docs/ARCHITECTURE.md` | Where localforce is going and how it proves it is right. |
| `docs/decisions/` | Decision records. [0001-language-go.md](docs/decisions/0001-language-go.md): localforce is written in Go. |
| `docs/research/` | Background research. The Rust-era file names are historical; the language is Go. |
| `docs/GLADE_README.md` | Glade's original README. |

## Run the sample locally

Needs the Go version in `go.mod`, a C compiler, `CGO_ENABLED=1`, and Python 3.
No Salesforce login is used.

```bash
scripts/oracle/local-check.sh
```

Expected output ends with:

```
MATCH: 4 tests agree with the oracle (3 pass, 1 expected non-pass)
```

The sample has one intentional failing assertion. The check passes only when
localforce reports the same outcome, exception type, message, and line as
Salesforce did for every test method.

## Record a new oracle result (local only)

`scripts/oracle/run-oracle.sh` creates a one-day scratch org from your own
authenticated Dev Hub, deploys the sample, runs the test class, writes
`oracle/expected.json`, and deletes the scratch org. It only accepts Dev Hubs
on its allowlist and refuses to run in CI. No Salesforce credentials are stored
in this repository; raw `sf` output stays in the git-ignored `.oracle-runs/`
folder.

```bash
sf org login web --alias vc-review-de   # once, if not already logged in
scripts/oracle/run-oracle.sh
git diff examples/oracle-sample/oracle/expected.json
```

## CI

[`.github/workflows/ci.yml`](.github/workflows/ci.yml) runs local checks only:
it builds the runtime, runs the oracle comparison for the sample, runs the
oracle script unit tests, and runs `go test` for every Go package. The large
packages run in shards (`scripts/ci-shard-test.sh PACKAGE INDEX COUNT`
reproduces one locally). CI has no Salesforce access.

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE). Glade-authored
files keep their original copyright: Copyright 2026 Matt Simonis.
