package gladecli

import (
	"os"
	"reflect"
	"testing"

	"github.com/glade-sh/glade/internal/config"
)

func TestConfigFlagSetsExplicitConfigAndIsRemoved(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"separate value", []string{"test", "--config", "/tmp/a.yml", "--project", "p"}, []string{"test", "--project", "p"}},
		{"equals value", []string{"test", "--config=/tmp/a.yml", "--json"}, []string{"test", "--json"}},
		{"after separator stays", []string{"exec", "--", "--config", "x"}, []string{"exec", "--", "--config", "x"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(config.ExplicitConfigEnvVar, "")
			got := applySiblingDependenciesFlag(tc.args)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("args = %q, want %q", got, tc.want)
			}
			if tc.name != "after separator stays" && os.Getenv(config.ExplicitConfigEnvVar) != "/tmp/a.yml" {
				t.Fatalf("%s = %q", config.ExplicitConfigEnvVar, os.Getenv(config.ExplicitConfigEnvVar))
			}
		})
	}
}
