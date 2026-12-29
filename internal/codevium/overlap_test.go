package codevium

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"forge/internal/model"
	"forge/internal/provider/openai"
)

// Replay only. A one-shot rendezvous changes the start order, never the
// worker's model, grant checks, publication or retry policy.
type rendezvous struct {
	ready   chan struct{}
	release chan struct{}
}

func newRendezvous() *rendezvous { return &rendezvous{make(chan struct{}, 2), make(chan struct{})} }
func (r *rendezvous) wait(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	r.ready <- struct{}{}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-r.release:
		return ctx.Err()
	}
}

type pairedModel struct {
	model.Model
	sync  *rendezvous
	start time.Time
}

func (m *pairedModel) Stream(ctx context.Context, req model.Request) (<-chan model.ModelEvent, error) {
	if m.start.IsZero() {
		if m.sync != nil {
			if err := m.sync.wait(ctx); err != nil {
				return nil, err
			}
		}
		m.start = time.Now()
	}
	return m.Model.Stream(ctx, req)
}

func TestOverlapStops(t *testing.T) {
	for _, expired := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		if expired {
			cancel()
			ctx, cancel = context.WithDeadline(t.Context(), time.Unix(1, 0))
		}
		r := newRendezvous()
		fake := &fixedModel{}
		m := pairedModel{Model: fake, sync: r}
		done := make(chan error, 1)
		go func() { _, err := m.Stream(ctx, model.Request{}); done <- err }()
		if !expired {
			<-r.ready
		}
		cancel()
		err := <-done
		close(r.release)
		if !errors.Is(err, ctx.Err()) || len(fake.requests) != 0 {
			t.Fatal("late dispatch")
		}
	}
}

type pairResult struct {
	proposal                   proposal
	report                     *report
	err                        error
	dispatch, fill, check, end time.Time
}

type pairEdit struct {
	name, intent, test string
}

type pairFixture struct {
	source map[string]string
	edits  [2]pairEdit
	checks []byte
	cold   bool
}

