package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type ciMatrixRow struct {
	Name    string `yaml:"name"`
	Package string `yaml:"package"`
	Shard   *int   `yaml:"shard"`
	Shards  int    `yaml:"shards"`
}

type ciWorkflow struct {
	Jobs map[string]struct {
		Strategy struct {
			Matrix struct {
				Include []ciMatrixRow `yaml:"include"`
			} `yaml:"matrix"`
		} `yaml:"strategy"`
		Steps []struct {
			Name string `yaml:"name"`
			Run  string `yaml:"run"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

// TestCIMatrixRunsEveryPackageOnce checks that the go-test matrix in
// .github/workflows/ci.yml runs every package from `go list ./...` exactly
// once: each sharded package has shards 0..n-1, and the "remaining" row
// excludes exactly the sharded packages.
func TestCIMatrixRunsEveryPackageOnce(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var workflow ciWorkflow
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	job, ok := workflow.Jobs["go-test"]
	if !ok {
		t.Fatal("ci.yml has no go-test job")
	}
	if _, ok := workflow.Jobs["oracle-sample"]; !ok {
		t.Fatal("ci.yml has no oracle-sample job")
	}

	shards := map[string]map[int]bool{}
	counts := map[string]int{}
	remaining := 0
	for _, row := range job.Strategy.Matrix.Include {
		if row.Package == "remaining" {
			remaining++
			continue
		}
		if row.Shard == nil || row.Shards < 1 || *row.Shard < 0 || *row.Shard >= row.Shards {
			t.Errorf("row %q has shard %v of %d", row.Name, row.Shard, row.Shards)
			continue
		}
		if counts[row.Package] != 0 && counts[row.Package] != row.Shards {
			t.Errorf("%s rows disagree on the shard count (%d and %d)", row.Package, counts[row.Package], row.Shards)
		}
		counts[row.Package] = row.Shards
		if shards[row.Package] == nil {
			shards[row.Package] = map[int]bool{}
		}
		if shards[row.Package][*row.Shard] {
			t.Errorf("%s shard %d appears twice", row.Package, *row.Shard)
		}
		shards[row.Package][*row.Shard] = true
	}
	if remaining != 1 {
		t.Fatalf("go-test matrix has %d remaining rows, want 1", remaining)
	}
	var sharded []string
	for pkg, seen := range shards {
		for i := 0; i < counts[pkg]; i++ {
			if !seen[i] {
				t.Errorf("%s is missing shard %d of %d", pkg, i, counts[pkg])
			}
		}
		sharded = append(sharded, strings.TrimPrefix(pkg, "./"))
	}
	sort.Strings(sharded)

	var remainingRun string
	for _, step := range job.Steps {
		if strings.Contains(step.Run, "go list ./...") {
			remainingRun = step.Run
		}
	}
	match := regexp.MustCompile(`grep -Ev '/internal/\(([a-z/|]+)\)\$'`).FindStringSubmatch(remainingRun)
	if match == nil {
		t.Fatalf("remaining step does not exclude the sharded packages with grep -Ev '/internal/(...)$':\n%s", remainingRun)
	}
	var excluded []string
	for _, name := range strings.Split(match[1], "|") {
		excluded = append(excluded, "internal/"+name)
	}
	sort.Strings(excluded)
	if strings.Join(excluded, " ") != strings.Join(sharded, " ") {
		t.Fatalf("remaining step excludes %v, sharded rows cover %v", excluded, sharded)
	}

	cmd := exec.Command("go", "list", "./...")
	cmd.Dir = ".."
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list ./...: %v", err)
	}
	const module = "github.com/glade-sh/glade/"
	listed := map[string]bool{}
	for _, pkg := range strings.Fields(string(out)) {
		listed[strings.TrimPrefix(pkg, module)] = true
	}
	for _, pkg := range sharded {
		if !listed[pkg] {
			t.Errorf("sharded package %s is not in go list ./...", pkg)
		}
	}
}
