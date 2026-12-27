package codevium

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"path/filepath"
	"time"

	"forge/internal/provider/openai"
)

// Run is an operator entry point. No flags come from the target repository.
func Run(ctx context.Context, args []string, out io.Writer) error {
	usage := errors.New("usage: forge codevium inspect|propose|recover --client ABS --state ABS --agent agent-a|agent-b [--work ABS] [--receipt ID | --baseline ABS --file PATH --function NAME --intent TEXT --model ID --port PORT [--reads PATHS] [--advice]]")
	if len(args) == 0 {
		return usage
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
		result, err = w.propose(ctx, a)
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(result)
}
