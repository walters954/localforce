package cliui

import (
	"fmt"
	"io"
	"strings"

	"github.com/glade-sh/glade/internal/flagparse"
)

type HelpCommand struct {
	Name        string
	Description string
}

type FlagHelp struct {
	Name        string
	Aliases     []string
	Value       string
	Description string
}

func (f FlagHelp) Names() []string {
	return append([]string{f.Name}, f.Aliases...)
}

func (f FlagHelp) Display() string {
	name := strings.Join(f.Names(), ", ")
	if f.Value == "" {
		return name
	}
	return name + " " + f.Value
}

type SubcommandHelp struct {
	Name        string
	Description string
}

type CommandHelp struct {
	Name        string
	Description string
	Usage       []string
	Subcommands []SubcommandHelp
	Flags       []FlagHelp
	Notes       []string
	Examples    []string
}

var commandReferences = []CommandHelp{
	{
		Name:        "version",
		Description: "Print the localforce version.",
		Usage:       []string{"localforce version [--json]"},
		Flags:       []FlagHelp{{Name: "--json", Aliases: []string{"-j"}, Description: "Write version, Go runtime, OS, and architecture as JSON."}},
		Examples:    []string{"localforce version", "localforce version --json"},
	},
	{
		Name:        "update",
		Description: "Update the Glade binary and bundled assets.",
		Usage:       []string{"localforce update [--dry-run]"},
		Flags:       []FlagHelp{{Name: "--dry-run", Description: "Print the update command without running it."}},
		Notes:       []string{"Running the update command requires GLADE_UPDATE_ALLOW_SHELL=1."},
		Examples:    []string{"localforce update --dry-run", "GLADE_UPDATE_ALLOW_SHELL=1 localforce update"},
	},
	{
		Name:        "doctor",
		Description: "Print environment and project configuration status.",
		Usage:       []string{"localforce doctor [--project <root>] [--json]"},
		Flags: []FlagHelp{
			{Name: "--project", Aliases: []string{"-p"}, Value: "<root>", Description: "Project root. Defaults to current directory."},
			{Name: "--json", Aliases: []string{"-j"}, Description: "Write doctor status as JSON."},
		},
		Notes: []string{
			"Ready means Apex check and test prerequisites passed; Salesforce is not contacted.",
			"A missing LWC toolchain is an advisory for Apex and blocks LWC compilation and Lightning runtime routes.",
		},
		Examples: []string{"localforce doctor", "localforce doctor --project . --json"},
	},
	{
		Name:        "toolchain",
		Description: "Install or inspect local runtime toolchains.",
		Usage: []string{
			"localforce toolchain install [--from <glade-checkout>]",
			"localforce toolchain status [--json]",
			"localforce toolchain install dataweave [--engine-from <executable-or-directory>] [--json]",
			"localforce toolchain status dataweave [--json]",
		},
		Subcommands: []SubcommandHelp{
			{Name: "install", Description: "Install LWC assets or the opt-in DataWeave toolchain."},
			{Name: "status", Description: "Print LWC or DataWeave toolchain status."},
		},
		Flags: []FlagHelp{
			{Name: "--from", Value: "<glade-checkout>", Description: "Install from a Glade checkout. Defaults to an auto-discovered checkout."},
			{Name: "--engine-from", Value: "<executable-or-directory>", Description: "Install a trusted local DataWeave helper."},
			{Name: "--json", Aliases: []string{"-j"}, Description: "Write toolchain status or DataWeave installation result as JSON."},
		},
		Notes: []string{
			"The native DataWeave helper runs local Apex transformations after an explicit installation.",
			"The toolchain installs to the Glade data directory, normally ~/.local/share/glade.",
			"GLADE_HOME selects an active toolchain root; the shell installer also uses it as its destination.",
			"Without --from, localforce toolchain install searches the current directory and its ancestors for a checkout. Use --from <glade-checkout> to install from a checkout elsewhere.",
			"XDG_DATA_HOME overrides the base directory for the global toolchain.",
		},
		Examples: []string{"localforce toolchain status", "localforce toolchain install --from path/to/glade"},
	},
	{
		Name:        "config",
		Description: "Inspect, validate, and create glade.yml.",
		Usage:       []string{"localforce config show [--project <root>] [--json]", "localforce config validate [--project <root>]", "localforce config init [--project <root>] [--yes] [--force] [--namespace <name>] [--package-dir <path>] [--feature <name>]"},
		Subcommands: []SubcommandHelp{
			{Name: "show", Description: "Print resolved glade.yml and SFDX project settings."},
			{Name: "validate", Description: "Validate glade.yml syntax and supported keys."},
			{Name: "init", Description: "Create a glade.yml starter file."},
		},
		Flags: []FlagHelp{
			{Name: "--project", Aliases: []string{"-p"}, Value: "<root>", Description: "Project root. Defaults to current directory."},
			{Name: "--json", Aliases: []string{"-j"}, Description: "Write config show output as JSON."},
			{Name: "--yes", Aliases: []string{"-y"}, Description: "Accept inferred defaults when creating glade.yml."},
			{Name: "--force", Aliases: []string{"-f"}, Description: "Overwrite an existing glade.yml."},
			{Name: "--namespace", Aliases: []string{"-n"}, Value: "<name>", Description: "Default package namespace."},
			{Name: "--package-dir", Value: "<path>", Description: "Package directory. Repeat for more than one."},
			{Name: "--feature", Value: "<name>", Description: "Org feature. Repeat for more than one."},
		},
		Examples: []string{"localforce config show --project .", "localforce config validate --project .", "localforce config init --project . --yes"},
	},
	{
		Name:        "init",
		Description: "Create a glade.yml starter file.",
		Usage:       []string{"localforce init [--project <root>] [--yes] [--force] [--namespace <name>] [--package-dir <path>] [--feature <name>]"},
		Flags: []FlagHelp{
			{Name: "--project", Aliases: []string{"-p"}, Value: "<root>", Description: "Project root. Defaults to current directory."},
			{Name: "--yes", Aliases: []string{"-y"}, Description: "Accept inferred defaults."},
			{Name: "--force", Aliases: []string{"-f"}, Description: "Overwrite an existing glade.yml."},
			{Name: "--namespace", Aliases: []string{"-n"}, Value: "<name>", Description: "Default package namespace."},
			{Name: "--package-dir", Value: "<path>", Description: "Package directory. Repeat for more than one."},
			{Name: "--feature", Value: "<name>", Description: "Org feature. Repeat for more than one."},
		},
		Examples: []string{"localforce init --project . --yes", "localforce init --namespace pkg --package-dir force-app"},
	},
	{
		Name:        "parse",
		Description: "Parse Apex source files.",
		Usage:       []string{"localforce parse <paths...> [--json] [--progress|--progress-json|--no-progress]"},
		Flags: []FlagHelp{
			{Name: "--json", Description: "Write parsed files and diagnostics as JSON."},
			{Name: "--progress", Description: "Show progress on stderr; uses a progress bar on TTY and line output when redirected."},
			{Name: "--progress-json", Description: "Print NDJSON progress events to stderr."},
			{Name: "--no-progress", Description: "Disable progress."},
		},
		Examples: []string{"localforce parse force-app/main/default/classes/RefinementService.cls", "localforce parse force-app --progress", "localforce parse force-app --json"},
	},
	{
		Name:        "inspect",
		Description: "Inspect indexed project symbols and code intelligence.",
		Usage: []string{
			"localforce inspect symbols [--project <root>] [--kind <kind>] [--full-paths] [--json]",
			"localforce inspect graph [--project <root>] [--json]",
			"localforce inspect definition [--project <root>] --symbol <name> [--json]",
			"localforce inspect definition [--project <root>] --file <path> --line <n> --column <n> [--json]",
			"localforce inspect references [--project <root>] --symbol <name> [--include-declaration] [--json]",
		},
		Subcommands: []SubcommandHelp{
			{Name: "symbols", Description: "Print indexed Apex, trigger, and metadata symbols."},
			{Name: "graph", Description: "Print the enterprise project graph."},
			{Name: "definition", Description: "Resolve a symbol or source location to its definition."},
			{Name: "references", Description: "Print references for an Apex or schema symbol."},
		},
		Flags: []FlagHelp{
			{Name: "--progress", Description: "Show progress on stderr."},
			{Name: "--progress-json", Description: "Print NDJSON progress events to stderr."},
			{Name: "--no-progress", Aliases: []string{"--quiet"}, Description: "Disable progress."},
			{Name: "--project", Value: "<root>", Description: "Project root. Defaults to current directory."},
			{Name: "--symbol", Value: "<name>", Description: "Symbol name, such as RefinementService, RefinementService.createFileRow, or Account.Name."},
			{Name: "--file", Value: "<path>", Description: "Project-relative source file for location lookup."},
			{Name: "--line", Value: "<n>", Description: "One-based source line for location lookup."},
			{Name: "--column", Value: "<n>", Description: "One-based source column for location lookup."},
			{Name: "--kind", Value: "<kind>", Description: "Filter the inspect symbols text table by class, interface, enum, trigger, object, or sobject."},
			{Name: "--full-paths", Description: "Print absolute file paths in the inspect symbols text table."},
			{Name: "--include-declaration", Description: "Include the declaration in references output."},
			{Name: "--json", Description: "Write structured output. For inspect symbols, this includes the complete index."},
		},
		Examples: []string{
			"localforce inspect symbols --project .",
			"localforce inspect symbols --project . --kind class",
			"localforce inspect definition --project . --symbol RefinementService",
			"localforce inspect definition --project . --file force-app/main/default/classes/RefinementService.cls --line 2 --column 25",
			"localforce inspect references --project . --symbol RefinementService.createFileRow --json",
			"localforce inspect references --project . --symbol Account.Name --include-declaration",
			"localforce inspect graph --project . --json",
		},
	},
	{
		Name:        "schema",
		Description: "Load local Salesforce metadata schema.",
		Usage: []string{
			"localforce schema load [--project <root>] [--json] [--progress|--progress-json|--no-progress]",
			"localforce schema import describe --input <describe.json> [--output <schema.json>] [--project-cache <root>]",
		},
		Subcommands: []SubcommandHelp{
			{Name: "load", Description: "Load and print local schema information."},
			{Name: "import describe", Description: "Import captured Salesforce describe JSON into a local Glade schema."},
		},
		Flags: projectProgressFlags("Write schema as JSON."),
		Examples: []string{
			"localforce schema load --project .",
			"localforce schema load --project . --progress",
			"localforce schema import describe --input reports/org-describe.json --output local.schema.json --project-cache .",
		},
	},
	{
		Name:        "refactor",
		Description: "Plan and apply safe source refactors.",
		Usage: []string{
			"localforce refactor rename [--project <root>] --symbol <name> --to <name> [--dry-run|--write] [--json]",
			"localforce refactor rename [--project <root>] --file <path> --line <n> --column <n> --to <name> [--dry-run|--write] [--json]",
		},
		Subcommands: []SubcommandHelp{
			{Name: "rename", Description: "Rename an Apex or schema symbol with codeintel references."},
		},
		Flags: []FlagHelp{
			{Name: "--full", Description: "Show all file edits in the text plan."},
			{Name: "--progress", Description: "Show progress on stderr."},
			{Name: "--progress-json", Description: "Print NDJSON progress events to stderr."},
			{Name: "--no-progress", Aliases: []string{"--quiet"}, Description: "Disable progress."},
			{Name: "--project", Value: "<root>", Description: "Project root. Defaults to current directory."},
			{Name: "--symbol", Value: "<name>", Description: "Symbol name or id, such as RefinementService, RefinementService.createFileRow, or Account.Name."},
			{Name: "--file", Value: "<path>", Description: "Project-relative source file for location lookup."},
			{Name: "--line", Value: "<n>", Description: "One-based source line for location lookup."},
			{Name: "--column", Value: "<n>", Description: "One-based source column for location lookup."},
			{Name: "--to", Value: "<name>", Description: "New Apex or schema identifier."},
			{Name: "--dry-run", Description: "Plan edits without writing files. This is the default."},
			{Name: "--write", Description: "Apply the planned edits after stale-file checks."},
			{Name: "--json", Description: "Write structured output."},
		},
		Examples: []string{
			"localforce refactor rename --project . --symbol RefinementService --to FileRefinementService --dry-run --json",
			"localforce refactor rename --project . --file force-app/main/default/classes/RefinementService.cls --line 2 --column 25 --to createRefinedFileRow --dry-run",
		},
	},
	{
		Name:        "check",
		Description: "Run semantic checks over a project.",
		Usage:       []string{"localforce check [--project <root>] [--format text|json|sarif|github] [--output <path>] [--no-cache] [--cpu-profile <path>] [--mem-profile <path>] [--perf-json <path>] [--progress|--progress-json|--no-progress]"},
		Flags: append(projectProgressFlags("Write semantic result as JSON."),
			FlagHelp{Name: "--format", Value: "<mode>", Description: "Output format: text, json, sarif, or github."},
			FlagHelp{Name: "--output", Value: "<path>", Description: "Write the selected output format to a file."},
			FlagHelp{Name: "--no-cache", Description: "Bypass semantic disk and memory caching for this run."},
			FlagHelp{Name: "--cpu-profile", Value: "<path>", Description: "Write a CPU profile for this check run."},
			FlagHelp{Name: "--mem-profile", Value: "<path>", Description: "Write a heap profile after this check run."},
			FlagHelp{Name: "--perf-json", Value: "<path>", Description: "Write opt-in check performance counters as JSON."},
		),
		Examples: []string{"localforce check --project .", "localforce check --project . --format sarif --output glade.sarif", "localforce check --project . --format github"},
	},
	{
		Name:        "exec",
		Description: "Execute anonymous Apex.",
		Usage:       []string{"localforce exec [--project <root>] [--db <path>] [--dry-run] [--json] [--trace <path>] [--debug-log <path>] [--limit-mode <mode>] '<anonymous apex>'"},
		Flags: append([]FlagHelp{
			{Name: "--project", Aliases: []string{"-p"}, Value: "<root>", Description: "SFDX project root used for metadata and local org shape."},
			{Name: "--db", Value: "<path>", Description: "SQLite local org path for DB-backed anonymous Apex execution."},
			{Name: "--dry-run", Description: "Run against the selected local org and discard changes made by Apex."},
			{Name: "--json", Description: "Write VM result and trace as JSON."},
			{Name: "--debug", Description: "Serve one DAP snapshot for the run."},
			{Name: "--trace", Value: "<path>", Description: "Write trace JSON to a file."},
			{Name: "--debug-log", Value: "<summary|raw|path>", Description: "Select debug-log mode or write a Salesforce-style debug log. Use - for stdout."},
			{Name: "--log-out", Value: "<path>", Description: "Write the raw Salesforce-style debug log to a file."},
			{Name: "--limit-mode", Value: "<mode>", Description: "Governor limit mode: permissive or strict."},
		}, governorFlagHelp()...),
		Notes:    governorNotes(),
		Examples: []string{`localforce exec "System.debug('hello');"`, `localforce exec --debug-log raw --log-out reports/exec.log "System.debug('hello');"`, `localforce exec --json "Integer x = 1;"`, `localforce exec --project . --db .glade/envs/dev.sqlite "insert new Account(Name = 'Local');"`},
	},
	{
		Name:        "debug",
		Description: "Parse, profile, explain, analyze for editors, and synthesize from Salesforce debug logs.",
		Usage:       []string{"localforce debug parse --log <path> [--json]", "localforce debug profile --log <path> [--json] [--format text|markdown]", "localforce debug explain --log <path> [--project <root>] [--min-confidence <n>] [--json]", "localforce debug editor --log <path> [--project <root>] [--min-confidence <n>] [--max-candidates <n>] [--json]", "localforce debug repro --log <path> [--project <root>] [--min-confidence <n>]", "localforce debug replay --log <path> [--project <root>] [--min-confidence <n>] [--entry-index <n>] [--json]"},
		Subcommands: []SubcommandHelp{
			{Name: "parse", Description: "Parse a Salesforce debug log; always writes parsed-log JSON."},
			{Name: "profile", Description: "Profile a parsed debug log."},
			{Name: "explain", Description: "Annotate log frames with project symbols."},
			{Name: "editor", Description: "Build Apex log editor navigation, folding, symbols, hovers, and diagnostics."},
			{Name: "repro", Description: "Synthesize a local test from a debug log."},
			{Name: "replay", Description: "Build dry-run anonymous Apex for replay debugging."},
		},
		Flags: []FlagHelp{
			{Name: "--progress", Description: "Show progress on stderr."},
			{Name: "--progress-json", Description: "Print NDJSON progress events to stderr."},
			{Name: "--no-progress", Aliases: []string{"--quiet"}, Description: "Disable progress."},
			{Name: "--log", Value: "<path>", Description: "Debug log path. Use - to read from stdin."},
			{Name: "--project", Value: "<root>", Description: "Project root for explain, editor, repro, and replay."},
			{Name: "--min-confidence", Value: "<n>", Description: "Minimum confidence for explain, editor, repro, and replay."},
			{Name: "--max-candidates", Value: "<n>", Description: "Maximum source candidates for editor analysis."},
			{Name: "--entry-index", Value: "<n>", Description: "Zero-based log entry index for replay from a source-backed frame."},
			{Name: "--json", Description: "Write structured output where available."},
			{Name: "--format", Value: "<mode>", Description: "Profile output format: text or markdown."},
		},
		Notes: []string{
			"debug parse always writes parsed-log JSON on success; --json is a compatibility no-op for parse.",
			"Replay works best with Apex Code: DEBUG minimum, FINER/FINEST for METHOD_ENTRY detail.",
			"Use Database: INFO for SOQL/DML setup evidence and System: DEBUG for System.debug branch markers.",
			"Use Apex Profiling: INFO for limits, Callout: INFO for HTTP paths, Validation/Workflow: INFO when automation changes data, Visualforce: INFO only for Visualforce entry points, and NBA/Wave/other feature categories: NONE unless used.",
		},
		Examples: []string{"localforce debug profile --log apex.log", "localforce debug explain --log apex.log --project .", "localforce debug editor --log apex.log --project . --json", "localforce debug replay --log apex.log --project . --json"},
	},
	{
		Name:        "editor",
		Description: "Install and check editor integrations.",
		Usage:       []string{"localforce editor install vscode [--vsix <path>] [--editor <code|cursor|windsurf>] [--force]", "localforce editor doctor vscode [--editor <code|cursor|windsurf>] [--json]"},
		Subcommands: []SubcommandHelp{
			{Name: "install", Description: "Install an editor extension package."},
			{Name: "doctor", Description: "Check editor and glade executable paths."},
		},
		Flags: []FlagHelp{
			{Name: "--vsix", Value: "<path>", Description: "VS Code extension package. Defaults to bundled or source-checkout VSIX when available."},
			{Name: "--editor", Value: "<name>", Description: "Editor command: code, cursor, or windsurf."},
			{Name: "--force", Description: "Force extension installation."},
			{Name: "--json", Description: "Write editor doctor status as JSON."},
		},
		Examples: []string{"localforce editor doctor vscode", "localforce editor install vscode --force"},
	},
	{
		Name:        "dap",
		Description: "Run the Debug Adapter Protocol server over stdio.",
		Usage:       []string{"localforce dap [--project <root>] [--db <path>] [--dry-run]"},
		Flags: []FlagHelp{
			{Name: "--project", Value: "<root>", Description: "Default project root for launch requests."},
			{Name: "--db", Value: "<path>", Description: "SQLite local org path for DB-backed debug sessions."},
			{Name: "--dry-run", Description: "Debug against the selected local org and discard changes made by Apex."},
		},
		Examples: []string{"localforce dap --project .", "localforce dap --project . --db .glade/envs/dev.sqlite"},
	},
	{
		Name:        "test",
		Description: "Discover and run supported Apex tests.",
		Usage:       []string{"localforce test [--project <root>] [flags]", "localforce test changed [--project <root>] [--since <ref>]", "localforce test failed [--project <root>]", "localforce test serve [--project <root>] [serve flags]", "localforce test daemon status|stop [--project <root>]", "localforce test clear-cache [--project <root>]"},
		Subcommands: []SubcommandHelp{
			{Name: "changed", Description: "Run tests affected since a git ref. Defaults to HEAD."},
			{Name: "failed", Description: "Rerun tests that failed in the last run."},
			{Name: "serve", Description: "Keep the local test runtime warm over a socket."},
			{Name: "daemon", Description: "Show or stop the persistent test server."},
			{Name: "clear-cache", Description: "Remove the startup and semantic caches for a project."},
		},
		Flags: append([]FlagHelp{
			{Name: "--trace-blockers", Description: "Retain trace and profile for non-passing tests."},
			{Name: "--slow-test-ms", Value: "<n>", Description: "Retain trace and profile for tests meeting this duration in milliseconds. Defaults to 0 (disabled)."},
			{Name: "--project", Value: "<root>", Description: "Project root. Defaults to current directory."},
			{Name: "--filter", Value: "<pattern>", Description: "Run matching test classes or methods."},
			{Name: "--class", Value: "<name>", Description: "Run one exact test class."},
			{Name: "--method", Value: "<name>", Description: "Run one exact test method. Requires --class."},
			{Name: "--class-file", Value: "<path>", Description: "Read exact test class names, one per line."},
			{Name: "--shard-count", Value: "<n>", Description: "Number of deterministic class shards."},
			{Name: "--shard-index", Value: "<i>", Description: "Shard index starting at zero."},
			{Name: "--duration-history", Value: "<path>", Description: "Weight shard planning with prior class durations."},
			{Name: "--write-class-shards", Value: "<dir>", Description: "Write class shard files and exit."},
			{Name: "--read-only", Description: "Run one local test pass without project writes."},
			{Name: "--connect", Description: "Require a running test server."},
			{Name: "--no-serve", Description: "Do not auto-connect to a running test server."},
			{Name: "--no-cache", Description: "Bypass startup and semantic caches for this run."},
			{Name: "--last-failed", Description: "Rerun tests that failed in the last completed run."},
			{Name: "--ui", Description: "Open the TUI on the test board."},
			{Name: "--wizard", Description: "Print daily test loop command suggestions."},
			{Name: "--daemon", Description: "Keep index warm in process for watch loops."},
			{Name: "--json", Description: "Write JSON test results."},
			{Name: "--junit", Value: "<path>", Description: "Write JUnit XML results."},
			{Name: "--code-coverage", Description: "Record Apex code coverage per test, class and trigger."},
			{Name: "--synchronous", Description: "Report coverage as a synchronous sf run does (every trigger in every test's rows); does not change how tests run. Needs --code-coverage."},
			{Name: "--coverage-gate", Value: "<level>", Description: "Apply the RunLocalTests or RunSpecifiedTests deployment coverage rule; implies --code-coverage."},
			{Name: "--cpu-profile", Value: "<path>", Description: "Profile the local command lifetime, finalized on exit; incompatible with --connect."},
			{Name: "--mem-profile", Value: "<path>", Description: "Write a heap profile on local command exit; incompatible with --connect."},
			{Name: "--perf-json", Value: "<path>", Description: "Write performance counters for a local one-shot run."},
			{Name: "--impact-json", Value: "<path>", Description: "Write per-test dependencies for a local one-shot run."},
			{Name: "--cpu-risk", Description: "Print an advisory Salesforce CPU risk estimate to stderr; never changes results."},
			{Name: "--cpu-risk-json", Value: "<path>", Description: "Write the advisory CPU risk report as JSON."},
			{Name: "--runtime-rest-api-version", Value: "<version>", Description: "Test org REST context; does not change source API versions."},
			{Name: "--tooling-api-version", Value: "<version>", Description: "Tooling API request version for named Apex tests (50.0 through 68.0)."},
			{Name: "--trace", Value: "<path>", Description: "Write a Chrome trace JSON document for this run."},
			{Name: "--services", Value: "<path>", Description: "Validate a services.yml virtualization config."},
			{Name: "--progress", Description: "Show progress on stderr; uses a progress bar on TTY and line output when redirected."},
			{Name: "--progress-json", Description: "Print NDJSON progress events to stderr."},
			{Name: "--no-progress", Description: "Disable progress."},
			{Name: "--quiet", Description: "Alias for --no-progress."},
			{Name: "--debug", Description: "Run one DAP snapshot session after tests."},
			{Name: "--watch", Description: "Watch source files and emit NDJSON events."},
			{Name: "--watch-once", Description: "Run one watch cycle and exit."},
			{Name: "--changed-since", Value: "<ref>", Description: "Select tests affected since a git ref."},
			{Name: "--since", Value: "<ref>", Description: "Git ref for localforce test changed. Defaults to HEAD."},
			{Name: "--debounce", Value: "<dur>", Description: "Watch debounce interval. Defaults to 200ms."},
			{Name: "--watch-backend", Value: "<mode>", Description: "Watch backend: auto, native, or poll."},
			{Name: "--parallel-methods", Description: "Run test methods in parallel."},
			{Name: "--no-parallel-methods", Description: "Run methods serially within a class."},
			{Name: "--parallelism", Value: "<n>", Description: "Local worker budget. Defaults to GOMAXPROCS, or 1 with --no-parallel-methods."},
			{Name: "--test-timeout", Value: "<dur>", Description: "Per-test wall-clock cap; overrides GLADE_TEST_TIMEOUT (10m; 0 disables)."},
			{Name: "--gc-aggressive", Description: "Follow the soft memory limit; unlimited memory falls back to GOGC=50 (default limit 4 GiB)."},
			{Name: "--limit-mode", Value: "<mode>", Description: "Use strict or permissive governor limits (default strict)."},
		}, governorFlagHelp()...),
		Notes:    governorNotes(),
		Examples: []string{"localforce test serve --project .", "localforce test --project . --class RefinementServiceTest", "localforce test --project . --class RefinementServiceTest --method createsAndLabelsFileRow", "localforce test --project . --class-file tests.txt"},
	},
	{
		Name:        "tui",
		Description: "Open the terminal UI for project, test, data, and plugin workflows.",
		Usage:       []string{"localforce tui [--project <root>] [--env <name>|--db <path>] [--view <project|tests|data|plugins>] [--target-org <alias>] [--object <Object>]"},
		Flags: []FlagHelp{
			{Name: "--project", Value: "<root>", Description: "Project root. Defaults to current directory."},
			{Name: "--env", Value: "<name>", Description: "Project local data environment for the data board. Defaults to dev."},
			{Name: "--db", Value: "<path>", Description: "Explicit SQLite database path override for DB actions."},
			{Name: "--view", Value: "<name>", Description: "Initial board: project, tests, data, or plugins."},
			{Name: "--query", Value: "<soql>", Description: "Default SOQL for the data query action."},
			{Name: "--fixture", Value: "<path>", Description: "Default fixture path for the data seed action."},
			{Name: "--target-org", Value: "<alias>", Description: "Salesforce CLI target org for the data import action."},
			{Name: "--object", Value: "<Object>", Description: "Default object for the data import action."},
			{Name: "--no-ui", Description: "Validate options and print the selected TUI target without launching."},
		},
		Examples: []string{"localforce tui --project .", "localforce tui --project . --view tests", "localforce tui --project . --view data", "localforce tui --project . --env qa --view data", "localforce tui --project . --view data --target-org devhub --object Account"},
	},
	{
		Name:        "dev",
		Description: "Run the human-focused local development cockpit.",
		Usage:       []string{"localforce dev [--project <root>]", "localforce dev test [--project <root>] [--class <pattern>|--test <pattern>|--changed|--failed] [--out <runs-dir>]", "localforce dev watch [--project <root>] [--out <runs-dir>]", "localforce dev vf [--project <root>] [--port <port>|--addr <host:port>] [--ready-file <path>]", "localforce dev lwc [--project <root>] [--db <path>] [--port <port>|--addr <host:port>] [--ready-file <path>]"},
		Subcommands: []SubcommandHelp{
			{Name: "test", Description: "Run a saved human-friendly test workflow."},
			{Name: "watch", Description: "Watch and save run artifacts."},
			{Name: "vf", Description: "Preview features: Visualforce local rendering server."},
			{Name: "lwc", Description: "Preview features: LWC local shell."},
		},
		Flags: []FlagHelp{
			{Name: "--test-timeout", Value: "<dur>", Description: "Per-test wall-clock cap for test or watch. Overrides GLADE_TEST_TIMEOUT (default 10m; 0 disables)."},
			{Name: "--progress", Description: "Show progress for a one-shot test run on stderr."},
			{Name: "--progress-json", Description: "Print NDJSON progress events for a one-shot test run on stderr."},
			{Name: "--no-progress", Aliases: []string{"--quiet"}, Description: "Disable progress for a one-shot test run."},
			{Name: "--project", Value: "<root>", Description: "Project root. Defaults to current directory."},
			{Name: "--out", Value: "<runs-dir>", Description: "Run artifact directory."},
			{Name: "--all", Description: "Run all tests."},
			{Name: "--class", Value: "<pattern>", Description: "Match case-insensitive substrings of the full Class.method test name; comma-separated alternatives; ignored in watch mode."},
			{Name: "--test", Value: "<pattern>", Description: "Match case-insensitive substrings of the full Class.method test name; comma-separated alternatives; ignored in watch mode."},
			{Name: "--changed", Description: "Run tests affected since HEAD."},
			{Name: "--failed", Description: "Rerun tests from the last failed run."},
			{Name: "--watch", Description: "Watch during dev test."},
			{Name: "--watch-once", Description: "Run one watch cycle and exit."},
		},
		Examples: []string{"localforce dev --project .", "localforce dev test --project . --class refund", "localforce dev test --project . --failed"},
	},
	{
		Name:        "report",
		Description: "List saved run reports and generate enterprise reports.",
		Usage:       []string{"localforce report assess [--project <root>] [--format json|html|md] [--out <path>]", "localforce report cruft [--project <root>] [--format json|html|md] [--out <path>]", "localforce report refactor-proof [--project <root>] [--since <ref>] [--format json|html|md] [--out <path>]", "localforce report list [--runs-dir <path>]", "localforce report show latest [--runs-dir <path>] [--json]", "localforce report github latest [--runs-dir <path>]", "localforce report export latest --output <path> [--format zip|html] [--runs-dir <path>]", "localforce report clean [--runs-dir <path>] [--keep <n>]"},
		Subcommands: []SubcommandHelp{
			{Name: "assess", Description: "Generate an enterprise assessment report."},
			{Name: "cruft", Description: "Generate a conservative cruft report."},
			{Name: "refactor-proof", Description: "Generate a local proof report for a branch change."},
			{Name: "list", Description: "List saved run reports."},
			{Name: "show", Description: "Show the latest run report."},
			{Name: "github", Description: "Emit GitHub Actions annotations for the latest run."},
			{Name: "export", Description: "Export the latest report as zip or HTML."},
			{Name: "clean", Description: "Delete old run reports."},
		},
		Flags: []FlagHelp{
			{Name: "--progress", Description: "Show progress on stderr for enterprise reports."},
			{Name: "--progress-json", Description: "Print NDJSON progress events to stderr for enterprise reports."},
			{Name: "--no-progress", Aliases: []string{"--quiet"}, Description: "Disable progress."},
			{Name: "--runs-dir", Value: "<path>", Description: "Run artifact directory."},
			{Name: "--project", Value: "<root>", Description: "Project root for enterprise reports."},
			{Name: "--output", Value: "<path>", Description: "Export output path."},
			{Name: "--out", Value: "<path>", Description: "Enterprise report output path."},
			{Name: "--format", Value: "<mode>", Description: "Report format."},
			{Name: "--since", Value: "<ref>", Description: "Git ref for refactor proof."},
			{Name: "--include-metadata", Description: "Include metadata files in assessment scans."},
			{Name: "--include-tests", Description: "Include test classes in assessment pattern scans."},
			{Name: "--strict", Description: "Promote assessment diagnostics to failure findings."},
			{Name: "--trace", Value: "<path>", Description: "Trace JSON to summarize in refactor proof."},
			{Name: "--fail-on-api-break", Description: "Fail when an existing public or global Apex surface is removed or changed."},
			{Name: "--json", Description: "Write latest report metadata and results as JSON."},
			{Name: "--keep", Value: "<n>", Description: "Number of newest reports to keep. Defaults to 10."},
		},
		Examples: []string{"localforce report assess --project . --format html --out reports/glade-assessment.html", "localforce report cruft --project . --format json", "localforce report refactor-proof --project . --since origin/main --format json", "localforce report show latest --json"},
	},
	{
		Name:        "lsp",
		Description: "Run the Language Server Protocol server over stdio.",
		Usage:       []string{"localforce lsp [--project <root>] [--diagnostics-once]"},
		Flags: []FlagHelp{
			{Name: "--project", Value: "<root>", Description: "Project root. Defaults to current directory."},
			{Name: "--diagnostics-once", Description: "Write one diagnostics batch and exit."},
		},
		Examples: []string{"localforce lsp --project . --diagnostics-once"},
	},
	{
		Name:        "profile",
		Description: "Analyze Glade native trace output.",
		Usage:       []string{"localforce profile analyze <trace.json> [--json] [--format text|markdown|pprof]"},
		Subcommands: []SubcommandHelp{{Name: "analyze", Description: "Analyze a Glade native trace JSON file."}},
		Flags: []FlagHelp{
			{Name: "--json", Description: "Write profile report as JSON."},
			{Name: "--format", Value: "<mode>", Description: "Profile output format: text, markdown, or pprof."},
		},
		Examples: []string{"localforce profile analyze trace.json", "localforce profile analyze trace.json --json", "localforce profile analyze trace.json --format markdown"},
	},
	{
		Name:        "examples",
		Description: "List and inspect bundled playground examples.",
		Usage:       []string{"localforce examples [--tag <tag>]", "localforce examples show <id>", "localforce examples run <id>"},
		Flags:       []FlagHelp{{Name: "--tag", Value: "<tag>", Description: "Filter examples by tag."}},
		Notes:       []string{"Materialize a testable demo with: localforce playground --example refinement-service --once"},
		Examples:    []string{"localforce examples", "localforce examples show refinement-service", "localforce examples run refinement-service"},
	},
	{
		Name:        "explain",
		Description: "Explain Glade diagnostic codes.",
		Usage:       []string{"localforce explain <error-code>"},
		Examples:    []string{"localforce explain GLADESEMA002"},
	},
	{
		Name:        "support",
		Description: "Print commands and artifacts useful for support reports.",
		Usage:       []string{"localforce support"},
		Examples:    []string{"localforce support"},
	},
	{
		Name:        "plugins",
		Description: "Find, install, and manage Glade plugins.",
		Usage: []string{
			"localforce plugins list [--json]",
			"localforce plugins available [--progress|--progress-json|--no-progress]",
			"localforce plugins search [query] [--progress|--progress-json|--no-progress]",
			"localforce plugins info <name> [--progress|--progress-json|--no-progress]",
			"localforce plugins install <plugin-name-or-archive> [--registry <url>] [--sha256 <hash>] [--yes] [--progress|--progress-json|--no-progress]",
			"localforce plugins link --exec <plugin-executable>",
			"localforce plugins remove <plugin-name>",
			"localforce plugins which <command>",
			"localforce plugins doctor [--json] [--progress|--progress-json|--no-progress]",
			"localforce plugins lock [--include-linked]",
			"localforce plugins restore [--progress|--progress-json|--no-progress]",
		},
		Subcommands: []SubcommandHelp{
			{Name: "list", Description: "List installed plugins."},
			{Name: "available", Description: "List plugins available to install."},
			{Name: "search", Description: "Search the plugin marketplace."},
			{Name: "info", Description: "Show marketplace plugin metadata."},
			{Name: "install", Description: "Install a plugin from the marketplace, registry, URL, or archive."},
			{Name: "link", Description: "Link a local plugin executable."},
			{Name: "remove", Description: "Remove an installed plugin."},
			{Name: "which", Description: "Show the plugin that owns a command."},
			{Name: "doctor", Description: "Check installed plugins."},
			{Name: "lock", Description: "Write glade.plugins.lock.json."},
			{Name: "restore", Description: "Restore plugins from glade.plugins.lock.json."},
		},
		Flags: []FlagHelp{
			{Name: "--json", Aliases: []string{"-j"}, Description: "Write JSON for list and doctor."},
			{Name: "--registry", Value: "<url>", Description: "Use a plugin registry URL for install."},
			{Name: "--sha256", Value: "<hash>", Description: "Required for remote archive installs."},
			{Name: "--yes", Description: "Accept community or unlisted plugin trust prompts in CI."},
			{Name: "--exec", Value: "<plugin-executable>", Description: "Link a local plugin executable."},
			{Name: "--include-linked", Description: "Include locally linked plugins in the lock file."},
			{Name: "--progress", Description: "Show progress on stderr; uses a progress bar on TTY and line output when redirected."},
			{Name: "--progress-json", Description: "Print NDJSON progress events to stderr."},
			{Name: "--no-progress", Aliases: []string{"--quiet"}, Description: "Disable progress."},
		},
		Examples: []string{
			"localforce plugins available",
			"localforce plugins install @glade/compat",
			"localforce plugins install @glade/performance",
			"localforce plugins list --json",
			"localforce plugins link --exec ./glade-plugin-quality",
			"localforce plugins lock",
			"localforce plugins restore",
		},
	},
	{
		Name:        "package",
		Description: "Build, inspect, validate, diff, and capture managed package artifacts.",
		Usage: []string{
			"localforce package build --project <root> --namespace <namespace> --output <artifact> [--version <version>] [--json] [--progress|--progress-json|--no-progress]",
			"localforce package info <artifact.json> [--json]",
			"localforce package validate <artifact.json> [--json]",
			"localforce package diff <from.json> <to.json> [--json]",
			"localforce package capture --target-org <alias> --namespace <namespace> --output <artifact> [--config-snippet]",
		},
		Subcommands: []SubcommandHelp{
			{Name: "build", Description: "Build a package artifact JSON file."},
			{Name: "info", Description: "Print artifact metadata and counts."},
			{Name: "validate", Description: "Check artifact shape before publishing or installing."},
			{Name: "diff", Description: "Compare two package artifact JSON files."},
			{Name: "capture", Description: "Bridge to @glade/orgpackage for org-backed artifact capture."},
		},
		Flags: []FlagHelp{
			{Name: "--project", Value: "<root>", Description: "Project root. Defaults to current directory."},
			{Name: "--namespace", Value: "<namespace>", Description: "Managed package namespace."},
			{Name: "--output", Value: "<artifact>", Description: "Artifact JSON path."},
			{Name: "--version", Value: "<version>", Description: "Optional package version."},
			{Name: "--target-org", Value: "<alias>", Description: "Org alias passed to orgpackage capture."},
			{Name: "--config-snippet", Description: "Ask orgpackage capture to print a glade.yml dependency snippet."},
			{Name: "--json", Description: "Write structured JSON output."},
			{Name: "--progress", Description: "Show progress on stderr; uses a progress bar on TTY and line output when redirected."},
			{Name: "--progress-json", Description: "Print NDJSON progress events to stderr."},
			{Name: "--no-progress", Description: "Disable progress."},
		},
		Notes: []string{
			"`localforce package capture` requires the @glade/orgpackage plugin. Install it with `localforce plugins install @glade/orgpackage` or link a local plugin executable.",
			"Capture dispatches to `localforce orgpackage capture`; base Glade keeps artifact loading, validation, diffing, and local runtime behavior.",
		},
		Examples: []string{
			"localforce package build --project . --namespace pkg --output pkg.json --progress",
			"localforce package info pkg.json --json",
			"localforce package diff old.json new.json",
			"localforce plugins install @glade/orgpackage",
			"localforce package capture --target-org packaging --namespace pkg --output .glade/packages/pkg.glade-package.json --config-snippet",
		},
	},
	{
		Name:        "server",
		Description: "Start the local Salesforce-compatible API baseline.",
		Usage:       []string{"localforce server [--addr <host:port>] [--project <root>] [--db <path>] [--limit-mode <mode>]"},
		Flags: append([]FlagHelp{
			{Name: "--allow-public-demo", Description: "Allow access to a network-exposed disposable demo without a capability or issued credential."},
			{Name: "--progress", Description: "Show progress on stderr."},
			{Name: "--progress-json", Description: "Print NDJSON progress events to stderr."},
			{Name: "--no-progress", Aliases: []string{"--quiet"}, Description: "Disable progress."},
			{Name: "--addr", Value: "<host:port>", Description: "Bind address. Defaults to 127.0.0.1:8080. Network-reachable binds require GLADE_SERVER_PUBLIC=1."},
			{Name: "--db", Value: "<path>", Description: "Persistent local database."},
			{Name: "--project", Value: "<root>", Description: "Project root. Defaults to current directory."},
			{Name: "--limit-mode", Value: "<mode>", Description: "Governor limit mode: permissive or strict."},
		}, governorFlagHelp()...),
		Notes:    governorNotes(),
		Examples: []string{"localforce server --project .", "localforce server --db .glade/org.sqlite"},
	},
	{
		Name:        "org",
		Description: "Create, inspect, start, and authenticate local Glade org targets.",
		Usage: []string{
			"localforce org create <alias> [--project <root>] [--db <path>] [--addr <host:port>] [--json]",
			"localforce org list [--project <root>] [--json]",
			"localforce org suggest [--project <root>] [--json]",
			"localforce org status <alias> [--project <root>] [--json]",
			"localforce org start <alias> [--project <root>]",
			"localforce org auth <alias> [--project <root>] [--sf-config-dir <path>] [--print]",
			"localforce org token <alias> [--project <root>]",
		},
		Subcommands: []SubcommandHelp{
			{Name: "create", Description: "Create a local org config and initialize its SQLite database."},
			{Name: "list", Description: "List configured local orgs."},
			{Name: "suggest", Description: "Suggest org setup from project source and metadata."},
			{Name: "status", Description: "Check the local org userinfo endpoint."},
			{Name: "start", Description: "Start the local Salesforce-compatible API for an org."},
			{Name: "auth", Description: "Log the Salesforce CLI into the local org target."},
			{Name: "token", Description: "Request an access token from a running local org and write it to stdout."},
		},
		Flags: []FlagHelp{
			{Name: "--project", Value: "<root>", Description: "Project root. Defaults to current directory."},
			{Name: "--db", Value: "<path>", Description: "Persistent local database path. Defaults to .glade/orgs/<alias>.sqlite."},
			{Name: "--addr", Value: "<host:port>", Description: "Local server address. Defaults to 127.0.0.1:17911 and scans upward. Network-reachable binds require GLADE_SERVER_PUBLIC=1."},
			{Name: "--sf-config-dir", Value: "<path>", Description: "Salesforce CLI config directory for org auth."},
			{Name: "--print", Description: "Print the Salesforce CLI auth command without running it."},
			{Name: "--json", Description: "Write structured JSON output."},
		},
		Examples: []string{
			"localforce org create refinement-local",
			"localforce org create refinement-local --project /path/to/macrodata-apex",
			"localforce org create refinement-local --db .glade/orgs/refinement-local.sqlite --addr 127.0.0.1:17911",
			"localforce org start refinement-local --project .",
			"localforce org auth refinement-local --project .",
		},
	},
	{
		Name:        "playground",
		Description: "Start the local Apex playground web UI.",
		Usage: []string{
			"localforce playground [--addr <host:port>] [--workspace <id>] [--data-root <path>] [--project <root>] [--db <path>] [--open|--no-open]",
			"localforce playground --example <id> [--once|--open]",
			"localforce playground --list-examples [--project-ref <name=path>]",
			"localforce playground --wizard [--project <root>] [--examples]",
		},
		Flags: []FlagHelp{
			{Name: "--trusted-proxy", Value: "<ip>", Description: "Trust this proxy IP for client addresses used in rate limiting."},
			{Name: "--progress", Description: "Show progress on stderr."},
			{Name: "--progress-json", Description: "Print NDJSON progress events to stderr."},
			{Name: "--no-progress", Aliases: []string{"--quiet"}, Description: "Disable progress."},
			{Name: "--addr", Value: "<host:port>", Description: "Bind address. Defaults to 127.0.0.1:1789. Network-reachable binds require GLADE_SERVER_PUBLIC=1."},
			{Name: "--db", Value: "<path>", Description: "Persistent local database."},
			{Name: "--no-db", Description: "Use memory-only org state and do not write org.sqlite."},
			{Name: "--project", Value: "<root>", Description: "Attach a project to the workspace."},
			{Name: "--project-ref", Value: "<name=path>", Description: "Add a named project reference."},
			{Name: "--examples", Description: "Show bundled examples."},
			{Name: "--list-examples", Description: "Print example ids, names, file counts, and tags without serving."},
			{Name: "--example", Value: "<id>", Description: "Load a bundled example into a fresh managed scratch workspace."},
			{Name: "--reset-on-start", Description: "Clear scratch workspace and org state before serving; refuses --project."},
			{Name: "--public", Description: "Default to all interfaces on PORT (8080 when unset) unless --addr is explicit. Public serving requires GLADE_SERVER_PUBLIC=1."},
			{Name: "--run-timeout", Value: "<dur>", Description: "Anonymous Apex run timeout."},
			{Name: "--rate-per-minute", Value: "<n>", Description: "Request rate limit."},
			{Name: "--data-root", Value: "<path>", Description: "Playground data directory."},
			{Name: "--workspace", Value: "<id>", Description: "Workspace identifier."},
			{Name: "--limit-mode", Value: "<mode>", Description: "Default limit mode."},
			{Name: "--open", Description: "Open the browser."},
			{Name: "--no-open", Description: "Do not open the browser."},
			{Name: "--once", Description: "Prepare and exit without serving."},
			{Name: "--wizard", Description: "Print a ready playground command without serving."},
		},
		Examples: []string{
			"localforce playground --project . --open",
			"localforce playground --example deal-desk-discount-guard --once",
			"localforce playground --list-examples",
			"localforce playground --wizard --project . --examples",
		},
	},
	{
		Name:        "db",
		Description: "Seed, import, reset, export, inspect, query, and describe a persistent local database.",
		Usage: []string{
			"localforce db ui [--project <root>] [--env <name>|--db <path>] [--port <port>|--addr <host:port>] [--no-open]",
			"localforce db --ui [--project <root>] [--env <name>|--db <path>] [--target-org <alias>] [--object <Object>]",
			"localforce db seed [--project <root>] [--env <name>|--db <path>] [--json] [--progress|--progress-json|--no-progress] <fixture.json>",
			"localforce db seed --wizard [--project <root>] [--env <name>|--db <path>] <fixture.json>",
			"localforce db import sf [--target-org <alias>] [--project <root>] [--env <name>|--db <path>] [--object <Object>|--query <soql>] [--fields Id,Name] [--limit <n>] [--json]",
			"localforce db import sf [--target-org <alias>] --list-objects [--category all|standard|custom] [--json]",
			"localforce db reset [--project <root>] [--env <name>|--db <path>] [--json]",
			"localforce db export [--project <root>] [--env <name>|--db <path>]",
			"localforce db inspect [--project <root>] [--env <name>|--db <path>] [--json]",
			"localforce db query [--project <root>] [--env <name>|--db <path>] --json [--limit <n>] [--query-all] <soql>",
			"localforce db describe [--project <root>] [--env <name>|--db <path>] --json [ObjectName]",
		},
		Subcommands: []SubcommandHelp{
			{Name: "ui", Description: "Start the browser record manager for a project database."},
			{Name: "seed", Description: "Apply a fixture to a persistent database."},
			{Name: "import", Description: "Import selected Salesforce CLI org records into a local database."},
			{Name: "reset", Description: "Clear data from a persistent database."},
			{Name: "export", Description: "Write a fixture from a database."},
			{Name: "inspect", Description: "Print database counts."},
			{Name: "query", Description: "Run a SOQL query against local database state and write JSON."},
			{Name: "describe", Description: "Print local object describe metadata as JSON."},
		},
		Flags: []FlagHelp{
			{Name: "--allow-public-demo", Description: "Allow access to a network-exposed disposable demo without a capability or issued credential."},
			{Name: "--env", Value: "<name>", Description: "Project local data environment. Defaults to dev at .glade/envs/dev.sqlite."},
			{Name: "--db", Value: "<path>", Description: "Explicit database path override."},
			{Name: "--project", Value: "<root>", Description: "Project root for schema bootstrap."},
			{Name: "--ui", Description: "Open the TUI on the data board."},
			{Name: "--addr", Value: "<host:port>", Description: "Address for localforce db ui. Defaults to 127.0.0.1:0. Network-reachable binds require GLADE_SERVER_PUBLIC=1."},
			{Name: "--port", Value: "<port>", Description: "Port for localforce db ui on 127.0.0.1."},
			{Name: "--open", Description: "Open the browser record manager."},
			{Name: "--no-open", Description: "Start localforce db ui without opening a browser."},
			{Name: "--ready-file", Value: "<path>", Description: "Write localforce db ui readiness details as JSON."},
			{Name: "--json", Description: "Write structured JSON output."},
			{Name: "--wizard", Description: "Print a seed and inspect command pair."},
			{Name: "--limit", Value: "<n>", Description: "Limit localforce db query rows or generated Salesforce import rows. Generated imports default to 25."},
			{Name: "--query-all", Description: "Include soft-deleted rows in supported local or Salesforce import queries."},
			{Name: "--target-org", Aliases: []string{"-o"}, Value: "<alias>", Description: "Salesforce CLI target org for import."},
			{Name: "--object", Value: "<Object>", Description: "Object to import. Can be repeated."},
			{Name: "--fields", Value: "<list>", Description: "Comma-separated fields for generated import queries. Defaults to Id,Name."},
			{Name: "--query", Value: "<soql>", Description: "Raw SOQL query for Salesforce import."},
			{Name: "--list-objects", Description: "List importable Salesforce objects instead of seeding rows."},
			{Name: "--category", Value: "<name>", Description: "Object list category: all, standard, or custom."},
			{Name: "--progress", Description: "Show progress on stderr; uses a progress bar on TTY and line output when redirected."},
			{Name: "--progress-json", Description: "Print NDJSON progress events to stderr."},
			{Name: "--no-progress", Aliases: []string{"--quiet"}, Description: "Disable progress."},
		},
		Examples: []string{
			"localforce db ui --project .",
			"localforce db inspect --project .",
			"localforce db seed --wizard --project . data/file-rows.json",
			"localforce db seed --project . --progress data/file-rows.json",
			"localforce db inspect --project . --env qa",
			"localforce db import sf --target-org devhub --project . --object Account --fields Id,Name --limit 25 --json",
			"localforce db import sf --target-org devhub --list-objects --category custom --json",
			`localforce db query --project . --json "SELECT Id, Name FROM FileRow__c"`,
			"localforce db describe --project . --json FileRow__c",
		},
	},
	{
		Name:        "completion",
		Description: "Generate shell completion scripts.",
		Usage:       []string{"localforce completion bash|zsh|fish"},
		Subcommands: []SubcommandHelp{
			{Name: "bash", Description: "Write a bash completion script."},
			{Name: "zsh", Description: "Write a zsh completion script."},
			{Name: "fish", Description: "Write a fish completion script."},
		},
		Examples: []string{"localforce completion zsh > ~/.zsh/completions/_glade", "localforce completion fish > ~/.config/fish/completions/glade.fish"},
	},
	{
		Name:        "help",
		Description: "Print this help text.",
		Usage:       []string{"localforce help [command]"},
		Examples:    []string{"localforce help", "localforce help test"},
	},
}

