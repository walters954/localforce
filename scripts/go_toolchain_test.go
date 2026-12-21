package scripts

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestGoToolchainPins(t *testing.T) {
	const version = "1.27.5"
	for _, route := range []struct {
		path string
		want string
	}{
		{"go.mod", "\ngo " + version + "\n"},
		{"docs/AI_SETUP.md", "Go `" + version + "`"},
	} {
		t.Run(route.path, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("..", route.path))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), route.want) {
				t.Errorf("%s must pin %q", route.path, route.want)
			}
		})
	}
	t.Run("Dockerfile image digest", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join("..", "Dockerfile"))
		if err != nil {
			t.Fatal(err)
		}
		want := regexp.MustCompile(`(?m)^FROM golang:` + regexp.QuoteMeta(version) + `@sha256:[0-9a-f]{64} AS build$`)
		if !want.Match(data) {
			t.Errorf("Dockerfile must pin the Go build image %s by digest", version)
		}
		if !regexp.MustCompile(`(?m)^FROM debian:[^\s@]+@sha256:[0-9a-f]{64}$`).Match(data) {
			t.Error("Dockerfile must pin the Debian runtime image by digest")
		}
	})
	t.Run("workflows", func(t *testing.T) {
		workflows, err := filepath.Glob(filepath.Join("..", ".github", "workflows", "*.y*ml"))
		if err != nil {
			t.Fatal(err)
		}
		if len(workflows) == 0 {
			t.Fatal("no workflow files found")
		}
		for _, workflow := range workflows {
			data, err := os.ReadFile(workflow)
			if err != nil {
				t.Fatal(err)
			}
			if setups, pins := workflowGoToolchainPins(string(data)); setups != pins {
				t.Errorf("%s: %d setup-go steps, %d pin the Go toolchain", workflow, setups, pins)
			}
			for _, pin := range regexp.MustCompile(`(?m)^\s+go-version: "([^"]+)"`).FindAllStringSubmatch(string(data), -1) {
				if pin[1] != version {
					t.Errorf("%s: Go version = %s, want %s", workflow, pin[1], version)
				}
			}
		}
	})
}

// TestGoToolchainWorkflowAndCacheRoutesMatchModule checks that every setup-go
// step in this repository's workflows takes its toolchain from go.mod, or pins
// the same patch version, and that any cache key naming a Go version names
// the module's version.
func TestGoToolchainWorkflowAndCacheRoutesMatchModule(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	match := regexp.MustCompile(`(?m)^go (\d+\.\d+\.\d+)$`).FindStringSubmatch(string(data))
	if len(match) != 2 {
		t.Fatal("module must pin a Go patch version")
	}
	version := match[1]
	workflows, err := filepath.Glob(filepath.Join("..", ".github", "workflows", "*.y*ml"))
	if err != nil {
		t.Fatal(err)
	}
	goPin := regexp.MustCompile(`(?m)^\s+go-version: ["']?([\d.]+)`)
	cachePin := regexp.MustCompile(`go-(?:mod|build)-[^\n]*\b(1\.\d+\.\d+)\b`)
	setups := 0
	for _, workflow := range workflows {
		data, err := os.ReadFile(workflow)
		if err != nil {
			t.Fatal(err)
		}
		n, pins := workflowGoToolchainPins(string(data))
		if n != pins {
			t.Errorf("%s: %d setup-go steps, %d pin the Go toolchain", workflow, n, pins)
		}
		setups += n
		for _, pin := range goPin.FindAllStringSubmatch(string(data), -1) {
			if pin[1] != version {
				t.Errorf("%s toolchain = %s, module = %s", workflow, pin[1], version)
			}
		}
		for _, pin := range cachePin.FindAllStringSubmatch(string(data), -1) {
			if pin[1] != version {
				t.Errorf("%s cache toolchain = %s, module = %s", workflow, pin[1], version)
			}
		}
	}
	if setups == 0 {
		t.Fatal("no workflow sets up Go")
	}
}

// workflowGoToolchainPins counts setup-go steps and those that pin the
// toolchain, either from go.mod (go-version-file: go.mod) or by an explicit
// go-version in the step's with block.
func workflowGoToolchainPins(workflow string) (setups, pins int) {
	lines := strings.Split(workflow, "\n")
	for i, line := range lines {
		if !strings.Contains(line, "uses: actions/setup-go@") {
			continue
		}
		setups++
		for _, next := range lines[i+1:] {
			trimmed := strings.TrimSpace(next)
			if strings.HasPrefix(trimmed, "- ") || trimmed == "" {
				break
			}
			if trimmed == "go-version-file: go.mod" || strings.HasPrefix(trimmed, "go-version:") {
				pins++
				break
			}
		}
	}
	return setups, pins
}
