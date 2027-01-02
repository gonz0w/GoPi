package scripts

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type workflow struct {
	On   map[string]map[string]any `yaml:"on"`
	Jobs map[string]struct {
		If, Needs, Uses string
		With            map[string]string
		Steps           []struct{ Run string }
	}
}

func readWorkflow(t *testing.T, file string) workflow {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", ".github", "workflows", file))
	if err != nil {
		t.Fatal(err)
	}
	var w workflow
	if err = yaml.Unmarshal(data, &w); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestIntegrationRoutes(t *testing.T) {
	for file, names := range map[string][]string{"ci.yml": {"test", "security"}, "offline-worker.yml": {"offline"}} {
		w := readWorkflow(t, file)
		if _, ok := w.On["pull_request"]; !ok {
			t.Fatal("missing pull request checks")
		}
		if _, ok := w.On["workflow_dispatch"]; !ok {
			t.Fatal("missing manual checks")
		}
		if !reflect.DeepEqual(w.On["push"]["branches"], []any{"main"}) {
			t.Fatalf("%s must restrict pushes to main", file)
		}
		if file == "offline-worker.yml" {
			paths := w.On["pull_request"]["paths"]
			if paths == nil || !reflect.DeepEqual(paths, w.On["push"]["paths"]) {
				t.Fatal("worker paths must match")
			}
		}
		audit := w.Jobs["integration"]
		if audit.If != "github.event_name == 'push' && github.ref == 'refs/heads/main'" || audit.Uses != "./.github/workflows/integration.yml" || audit.With["workflow"] != file {
			t.Fatalf("%s missing integration audit", file)
		}
		for _, name := range names {
			job := w.Jobs[name]
			if job.Needs != "integration" || job.If != "always() && !cancelled() && (github.event_name != 'push' || needs.integration.result != 'success' || needs.integration.outputs.verified != 'true')" {
				t.Fatalf("%s must run on PR, manual dispatch and missing evidence", name)
			}
		}
	}
}

func TestIntegrationEvidence(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("integration script requires jq")
	}
	script := readWorkflow(t, "integration.yml").Jobs["audit"].Steps[0].Run
	const stub = `
sleep() {
  printf '%s\n' "$1" >> "$GITHUB_OUTPUT.wait"
}
gh() {
 case "$2" in
  */commits/new) echo '{"commit":{"verification":{"verified":true},"tree":{"sha":"tree"}},"parents":[{"sha":"old"}]}' ;;
  */commits/new/pulls) echo '[{"number":8,"merged_at":"now","base":{"ref":"main"},"merge_commit_sha":"new","head":{"sha":"head"}}]' ;;
  */commits/head) echo '{"commit":{"tree":{"sha":"tree"}}}' ;;
  */runs\?*) echo '{"total_count":1,"workflow_runs":[{"id":10,"head_sha":"head","event":"pull_request","conclusion":"success","path":".github/workflows/ci.yml"}]}' ;;
  */10/jobs*) echo 'JOBS' ;;
  */git/commits/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa) echo '{"tree":{"sha":"tree"},"parents":[{"sha":"old"},{"sha":"head"}]}' ;;
  *) return 1 ;;
 esac
}
`
	for _, file := range []string{"ci.yml", "offline-worker.yml"} {
		names := []string{"test", "security"}
		if file == "offline-worker.yml" {
			names = []string{"offline"}
		}
		var jobs []string
		for _, name := range names {
			jobs = append(jobs, fmt.Sprintf(`{"name":"%s","conclusion":"success","steps":[{"name":"PR 8 preview aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","conclusion":"success"}]}`, name))
		}
		response := fmt.Sprintf(`{"total_count":%d,"jobs":[%s]}`, len(jobs), strings.Join(jobs, ","))
		fixture := strings.NewReplacer("ci.yml", file, "JOBS", response).Replace(stub)
		// The first lookup sees a commit before GitHub publishes its signature.
		delayed := strings.Replace(fixture, "gh() {", `gh() {
 if [[ ! -e "$GITHUB_OUTPUT.wait" ]]; then
   echo '{"commit":{"verification":{"verified":false}}}'
   return
 fi`, 1)
		t.Run(file+"/delayed", func(t *testing.T) {
			checkEvidence(t, file, delayed+script, "verified=true", "5")
		})
		for _, tc := range []struct {
			from, to string
			ok       bool
		}{
			{"", "", true},
			{"PR 8 preview", "PR 9 preview", false},
			{`"sha":"old"`, `"sha":"stale"`, false},
			{`{"tree":{"sha":"tree"},"parents"`, `{"tree":{"sha":"changed"},"parents"`, false},
			{"true", "false", false},
			{"old", "wrong", false},
			{`"tree"}}}`, `"other"}}}`, false},
			{"name", "missing", false},
			{"success", "skipped", false},
			{file, "other.yml", false},
			{`"total_count":1`, `"total_count":2`, false},
		} {
			t.Run(file+tc.from, func(t *testing.T) {
				result, waits := "verified=false", "5\n15"
				if tc.ok {
					result, waits = "verified=true", ""
				}
				checkEvidence(t, file, strings.ReplaceAll(fixture, tc.from, tc.to)+script, result, waits)
			})
		}
	}
}

func checkEvidence(t *testing.T, file, script, result, waits string) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "result")
	cmd := exec.Command("bash", "-eu", "-o", "pipefail", "-c", script)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GITHUB_OUTPUT=" + out, "GITHUB_REPOSITORY=owner/project", "GITHUB_SHA=new", "BEFORE=old", "WORKFLOW=" + file}
	log, err := cmd.CombinedOutput()
	data, _ := os.ReadFile(out)
	delays, _ := os.ReadFile(out + ".wait")
	if err != nil || strings.TrimSpace(string(data)) != result || strings.TrimSpace(string(delays)) != waits {
		t.Fatalf("output %q, delays %q, error %v, log %s", data, delays, err, log)
	}
}