func governorFlagHelp() []FlagHelp {
	return []FlagHelp{
		{Name: "--limit-profile", Value: "<name>", Description: "Local caps profile: default, strict-sync, strict-async, or custom."},
		{Name: "--limit-queries", Value: "<n>", Description: "Override SOQL queries cap (sync base 100)."},
		{Name: "--limit-query-rows", Value: "<n>", Description: "Override SOQL rows cap (sync base 50000)."},
		{Name: "--limit-dml-statements", Value: "<n>", Description: "Override DML statements cap (sync base 150)."},
		{Name: "--limit-dml-rows", Value: "<n>", Description: "Override DML rows cap (sync base 10000)."},
		{Name: "--limit-heap-size", Value: "<n>", Description: "Override heap bytes cap (sync base 10000000)."},
		{Name: "--limit-cpu-ms", Value: "<n>", Description: "Override estimated CPU milliseconds cap (sync base 10000)."},
		{Name: "--limit-callouts", Value: "<n>", Description: "Override callouts cap (sync base 100)."},
		{Name: "--limit-email-invocations", Value: "<n>", Description: "Override email invocations cap (sync base 10)."},
		{Name: "--limit-async-jobs", Value: "<n>", Description: "Override async jobs cap (sync base 50)."},
		{Name: "--limit-future-calls", Value: "<n>", Description: "Override future calls cap (sync base 50)."},
		{Name: "--limit-queueable-jobs", Value: "<n>", Description: "Override queueable jobs cap (sync base 50)."},
		{Name: "--limit-batch-jobs", Value: "<n>", Description: "Override batch jobs cap (sync base 5)."},
		{Name: "--limit-scheduled-jobs", Value: "<n>", Description: "Override scheduled jobs cap (sync base 100)."},
		{Name: "--limit-sosl-queries", Value: "<n>", Description: "Override SOSL queries cap (sync base 20)."},
		{Name: "--limit-query-locator-rows", Value: "<n>", Description: "Override query-locator rows cap (sync base 10000)."},
		{Name: "--limit-run-as", Value: "<n>", Description: "Override run-as counter cap (sync base 100)."},
		{Name: "--limit-savepoints", Value: "<n>", Description: "Override savepoints cap (sync base 5)."},
		{Name: "--limit-savepoint-rollbacks", Value: "<n>", Description: "Override savepoint rollbacks cap (sync base 100)."},
		{Name: "--limit-publish-immediate-dml", Value: "<n>", Description: "Override publish-immediate DML cap (sync base 150)."},
	}
}

