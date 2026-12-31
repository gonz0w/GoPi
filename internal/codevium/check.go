package codevium

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"forge/internal/sandbox"
)

type failedTest struct{ location, testPackage string }

// Never expose a path from test output before checking the immutable candidate.
func (f failedTest) Error() string { return "isolated Go check failed" }

var sourceLine = regexp.MustCompile(`^[ \t]*(?:\./)?([a-zA-Z0-9_./-]{1,255}\.go):([1-9][0-9]{0,7}):`)

func witness(output string) string {
	match := sourceLine.FindStringSubmatch(output)
	if match == nil || !fs.ValidPath(match[1]) {
		return ""
	}
	return match[1] + ":" + match[2]
}

type diagnostics struct {
	location            string
	malformed, conflict bool
}

func (d *diagnostics) add(output string) {
	for line := range strings.SplitSeq(output, "\n") {
		if !strings.Contains(line, ".go:") {
			continue
		}
		loc := witness(line)
		if loc == "" || strings.Count(line, ".go:") != 1 {
			d.malformed = true
			continue
		}
		if d.location != "" && loc != d.location {
			d.conflict = true
		}
		d.location = loc
	}
}

// Report only the event source and a fixed reason. A later valid line
// cannot erase an unsafe or conflicting earlier diagnostic.
func (d diagnostics) problem(build bool) incompleteCheck {
	prefix := "test_location_"
	if build {
		prefix = "build_location_"
	}
	switch {
	case d.malformed:
		return incompleteCheck(prefix + "malformed")
	case d.conflict:
		return incompleteCheck(prefix + "conflict")
	case d.location == "":
		return incompleteCheck(prefix + "missing")
	}
	return ""
}

type goEvent struct{ Action, Package, Test, Output, ImportPath, FailedBuild string }

// Only fixed categories may leave the parser. Never include event data.
type incompleteCheck string

func (reason incompleteCheck) Error() string {
	return "isolated Go check incomplete: " + string(reason)
}

// Build events use ImportPath (including test variants). Package failures
// link to that exact key through FailedBuild. Test names are package-local.
func testResult(result sandbox.ExecutionResult) error {
	const incomplete = incompleteCheck("invalid_sequence")
	if result.StdoutTruncated || result.StderrTruncated {
		return incompleteCheck("truncated")
	}
	type key struct{ pkg, test string }
	running := map[key]diagnostics{}
	builds := map[string]diagnostics{}
	failedBuilds := map[string]bool{}
	failures := map[string]diagnostics{}
	started := map[string]bool{}
	var sharedBuild string
	var failure failedTest
	ran := false
	for line := range strings.SplitSeq(strings.TrimSuffix(result.Stdout, "\n"), "\n") {
		var e goEvent
		if json.Unmarshal([]byte(line), &e) != nil {
			return incompleteCheck("invalid_json")
		}
		if e.Action == "build-output" || e.Action == "build-fail" {
			if e.ImportPath == "" || failedBuilds[e.ImportPath] {
				return incomplete
			}
			d := builds[e.ImportPath]
			if e.Action == "build-output" {
				d.add(e.Output)
			} else {
				failedBuilds[e.ImportPath] = true
			}
			builds[e.ImportPath] = d
			continue
		}
		pkg, k := key{pkg: e.Package}, key{e.Package, e.Test}
		if e.Package == "" {
			return incomplete
		}
		if _, open := running[pkg]; e.Test != "" && !open {
			return incomplete
		}
		d, active := running[k]
		if e.Action == "start" || e.Action == "run" {
			if active || (e.Action == "start") != (e.Test == "") {
				return incomplete
			}

			if e.Action == "start" {
				if started[e.Package] {
					return incomplete
				}
				started[e.Package] = true
			}
			running[k] = diagnostics{}
			continue
		}
		if !active {
			return incomplete
		}
		switch e.Action {
		case "output":
			if e.Test == "" && strings.HasPrefix(e.Output, "ok  \t") && strings.HasSuffix(strings.TrimSpace(e.Output), "\t(cached)") {
				return cachedResult
			}
			d.add(e.Output)
			running[k] = d
		case "pause", "cont", "bench":
		case "pass", "skip", "fail":
			delete(running, k)
			if e.Test != "" {
				if e.Action == "pass" {
					ran = true
				}
				if e.Action == "fail" {
					if _, dup := failures[e.Package]; dup {
						return incompleteCheck("ambiguous_failure")
					}
					failures[e.Package] = d
				}
				continue
			}
			if e.Action != "fail" {
				continue
			}
			// Distinct packages may report the same failed dependency.
			// Only the original build record can supply the repair line.
			if sharedBuild != "" && e.FailedBuild == sharedBuild {
				continue
			}
			if failure.location != "" {
				return incompleteCheck("ambiguous_failure")
			}
			if e.FailedBuild != "" {
				if !failedBuilds[e.FailedBuild] {
					return incomplete
				}
				d = builds[e.FailedBuild]
				delete(builds, e.FailedBuild)
				sharedBuild = e.FailedBuild
			} else {
				d = failures[e.Package]
				delete(failures, e.Package)
				failure.testPackage = e.Package
			}
			if reason := d.problem(e.FailedBuild != ""); reason != "" {
				return reason
			}
			failure.location = d.location
		default:
			return incomplete
		}
	}
	if len(running)+len(builds)+len(failures) != 0 {
		return incompleteCheck("unfinished")
	}
	if result.ExitCode == 0 && ran && failure.location == "" {
		return nil
	}
	if result.ExitCode == 1 && failure.location != "" {
		return failure
	}
	if result.ExitCode == 0 && !ran && failure.location == "" {
		return incompleteCheck("no_pass")
	}
	return incompleteCheck("exit_mismatch")
}

// Go tests print package-relative filenames. Resolve them only in the
// selected module. Compiler paths are already relative to the command root.
func (f failedTest) allowedLocation(dir string, files map[string]bool, s Status, target string, strict bool) string {
	file, num, ok := strings.Cut(f.location, ":")
	if !ok || !fs.ValidPath(file) || witness(f.location+":") != f.location {
		return ""
	}
	if f.testPackage != "" {
		raw, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err != nil {
			return ""
		}
		module := ""
		for line := range strings.SplitSeq(string(raw), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[0] == "module" {
				module = fields[1]
				break
			}
		}
		if module == "" {
			return ""
		}
		if f.testPackage != module {
			rel, ok := strings.CutPrefix(f.testPackage, module+"/")
			if !ok || !fs.ValidPath(rel) || rel == "." {
				return ""
			}
			file = path.Join(rel, file)
		}
	}
	if !files[file] || !s.covers(file) || strict && file != target {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(dir, file))
	n, parseErr := strconv.Atoi(num)
	if err != nil || len(data) == 0 || parseErr != nil || n < 1 || n > bytes.Count(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))+1 {
		return ""
	}
	return file + ":" + num
}