func trialWorkers(ctx context.Context, mode, root, bin, name string, port uint16, fixture pairFixture) ([2]pairResult, error) {
	var pair [2]pairResult
	r := newRendezvous()
	checking := make(chan struct{}, 1)
	finished := make(chan int, 2)
	launch := func(i int) {
		go func() {
			out := &pair[i]
			out.dispatch = time.Now()
			defer func() { finished <- i }()
			slot := []string{"a", "b"}[i]
			edit := fixture.edits[i]
			c := localClient{binary: bin, state: filepath.Join(root, "state"), work: filepath.Join(root, slot+".json"), agent: "agent-" + slot}
			mdl := &pairedModel{Model: openai.NewLoopback(name, port)}
			var cold *coldModel
			if fixture.cold {
				cold = &coldModel{Model: mdl.Model, port: port}
				mdl.Model = cold
				defer func() {
					if err := cold.stop(); err != nil {
						out.err = err
					}
				}()
			}
			if mode == "fills" {
				mdl.sync = r
			}
			w := worker{client: c, model: mdl, check: func(ctx context.Context, dir string) error {
				// Every attempt reaches this gate before the worker can claim.
				if cold != nil {
					if err := cold.stop(); err != nil {
						return err
					}
					if !coldUsage(currentAttempt(ctx)) {
						return errors.New("cold prompt usage unverified")
					}
				}
				if edit.test != "" {
					// Only the sandbox copy gets the worker-specific edge cases.
					if err := os.WriteFile(filepath.Join(dir, "edge_test.go"), []byte(edit.test), 0644); err != nil {
						return badSource
					}
				}
				if out.check.IsZero() {
					out.check = time.Now()
					if mode == "pipeline" && i == 0 {
						checking <- struct{}{}
					}
				}
				// Save just this worker's edited source for later signed verification.
				b, err := os.ReadFile(filepath.Join(dir, slot+".go"))
				if err != nil || os.WriteFile(filepath.Join(root, "combined", slot+".go"), b, 0644) != nil {
					return badSource
				}
				err = checkGo(ctx, dir)
				if out.end.IsZero() {
					out.end = time.Now()
				}
				return err
			}}
			job := assignment{baseline: filepath.Join(root, slot), file: slot + ".go", name: edit.name, intent: edit.intent}
			measured, report := startReport(ctx)
			out.proposal, out.err = w.propose(measured, job)
			report.finish(measured, out.err)
			out.report = report
			out.fill = mdl.start
		}()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	launch(0)
	remaining := 1
	second := func() { launch(1); remaining++ }
	switch mode {
	case "fills":
		second()
		for range 2 {
			select {
			case <-r.ready:
			case <-finished:
				cancel()
				<-finished
				return pair, errors.New("fill rendezvous failed")
			case <-ctx.Done():
				<-finished
				<-finished
				return pair, ctx.Err()
			}
		}
		close(r.release)
	case "serial":
		<-finished
		remaining--
		if pair[0].err == nil {
			second()
		}
	case "pipeline":
		select {
		case <-checking:
			second()
		case <-finished:
			return pair, errors.New("first worker stopped before check")
		}
	default:
		cancel()
		<-finished
		return pair, denied
	}
	for range remaining {
		<-finished
	}
	return pair, completedPair(pair)
}

func completedPair(pair [2]pairResult) error {
	for _, out := range pair {
		if out.err != nil || out.report == nil || out.report.Outcome != "proposal" {
			return errors.New("worker stopped, inspect original private journals")
		}
	}
	if pair[0].proposal.Task == pair[1].proposal.Task || pair[0].proposal.Revision == pair[1].proposal.Revision {
		return denied
	}
	return nil
}

func pairService(a, b string) string {
	return fmt.Sprintf(`package main
import("fmt";"net";"net/http")
func main(){
 l,err:=net.Listen("tcp","127.0.0.1:0")
 if err!=nil{panic(err)}
 fmt.Println(l.Addr().String())
 http.HandleFunc("/a",func(w http.ResponseWriter,r *http.Request){fmt.Fprint(w,%s)})
 http.HandleFunc("/b",func(w http.ResponseWriter,r *http.Request){fmt.Fprint(w,%s)})
 http.Serve(l,nil)
}
`, a, b)
}

var overlapSource = map[string]string{
	"go.mod":       "module example.com/overlap\n\ngo 1.26\n",
	"a.go":         "package main\nfunc A(n int) int { return n }\n",
	"b.go":         "package main\nfunc B(n int) int { return n }\n",
	"calc_test.go": "package main\nimport \"testing\"\nfunc TestZero(t *testing.T){if A(0)!=0||B(0)!=0{t.Fail()}}\n",
	"main.go":      pairService("A(6)", "B(6)"),
}

func overlapPair(t *testing.T, ctx context.Context, root, mode, name string, port uint16, fixture pairFixture) {
	t.Helper()
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal("fresh private directory required")
	}
	bin := os.Getenv("FORGE_PAIR_BIN")
	state, work := filepath.Join(root, "state"), filepath.Join(root, "work.json")
	client := filepath.Join(bin, "codevium-client")
	run := func(stage, exe string, args ...string) []byte {
		cmd := exec.CommandContext(ctx, exe, args...)
		cmd.Dir = root
		var out, diag bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &diag
		err := cmd.Run()
		if os.WriteFile(filepath.Join(root, stage+".log"), diag.Bytes(), 0600) != nil || err != nil {
			t.Fatal(stage, "stopped, inspect private evidence")
		}
		return out.Bytes()
	}
	run("setup", filepath.Join(bin, "codevium-install"), "local", "--state", state, "--postgres-bin", os.Getenv("FORGE_PAIR_PG"))
	server := exec.CommandContext(ctx, filepath.Join(bin, "codevium-server"), "--local-state", state)
	server.Dir = root
	server.Cancel = func() error { return server.Process.Signal(os.Interrupt) }
	server.WaitDelay = 12 * time.Second
	stdout, err := server.StdoutPipe()
	if err != nil || server.Start() != nil {
		t.Fatal("start failed")
	}
	defer func() {
		server.Process.Signal(os.Interrupt)
		if server.Wait() != nil {
			t.Error("check server shutdown")
		}
	}()
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || !strings.Contains(line, "127.0.0.1:") {
		t.Fatal("loopback server unavailable")
	}
	for _, slot := range []string{"a", "b", "combined"} {
		dir := filepath.Join(root, slot)
		if os.Mkdir(dir, 0700) != nil {
			t.Fatal("copy failed")
		}
		for p, data := range fixture.source {
			if os.WriteFile(filepath.Join(dir, p), []byte(data), 0644) != nil {
				t.Fatal("copy failed")
			}
		}
	}
	run("assign", client, "local", "onboard", "--state", state, "--source", filepath.Join(root, "a"), "--paths-a", "a.go", "--paths-b", "b.go", "--work", work)
	raw, err := readWork(work)
	var rec workRecord
	if err != nil || json.Unmarshal(raw, &rec) != nil || rec.A == rec.B {
		t.Fatal("invalid work")
	}
	for _, slot := range []string{"a", "b"} {
		if os.WriteFile(filepath.Join(root, slot+".json"), raw, 0600) != nil {
			t.Fatal("work copy")
		}
	}
	start := time.Now()
	defer func() {
		if t.Failed() {
			t.Logf("failed mode=%s elapsed_ms=%d", mode, time.Since(start).Milliseconds())
		}
	}()
	pair, err := trialWorkers(ctx, mode, root, client, name, port, fixture)
	t.Logf("worker stage mode=%s elapsed_ms=%d", mode, time.Since(start).Milliseconds())
	for i, out := range pair {
		// Both tasks are ready at start. Count the wait imposed by the
		// dispatch policy separately from the model's first-token time.
		if !out.dispatch.IsZero() {
			t.Logf("dispatch mode=%s slot=%d queue_us=%d", mode, i, out.dispatch.Sub(start).Microseconds())
		}
		if out.report == nil {
			continue
		}
		b, _ := json.Marshal(out.report)
		t.Logf("%s worker=%d %s", mode, i, b)
		if out.err != nil {
			var rejection rejectedBody
			if fixture.cold && errors.As(out.err, &rejection) {
				t.Logf("cold body rejected slot=%d reason=%s", i, rejection.reason)
			}
			if os.WriteFile(filepath.Join(root, fmt.Sprintf("worker%d.log", i)), []byte(out.err.Error()), 0600) != nil {
				t.Error("private worker evidence write failed")
			}
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	if pair[0].proposal.Task != rec.A || pair[1].proposal.Task != rec.B {
		t.Fatal("assignment mismatch")
	}
	if mode == "fills" && (!pair[0].fill.Before(pair[1].check) || !pair[1].fill.Before(pair[0].check)) {
		t.Fatal("no fill overlap")
	}
	if mode == "pipeline" && (!pair[1].fill.After(pair[0].check) || !pair[1].fill.Before(pair[0].end)) {
		t.Fatal("no pipeline overlap")
	}
	members := pair[0].proposal.Revision + "," + pair[1].proposal.Revision
	checks := filepath.Join(root, "checks.json")
	if os.WriteFile(checks, fixture.checks, 0600) != nil {
		t.Fatal("checks")
	}
	vm := os.Getenv("FORGE_PAIR_VM")
	validation := time.Now()
	decision := run("validate", client, "local", "validate", "--state", state, "--work", work, "--members", members, "--checks", checks, "--qemu", os.Getenv("FORGE_PAIR_QEMU"), "--kernel", filepath.Join(vm, "kernel"), "--images", filepath.Join(vm, "images"))
	var d Acceptance
	if os.WriteFile(filepath.Join(root, "decision"), decision, 0600) != nil || json.Unmarshal(decision, &d) != nil || !revision.MatchString(d.Revision) {
		t.Fatal("unaccepted")
	}
	v := Verification{Client: client, State: state, Work: work, Source: filepath.Join(root, "combined"), Project: rec.Project, Revision: d.Revision, Receipt: d.Receipt, Members: members}
	got, err := v.Verify(ctx)
	if err != nil || got.Composition != d.Composition || got.Evidence != d.Evidence || got.Artifact != d.Artifact {
		t.Fatal("independent evidence mismatch")
	}
	t.Logf("verified mode=%s total_ms=%d verifier_ms=%d", mode, time.Since(start).Milliseconds(), time.Since(validation).Milliseconds())
}

func watchOverlap(ctx context.Context, cancel context.CancelFunc, done chan<- int) {
	low := 101
	defer func() { done <- low }()
	timer := time.NewTicker(time.Second)
	defer timer.Stop()
	for {
		raw, err := exec.CommandContext(ctx, "memory_pressure", "-Q").Output()
		fields := strings.Fields(string(raw))
		if ctx.Err() != nil {
			return
		}
		if err != nil || len(fields) == 0 {
			low = -1
			cancel()
			return
		}
		value, err := strconv.Atoi(strings.TrimSuffix(fields[len(fields)-1], "%"))
		if err != nil || value < 0 || value > 100 {
			low = -1
			cancel()
			return
		}
		low = min(low, value)
		if value < 20 {
			cancel()
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}

func TestWorkerOverlap(t *testing.T) {
	if _, selected := os.LookupEnv("FORGE_COLD_CASE"); selected {
		t.Skip("cold trials use TestColdSerial")
	}
	fixture := pairFixture{
		source: overlapSource,
		edits:  [2]pairEdit{{name: "A", intent: "Return twice n."}, {name: "B", intent: "Return three times n."}},
		checks: []byte(`[{"id":"double","method":"GET","path":"/a","status":200,"body":"12"},{"id":"triple","method":"GET","path":"/b","status":200,"body":"18"}]`),
	}
	runPairs(t, fixture, []string{"serial", "pipeline", "fills", "fills", "pipeline", "serial"})
}

func runPairs(t *testing.T, fixture pairFixture, modes []string) {
	t.Helper()
	root := os.Getenv("FORGE_PAIR_ROOT")
	if root == "" {
		t.Skip("requires disposable Codevium deployment, loopback inference, Docker and VMs")
	}
	for _, key := range []string{"FORGE_PAIR_BIN", "FORGE_PAIR_VM", "FORGE_PAIR_QEMU", "FORGE_PAIR_PG"} {
		if !filepath.IsAbs(os.Getenv(key)) {
			t.Fatal("absolute tool and image paths required")
		}
	}
	name := os.Getenv("FORGE_PAIR_MODEL")
	port, err := strconv.ParseUint(os.Getenv("FORGE_PAIR_PORT"), 10, 16)
	info, stat := os.Lstat(root)
	if err != nil || port == 0 || name == "" || stat != nil || !info.IsDir() || info.Mode().Perm() != 0700 || !filepath.IsAbs(root) {
		t.Fatal("invalid trial settings")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Minute)
	done := make(chan int, 1)
	go watchOverlap(ctx, cancel, done)
	defer func() {
		cancel()
		low := <-done
		if low < 20 || low > 100 {
			t.Error("memory budget breached or unavailable")
		}
		t.Logf("minimum free percent=%d", low)
	}()
	for i, mode := range modes {
		raw, err := exec.CommandContext(ctx, "du", "-sk", root).Output()
		if err != nil || len(strings.Fields(string(raw))) == 0 {
			t.Fatal("storage check unavailable")
		}
		kib, err := strconv.Atoi(strings.Fields(string(raw))[0])
		if err != nil || kib > 11<<20 {
			t.Fatal("storage reserve reached")
		}
		// Subtests let an operator select only unstarted pairs after inspecting
		// a failure. Mkdir refuses every previously used deployment directory.
		if !t.Run(strconv.Itoa(i), func(t *testing.T) {
			overlapPair(t, ctx, filepath.Join(root, strconv.Itoa(i)), mode, name, uint16(port), fixture)
		}) {
			return
		}
	}
}