func governorNotes() []string {
	return []string{
		"Profiles: default, strict-sync, custom (same sync base), or strict-async (200 queries, 25000000 heap bytes, 60000 CPU ms; other caps unchanged). Names are case-insensitive.",
		"With no profile or caps, retain native context-sensitive defaults. An explicit profile or any cap installs a complete local cap set; async entry preserves it and strict mode enforces its local heap cap.",
		"Choose the profile first; explicit cap flags override its values regardless of argument order. Caps are non-negative integers; zero is a zero cap, not unlimited. Mode is independent: profiles do not enable strict mode.",
		"CPU milliseconds are Glade's deterministic work estimate, not host elapsed time or native Salesforce CPU parity. The per-test wall-clock timeout is separate.",
		"These options apply to exec, test execution (including daemon/watch and test-server requests), and server execute-anonymous Apex; not test serve startup or ordinary REST data operations. Custom local caps do not establish Salesforce governor parity.",
	}
}

// GovernorHelpText shares governor flag descriptions with command references.
func GovernorHelpText() string {
	var b strings.Builder
	b.WriteString("Governor options:\n")
	for _, flag := range governorFlagHelp() {
		fmt.Fprintf(&b, "  %-38s %s\n", flag.Display(), flag.Description)
	}
	for _, note := range governorNotes() {
		fmt.Fprintf(&b, "\n  %s\n", note)
	}
	return strings.TrimSpace(b.String())
}

