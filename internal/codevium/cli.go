package codevium

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"forge/internal/provider/openai"
)

// Run is an operator entry point. No flags come from the target repository.
func Run(ctx context.Context, args []string, out io.Writer) error {
	return run(ctx, args, out, os.Stderr)
}
func run(ctx context.Context, args []string, out, diagnostics io.Writer) error {
	var metrics, timings bool
	usage := errors.New("usage: forge codevium prepare|submit|lookup --client ABS --config ABS --agent SLOT --work ABS --project ID --incarnation ID [--repair ID] [--receipt ID | --import-commit SHA --parent ABS [--targets FILE:FUNC,... --intent TEXT [--reads PATHS] [--worker-pools | --model ID --port PORT [--context-files PATHS] [--metrics | --timings]]]]\n       forge codevium inspect|propose|recover --client ABS --state ABS --agent agent-a|agent-b [--work ABS] [--receipt ID | --baseline ABS --file PATH --function NAME --intent TEXT --model ID --port PORT [--reads PATHS] [--advice] [--metrics | --timings]]")
	if len(args) == 0 {
		return usage
	}
	if args[0] == "verify" {
		var v Verification
		f := flag.NewFlagSet("verify", flag.ContinueOnError)
		f.SetOutput(io.Discard)
		f.BoolVar(&timings, "timings", false, "")
		for key, value := range map[string]*string{"client": &v.Client, "state": &v.State, "work": &v.Work, "source": &v.Source, "project": &v.Project, "revision": &v.Revision, "receipt": &v.Receipt, "expect-members": &v.Members} {
			f.StringVar(value, key, "", "")
		}
		if f.Parse(args[1:]) != nil || f.NArg() != 0 {
			return errors.New("invalid verification arguments")
		}
		var a Acceptance
		var err error
		if timings {
			var display string
			a, display, err = v.VerifyWithTimings(ctx)
			_, _ = io.WriteString(diagnostics, display+"\n")
		} else {
			a, err = v.Verify(ctx)
		}
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(a)
	}
	if args[0] == "prepare" || args[0] == "submit" || args[0] == "lookup" {
		var job Job
		var pools bool
		p := &job.Selection
		var receipt string
		f := flag.NewFlagSet(args[0], flag.ContinueOnError)
		f.SetOutput(io.Discard)
		for name, field := range map[string]*string{"client": &p.Client, "config": &p.Config, "work": &p.Work, "agent": &p.Agent, "project": &p.Project, "incarnation": &p.Incarnation, "import-commit": &p.Commit, "parent": &p.Parent, "repair": &p.Repair} {
			f.StringVar(field, name, "", "")
		}
		if args[0] == "submit" {
			f.BoolVar(&pools, "worker-pools", false, "")
			f.BoolVar(&metrics, "metrics", false, "")
			f.BoolVar(&timings, "timings", false, "")
			f.StringVar(&job.Targets, "targets", "", "")
			f.StringVar(&job.Intent, "intent", "", "")
			f.StringVar(&job.ContextFiles, "context-files", "", "")
			f.StringVar(&job.Reads, "reads", "", "")
			f.StringVar(&job.Model, "model", "", "")
			f.IntVar(&job.Port, "port", 0, "")
		}
		if args[0] == "lookup" {
			f.StringVar(&receipt, "receipt", "", "")
		}
		if f.Parse(args[1:]) != nil || f.NArg() != 0 {
			return errors.New("invalid Codevium workstation arguments")
		}
		var workspace any
		var err error
		switch args[0] {
		case "submit":
			if pools {
				if metrics || timings || job.Model != "" || job.Port != 0 || job.ContextFiles != "" || strings.Contains(job.Targets, ",") {
					return errors.New("worker pools require one target without model, port, context files, metrics or timings")
				}
				workspace, err = job.submitPooled(ctx, diagnostics)
			} else {
				workspace, err = runWorker(ctx, metrics, timings, diagnostics, job.Submit)
			}
		case "lookup":
			workspace, err = p.lookup(ctx, receipt)
		default:
			workspace, err = p.Prepare(ctx)
		}
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(workspace)
	}
	var c localClient
	var a assignment
	f := flag.NewFlagSet("codevium", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.StringVar(&c.binary, "client", "", "")
	f.StringVar(&c.state, "state", "", "")
	f.StringVar(&c.agent, "agent", "", "")
	f.StringVar(&c.work, "work", "", "")
	var name, receipt string
	var port int
	var advice bool
	switch args[0] {
	case "inspect":
	case "recover":
		f.StringVar(&receipt, "receipt", "", "")
	case "propose":
		f.StringVar(&a.baseline, "baseline", "", "")
		f.StringVar(&a.file, "file", "", "")
		f.StringVar(&a.name, "function", "", "")
		f.StringVar(&a.reads, "reads", "", "")
		f.StringVar(&a.intent, "intent", "", "")
		f.StringVar(&name, "model", "", "")
		f.BoolVar(&metrics, "metrics", false, "")
		f.BoolVar(&timings, "timings", false, "")
		f.BoolVar(&advice, "advice", false, "")
		f.IntVar(&port, "port", 0, "")
	default:
		return usage
	}
	if f.Parse(args[1:]) != nil || f.NArg() != 0 || !filepath.IsAbs(c.binary) || !filepath.IsAbs(c.state) || (c.agent != "agent-a" && c.agent != "agent-b") {
		return usage
	}
	if c.work == "" {
		c.work = filepath.Join(c.state, "work.json")
	}
	if !filepath.IsAbs(c.work) {
		return usage
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	var result any
	var err error
	switch args[0] {
	case "inspect":
		result, err = c.inspect(ctx)
	case "recover":
		result, err = c.recover(ctx, receipt)
	case "propose":
		if port < 1 || port > 65535 || name == "" || a.name == "" {
			return usage
		}
		w := worker{client: c, model: openai.NewLoopback(name, uint16(port)), check: checkGo}
		if advice {
			w.advice, err = loadAdvisor()
			if err != nil {
				return err
			}
		}
		result, err = runWorker(ctx, metrics, timings, diagnostics, func(ctx context.Context) (proposal, error) { return w.propose(ctx, a) })
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(result)
}

func runWorker(ctx context.Context, metrics, timings bool, out io.Writer, run func(context.Context) (proposal, error)) (proposal, error) {
	if !timings {
		return measure(ctx, metrics, out, run)
	}
	if metrics {
		return proposal{}, errors.New("choose either --metrics or --timings")
	}
	p, display, err := timedWorker(ctx, run)
	_, _ = io.WriteString(out, display+"\n")
	return p, err
}
