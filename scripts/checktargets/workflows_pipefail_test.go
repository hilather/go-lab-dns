package checktargets

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// GitHub Actions runs a step with `shell` omitted as `bash -e {0}`: no pipefail.
// In `make test | tee unit.log` the exit status is then tee's, so a failing make
// does not fail the job (a masked TestVerifyGeneratedClean failure shipped green
// in unit and race on Dependabot PR #79). A step that pipes into tee must run
// under pipefail: an explicit `shell: bash` (GitHub expands it to
// `bash --noprofile --norc -eo pipefail {0}`), a custom bash shell template with
// `-o pipefail`, or a `set ... -o pipefail` line before the pipeline.

type pipefailWorkflow struct {
	Defaults pipefailDefaults `yaml:"defaults"`
	Jobs     map[string]struct {
		Defaults pipefailDefaults `yaml:"defaults"`
		Steps    []struct {
			Name  string `yaml:"name"`
			Run   string `yaml:"run"`
			Shell string `yaml:"shell"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

type pipefailDefaults struct {
	Run struct {
		Shell string `yaml:"shell"`
	} `yaml:"run"`
}

var (
	teePipe       = regexp.MustCompile(`\|&?\s*(\S*/)?tee\b`)
	setPipefail   = regexp.MustCompile(`^set\s+(-\S+\s+)*-[A-Za-z]*o\s+pipefail\b`)
	unsetPipefail = regexp.MustCompile(`^set\s+(\S+\s+)*\+[A-Za-z]*o\s+pipefail\b`)
	shellPipefail = regexp.MustCompile(`(^|\s)-[A-Za-z]*o\s+pipefail(\s|$)`)
)

// shellIsBash reports whether shell is empty (GitHub's Linux default, bash -e {0})
// or a bash invocation.
func shellIsBash(shell string) bool {
	f := strings.Fields(shell)
	if len(f) == 0 {
		return true
	}
	return filepath.Base(f[0]) == "bash"
}

// shellForcesPipefail reports whether the GitHub step shell itself enables pipefail.
func shellForcesPipefail(shell string) bool {
	shell = strings.TrimSpace(shell)
	if shell == "bash" {
		return true
	}
	// The option must come before {0}: after it, it is an argument of the script.
	opts, _, found := strings.Cut(shell, "{0}")
	return found && shellIsBash(shell) && shellPipefail.MatchString(opts+" ")
}

// scriptSetsPipefailBefore reports whether pipefail is switched on, by an
// unindented `set ... -o pipefail` line that no later `set +o pipefail` line
// undoes, before the first line of script that pipes into tee. Indented lines
// (function bodies, conditionals, heredocs) are not trusted.
func scriptSetsPipefailBefore(script string) bool {
	on := false
	for _, line := range strings.Split(script, "\n") {
		if teePipe.MatchString(line) {
			return on
		}
		switch {
		case unsetPipefail.MatchString(line):
			on = false
		case setPipefail.MatchString(line):
			on = true
		}
	}
	return false
}

// teeStepsWithoutPipefail returns "<job>/<step>" for every run step in the
// workflow document that pipes into tee without pipefail in effect.
func teeStepsWithoutPipefail(doc []byte) ([]string, error) {
	var wf pipefailWorkflow
	if err := yaml.Unmarshal(doc, &wf); err != nil {
		return nil, err
	}
	var bad []string
	jobs := make([]string, 0, len(wf.Jobs))
	for name := range wf.Jobs {
		jobs = append(jobs, name)
	}
	sort.Strings(jobs)
	for _, name := range jobs {
		job := wf.Jobs[name]
		for i, step := range job.Steps {
			if !teePipe.MatchString(step.Run) {
				continue
			}
			shell := step.Shell
			if shell == "" {
				shell = job.Defaults.Run.Shell
			}
			if shell == "" {
				shell = wf.Defaults.Run.Shell
			}
			if shellForcesPipefail(shell) {
				continue
			}
			if shellIsBash(shell) && scriptSetsPipefailBefore(step.Run) {
				continue
			}
			label := step.Name
			if label == "" {
				label = strings.TrimSpace(strings.SplitN(step.Run, "\n", 2)[0])
			}
			bad = append(bad, name+"/"+label+" (step "+strconv.Itoa(i+1)+", shell "+quoteShell(shell)+")")
		}
	}
	return bad, nil
}

func quoteShell(s string) string {
	if s == "" {
		return "default (bash -e {0})"
	}
	return `"` + s + `"`
}

func TestWorkflowTeePipesRunUnderPipefail(t *testing.T) {
	root := mustRoot(t)
	dir := filepath.Join(root, ".github", "workflows")
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yml") && !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		seen++
		body, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		bad, err := teeStepsWithoutPipefail(body)
		if err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}
		for _, b := range bad {
			t.Errorf("%s: %s pipes into tee without pipefail; a failing command would not fail the job (use `shell: bash` or `shell: bash -eo pipefail {0}`)", e.Name(), b)
		}
	}
	if seen == 0 {
		t.Fatal("no workflow files found")
	}
}

func TestTeePipefailRules(t *testing.T) {
	wrap := func(defaults, step string) []byte {
		return []byte(defaults + "jobs:\n  j:\n    runs-on: ubuntu-latest\n    steps:\n      - name: s\n" + step)
	}
	tests := []struct {
		name string
		doc  []byte
		bad  bool
	}{
		{"default shell is bash -e and has no pipefail", wrap("", "        run: make test | tee unit.log\n"), true},
		{"explicit bash -e {0}", wrap("", "        shell: bash -e {0}\n        run: make test | tee unit.log\n"), true},
		{"sh", wrap("", "        shell: sh\n        run: make test | tee unit.log\n"), true},
		{"explicit bash", wrap("", "        shell: bash\n        run: make test | tee unit.log\n"), false},
		{"bash -eo pipefail template", wrap("", "        shell: bash -eo pipefail {0}\n        run: make test | tee unit.log\n"), false},
		{"bash -e -o pipefail template", wrap("", "        shell: bash --noprofile --norc -e -o pipefail {0}\n        run: make test | tee unit.log\n"), false},
		{"sh -o pipefail template is not bash", wrap("", "        shell: sh -o pipefail {0}\n        run: make test | tee unit.log\n"), true},
		{"word pipefail without -o", wrap("", "        shell: bash -e {0} # pipefail\n        run: make test | tee unit.log\n"), true},
		{"workflow default shell bash", wrap("defaults:\n  run:\n    shell: bash\n", "        run: make test | tee unit.log\n"), false},
		{"job default shell overrides workflow default", []byte("defaults:\n  run:\n    shell: bash\njobs:\n  j:\n    defaults:\n      run:\n        shell: sh\n    steps:\n      - run: make test | tee unit.log\n"), true},
		{"set -euo pipefail before the pipe", wrap("", "        run: |\n          set -euo pipefail\n          make test | tee unit.log\n"), false},
		{"set -o pipefail before the pipe", wrap("", "        run: |\n          set -o pipefail\n          make test | tee unit.log\n"), false},
		{"set -e only", wrap("", "        run: |\n          set -eu\n          make test | tee unit.log\n"), true},
		{"set pipefail after the pipe", wrap("", "        run: |\n          make test | tee unit.log\n          set -o pipefail\n"), true},
		{"commented set pipefail", wrap("", "        run: |\n          # set -o pipefail\n          make test | tee unit.log\n"), true},
		{"set pipefail does not rescue sh", wrap("", "        shell: sh\n        run: |\n          set -o pipefail\n          make test | tee unit.log\n"), true},
		{"set +o pipefail undoes it", wrap("", "        run: |\n          set -euo pipefail\n          set +o pipefail\n          make test | tee unit.log\n"), true},
		{"indented set pipefail is not trusted", wrap("", "        run: |\n          if false; then\n            set -o pipefail\n          fi\n          make test | tee unit.log\n"), true},
		{"pipefail option after {0} is a script argument", wrap("", "        shell: bash {0} -o pipefail\n        run: make test | tee unit.log\n"), true},
		{"path-qualified tee", wrap("", "        run: make test | /usr/bin/tee unit.log\n"), true},
		{"|& tee", wrap("", "        run: make test |& tee unit.log\n"), true},
		{"no tee", wrap("", "        run: make test\n"), false},
	}
	for _, tc := range tests {
		got, err := teeStepsWithoutPipefail(tc.doc)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if (len(got) > 0) != tc.bad {
			t.Errorf("%s: flagged=%v want %v (%v)", tc.name, got, tc.bad, got)
		}
	}
}