func projectProgressFlags(jsonDescription string) []FlagHelp {
	return []FlagHelp{
		{Name: "--project", Value: "<root>", Description: "Project root. Defaults to current directory."},
		{Name: "--json", Description: jsonDescription},
		{Name: "--progress", Description: "Show progress on stderr; uses a progress bar on TTY and line output when redirected."},
		{Name: "--progress-json", Description: "Print NDJSON progress events to stderr."},
		{Name: "--no-progress", Description: "Disable progress."},
		{Name: "--quiet", Description: "Alias for --no-progress."},
	}
}

func CommandReferences() []CommandHelp {
	out := make([]CommandHelp, len(commandReferences))
	copy(out, commandReferences)
	return out
}

func FindCommandHelp(name string) (CommandHelp, bool) {
	for _, ref := range commandReferences {
		if ref.Name == name {
			return ref, true
		}
	}
	return CommandHelp{}, false
}

func CommandNames() []string {
	names := make([]string, 0, len(commandReferences))
	for _, ref := range commandReferences {
		names = append(names, ref.Name)
	}
	return names
}

func WriteHelp(w io.Writer) error {
	if _, err := fmt.Fprintln(w, "localforce — local Apex runtime"); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "Usage:"); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "  localforce <command> [flags]"); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	if _, err := io.WriteString(w, `Global flags:
  --help, -h              Show help.
  --version               Print the version, commit, and ABI versions.
  --json, -j              Request JSON output for a command.
  --sibling-dependencies  Resolve declared dependencies from sibling projects (off by default).

`); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "Start here:"); err != nil {
		return err
	}
	for _, command := range []string{
		"localforce doctor",
		"localforce check",
		"localforce test changed --since origin/main",
		"localforce tui --project .",
		"localforce playground --examples --open",
	} {
		if _, err := fmt.Fprintln(w, "  "+command); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "Workflows:"); err != nil {
		return err
	}
	workflows := []struct {
		name string
		desc string
	}{
		{"check", "catch Apex source and metadata issues"},
		{"test", "run local Apex tests"},
		{"exec", "run anonymous Apex against local state"},
		{"debug", "parse, profile, and explain Salesforce debug logs"},
		{"server", "serve a local Salesforce-shaped REST API"},
		{"playground", "open the browser workbench"},
	}
	for _, row := range workflows {
		if _, err := fmt.Fprintf(w, "  %-11s %s\n", row.name, row.desc); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "More:"); err != nil {
		return err
	}
	for _, command := range []string{
		"localforce help workflows",
		"localforce help commands",
		"localforce examples",
		"localforce support",
		"localforce help exit-codes",
	} {
		if _, err := fmt.Fprintln(w, "  "+command); err != nil {
			return err
		}
	}
	return nil
}

func WriteCommandsHelp(w io.Writer) error {
	if _, err := fmt.Fprintln(w, "localforce commands"); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	maxName := 0
	for _, ref := range commandReferences {
		if len(ref.Name) > maxName {
			maxName = len(ref.Name)
		}
	}
	for _, ref := range commandReferences {
		if _, err := fmt.Fprintf(w, "  %-*s  %s\n", maxName, ref.Name, ref.Description); err != nil {
			return err
		}
	}
	return nil
}

func WriteWorkflowsHelp(w io.Writer) error {
	body := strings.TrimSpace(`
Workflows

Local check loop:
  localforce doctor
  localforce check
  localforce test changed --since origin/main

Local execution:
  localforce exec --project . "System.debug('local');"
  localforce db inspect --db .glade/refinement-local.sqlite

Debug logs:
  localforce exec --debug-log .glade/logs/latest.apexlog "System.debug('local');"
  localforce debug profile --log .glade/logs/latest.apexlog
  localforce debug explain --log .glade/logs/latest.apexlog --project .
  localforce debug editor --log .glade/logs/latest.apexlog --project . --json

Browser workbench:
  localforce examples
  localforce playground --examples --open
`)
	_, err := fmt.Fprintln(w, body)
	return err
}

func WriteSupportHelp(w io.Writer) error {
	body := strings.TrimSpace(`
localforce support

Diagnostics:
  localforce doctor
  localforce check --json
  localforce test --json --no-progress

Artifacts:
  localforce report show latest --json
  localforce debug profile --log <log>

Include:
  localforce version --json
  sfdx-project.json
  glade.yml
`)
	_, err := fmt.Fprintln(w, body)
	return err
}

func WriteErrorCodeHelp(w io.Writer, code string) error {
	code = strings.ToUpper(strings.TrimSpace(code))
	explanations := map[string]struct {
		title string
		why   string
		try   []string
	}{
		"GLADESEMA002": {
			title: "unknown type",
			why:   "Glade found an Apex type reference that is not present in local Apex, schema, or platform symbols.",
			try:   []string{"localforce schema load --project .", "localforce check --project ."},
		},
		"GLADESCHEMA001": {
			title: "metadata schema load failed",
			why:   "Local metadata could not be parsed into the schema Glade uses for semantic checks.",
			try:   []string{"localforce schema load --project .", "localforce check --project ."},
		},
		"GLADEPARSE000": {
			title: "Apex parse failed",
			why:   "Glade could not parse one of the Apex source files.",
			try:   []string{"localforce parse force-app/main/default/classes", "localforce check --project ."},
		},
		"GLADECLI001": {
			title: "unknown command",
			why:   "The command name was not part of the Glade CLI surface or an installed plugin.",
			try:   []string{"localforce help", "localforce help commands", "localforce plugins list"},
		},
	}
	info, ok := explanations[code]
	if !ok {
		return flagparse.UsageError(fmt.Sprintf("unknown error code %q", code))
	}
	if _, err := fmt.Fprintf(w, "%s — %s\n\n", code, info.title); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "Why:"); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "  "+info.why); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "Try:"); err != nil {
		return err
	}
	for _, step := range info.try {
		if _, err := fmt.Fprintln(w, "  "+step); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "Docs:\n  https://glade.sh/guide/errors#%s\n", strings.ToLower(code))
	return err
}

func WriteCommandHelp(w io.Writer, args []string) error {
	if len(args) == 0 {
		return WriteHelp(w)
	}
	ref, ok := FindCommandHelp(args[0])
	if !ok {
		return WriteHelp(w)
	}
	t := NewTheme(w)
	if _, err := fmt.Fprintln(w, t.Bold("localforce "+ref.Name)+" — "+ref.Description); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "Usage:"); err != nil {
		return err
	}
	for _, usage := range ref.Usage {
		if _, err := fmt.Fprintln(w, "  "+usage); err != nil {
			return err
		}
	}
	if len(ref.Subcommands) > 0 {
		if _, err := fmt.Fprintln(w); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, "Subcommands:"); err != nil {
			return err
		}
		maxName := 0
		for _, sub := range ref.Subcommands {
			if len(sub.Name) > maxName {
				maxName = len(sub.Name)
			}
		}
		for _, sub := range ref.Subcommands {
			if _, err := fmt.Fprintf(w, "  %-*s  %s\n", maxName, sub.Name, sub.Description); err != nil {
				return err
			}
		}
	}
	if len(ref.Flags) > 0 {
		if _, err := fmt.Fprintln(w); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, "Flags:"); err != nil {
			return err
		}
		maxFlag := 0
		for _, flag := range ref.Flags {
			if len(flag.Display()) > maxFlag {
				maxFlag = len(flag.Display())
			}
		}
		for _, flag := range ref.Flags {
			if _, err := fmt.Fprintf(w, "  %-*s  %s\n", maxFlag, flag.Display(), flag.Description); err != nil {
				return err
			}
		}
	}
	if ref.Name == "completion" {
		if _, err := fmt.Fprintln(w); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, "Install:"); err != nil {
			return err
		}
		for _, line := range []string{
			"bash: source <(localforce completion bash)",
			"zsh:  localforce completion zsh > ~/.zsh/completions/_glade",
			"fish: localforce completion fish > ~/.config/fish/completions/glade.fish",
		} {
			if _, err := fmt.Fprintln(w, "  "+line); err != nil {
				return err
			}
		}
	}
	if len(ref.Notes) > 0 {
		if _, err := fmt.Fprintln(w); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, "Notes:"); err != nil {
			return err
		}
		for _, note := range ref.Notes {
			if _, err := fmt.Fprintln(w, "  "+note); err != nil {
				return err
			}
		}
	}
	if len(ref.Examples) > 0 {
		if _, err := fmt.Fprintln(w); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, "Examples:"); err != nil {
			return err
		}
		for _, example := range ref.Examples {
			if _, err := fmt.Fprintln(w, "  "+example); err != nil {
				return err
			}
		}
	}
	return nil
}

func WriteExitCodesHelp(w io.Writer) error {
	body := strings.TrimSpace(`
Exit codes

  0   Command completed successfully.
  1   Command failed, including compile diagnostics and internal errors.
  2   Unknown command or invalid command-line arguments.
  3   Missing Glade configuration reported by config commands.
  100 Completed Apex test run with a failed assertion or uncaught Apex exception.

With --json, stdout contains one JSON document, including on failure.
Progress and human diagnostics go to stderr.
Compile-only and unsupported test runs return 1.
A zero-test run can return 0. Inspect selected and executed test counts.
Plugins may return their own process status.
`)
	_, err := fmt.Fprintln(w, body)
	return err
}

func WriteTestHelp(w io.Writer) error {
	body := strings.TrimSpace(`
Run local Apex tests.

Usage:
  localforce test [--project <root>] [flags]
  localforce test changed [--project <root>] [--since <ref>] [--test-timeout <dur>] [--impact-json <path>|--daemon] [--json] [progress flags]
  localforce test failed [--project <root>] [flags]
  localforce test serve [--project <root>] [serve flags]
  localforce test daemon status|stop [--project <root>]
  localforce test clear-cache [--project <root>]

Cache control:
  clear-cache removes the project-local startup and semantic caches.

Common flags:
  --project <root>          Project root. Defaults to current directory.
  --filter <pattern>        Run matching test classes or methods.
  --class <name>            Run one exact test class.
  --method <name>           Run one exact test method. Requires --class.
  --class-file <path>       Read exact test class names, one per line.
  --shard-count <n>         Select one deterministic class shard.
  --shard-index <i>         Shard index to run, starting at 0.
  --duration-history <path> Weight shard planning with prior class durations.
  --write-class-shards <dir> Write class shard files and exit.
  --connect                 Require a running test server (see serve).
  --no-serve                Do not auto-connect to a running test server.
  --read-only               Run one local test pass without project writes; incompatible with UI, wizard, debug, watch, daemon, connect, and shard generation.
  --no-cache                Bypass startup and semantic caches for this run.
  --last-failed             Rerun tests that failed in the last completed run.
  --ui                      Open the TUI on the test board.
  --wizard                  Print daily test loop command suggestions.
  --daemon                  Keep index warm in-process for --watch loops.
  --json                    Write JSON test results.
  --junit <path>            Write JUnit XML results.
  --code-coverage           Record Apex code coverage per test, class and trigger.
  --synchronous             Report coverage as sf apex run test --synchronous does:
                           every trigger is listed in the run and in each test's rows.
                           It does not change how tests run. Needs --code-coverage.
  --coverage-gate <level>   Apply the RunLocalTests or RunSpecifiedTests deployment
                           coverage rule; implies --code-coverage. A failed gate fails the run.
  --cpu-profile <path>      Profile the local command lifetime (including watch/daemon); finalized on exit.
  --mem-profile <path>      Write a heap profile on local command exit (including watch/daemon).
                           CPU/heap profiles are incompatible with explicit --connect.
  --perf-json <path>        Write opt-in performance counters for this local one-shot run.
  --impact-json <path>      Write per-test execution dependencies and shared inputs (local one-shot).
  --cpu-risk                Print an advisory Salesforce CPU risk estimate to stderr (local one-shot).
  --cpu-risk-json <path>    Write the advisory CPU risk report as JSON.
  --trace <path>            Write a Chrome trace JSON document for this run.
  --trace-blockers         Retain trace and profile for non-passing tests.
  --slow-test-ms <n>       Retain trace and profile for tests meeting this duration in milliseconds (default 0, disabled).
  --services <path>         Validate a services.yml virtualization config.
  --progress                Show progress on stderr; uses a progress bar on TTY and line output when redirected.
  --progress-json           Print NDJSON progress events to stderr.
  --no-progress, --quiet    Disable progress.
  --debug                   Run one DAP snapshot session after tests.
  --watch                   Watch source files and emit NDJSON events.
  --watch-once              Run one watch cycle and exit.
  --changed-since <ref>     Select tests affected since a git ref.
  --since <ref>             Git ref for localforce test changed (default HEAD).
  --debounce <dur>          Watch debounce interval (default 200ms).
  --watch-backend <mode>    Watch backend: auto, native, or poll.
  --parallel-methods        Run test methods in parallel (default).
  --no-parallel-methods     Force serial method execution within a class.
  --parallelism <n>         Local worker budget (default GOMAXPROCS, or 1 with --no-parallel-methods).
  --test-timeout <dur>      Per-test wall-clock cap; overrides GLADE_TEST_TIMEOUT (default 10m; 0 disables).
  --runtime-rest-api-version <version>
                           Test org REST context (default 68.0), independent of source API versions.
  --tooling-api-version <version>
                           Tooling API request version for named Apex tests (50.0 through 68.0).
  --gc-aggressive           Follow the soft memory limit instead of heap growth;
                           unlimited memory falls back to GOGC=50 (default limit 4 GiB).
  --limit-mode <mode>       Use strict or permissive governor limits (default strict).

`) + "\n\n" + GovernorHelpText() + "\n\n" + strings.TrimSpace(`
Serve flags:
  --project <root>          Project root. Defaults to current directory.
  --socket <path>           Server socket (default .glade/test/serve.sock).
  --watch, --no-watch       Enable or disable watching (default enabled).
  --warm, --no-warm         Enable or disable startup warmup (default enabled).
  Clients discover only the standard project socket; --socket does not change client discovery.

Examples:
  localforce test --project . --class RefinementServiceTest
  localforce test --project . --class RefinementServiceTest --method createsAndLabelsFileRow
  localforce test --project . --class-file tests.txt
  localforce test --project . --shard-count 2 --shard-index 0
`)
	_, err := fmt.Fprintln(w, body)
	return err
}
