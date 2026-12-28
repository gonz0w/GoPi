package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"forge/internal/authz"
	"forge/internal/buildinfo"
	"forge/internal/cli"
	"forge/internal/codeintel"
	"forge/internal/codevium"
	"forge/internal/config"
	"forge/internal/event"
	"forge/internal/ferr"
	"forge/internal/graph"
	"forge/internal/gui"
	"forge/internal/logging"
	"forge/internal/runtime"
	"forge/internal/session"
	"forge/internal/setup"
	"gopkg.in/yaml.v3"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) > 0 && args[0] == "codevium" {
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		if err := codevium.Run(ctx, args[1:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}
	fs := flag.NewFlagSet("forge", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	configPath := fs.String("config", "", "config file")
	modelName := fs.String("model", "", "model profile")
	agentName := fs.String("agent", "", "agent name")
	workspace := fs.String("workspace", "", "workspace directory")
	sessionID := fs.String("session", "", "session id")
	debug := fs.Bool("debug", false, "debug logging")
	verbose := fs.Bool("verbose", false, "verbose logging")
	showVersion := fs.Bool("version", false, "print version")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			printHelp(os.Stdout)
			return 0
		}
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))

	rest := fs.Args()
	if len(rest) > 0 && (rest[0] == "help" || rest[0] == "-h" || rest[0] == "--help") {
		printHelp(os.Stdout)
		return 0
	}
	if *showVersion || (len(rest) > 0 && rest[0] == "version") {
		fmt.Fprintln(os.Stdout, buildinfo.String())
		return 0
	}

	cfg, err := config.Load(config.LoadOptions{
		ConfigPath: *configPath,
		Workspace:  *workspace,
		Model:      *modelName,
		Agent:      *agentName,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return ferr.ExitCode(err)
	}
	if len(rest) > 0 && rest[0] == "tools" {
		if len(rest) != 1 {
			fmt.Fprintln(os.Stderr, "usage: forge [--workspace DIR] tools")
			return 2
		}
		ws := cfg.Runtime.Workspace
		trusted := cfg.Security.TrustProjectCommands != nil && *cfg.Security.TrustProjectCommands
		intel := codeintel.LoadTrusted(ws, trusted)
		items := setup.Default(ws).Inventory(ws, intel)
		if len(items) == 0 {
			fmt.Fprintln(os.Stdout, "No stacks detected")
		}
		for _, it := range items {
			fmt.Fprintln(os.Stdout, it)
		}
		return 0
	}
	levelOverride := ""
	if *verbose {
		levelOverride = "info"
	}
	if *debug {
		levelOverride = "debug"
	}
	closeLog, err := logging.Configure(cfg.Log, levelOverride)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	closeLogging := sync.OnceValue(closeLog)
	for _, diagnostic := range cfg.Diagnostics {
		slog.Warn("configuration warning", "detail", diagnostic)
	}
	if len(rest) > 0 && rest[0] == "config" {
		return finishApplication(commandResult{code: cmdConfig(cfg, rest[1:])}, nil, closeLogging)
	}
	rt, err := runtime.New(cfg)
	if err != nil {
		return finishApplication(commandResult{err: err}, nil, closeLogging)
	}
	closeRuntime := sync.OnceValue(rt.Close)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cmd := ""
	if len(rest) > 0 {
		cmd = rest[0]
		rest = rest[1:]
	}
	ag := *agentName
	if ag == "" {
		ag = "default"
	}

	result := commandResult{}
	switch cmd {
	case "", "chat":
		result = cmdInteractive(ctx, rt, ag, *sessionID, closeRuntime, closeLogging)
	case "prompt":
		text := strings.Join(rest, " ")
		if text == "" {
			result = commandResult{err: errors.New("usage: forge prompt <text>"), code: 2}
			break
		}
		result.err = cmdPrompt(ctx, rt, ag, *sessionID, text)
	case "agent":
		if len(rest) == 0 {
			result = commandResult{err: errors.New("usage: forge agent <name> [--prompt text]"), code: 2}
			break
		}
		name := rest[0]
		prompt := ""
		for i := 1; i < len(rest); i++ {
			if rest[i] == "--prompt" && i+1 < len(rest) {
				prompt = strings.Join(rest[i+1:], " ")
				break
			}
		}
		if prompt == "" {
			result = cmdInteractive(ctx, rt, name, *sessionID, closeRuntime, closeLogging)
			break
		}
		result.err = cmdPrompt(ctx, rt, name, *sessionID, prompt)
	case "run":
		if len(rest) == 0 {
			result = commandResult{err: errors.New("usage: forge run <workflow.yaml> [--input k=v]"), code: 2}
			break
		}
		path := rest[0]
		input, err := parseRunInput(rest[1:])
		if err != nil {
			result = commandResult{err: fmt.Errorf("invalid run input: %w", err), code: 2}
			break
		}
		result.err = cmdRun(ctx, rt, ag, path, input)
	case "resume":
		if len(rest) == 0 {
			result = commandResult{err: errors.New("usage: forge resume <run-id>"), code: 2}
			break
		}
		result.err = cmdResume(ctx, rt, rest[0])
	default:
		var help strings.Builder
		printHelp(&help)
		result = commandResult{err: fmt.Errorf("unknown command %q\n%s", cmd, strings.TrimSuffix(help.String(), "\n")), code: 2}
	}
	return finishApplication(result, closeRuntime, closeLogging)
}

func parseRunInput(args []string) (graph.State, error) {
	input := graph.State{}
	for i := 0; i < len(args); i++ {
		pair := args[i]
		switch {
		case pair == "--input":
			i++
			if i == len(args) {
				return nil, errors.New("--input requires k=v")
			}
			pair = args[i]
		case strings.HasPrefix(pair, "--input="):
			pair = strings.TrimPrefix(pair, "--input=")
		case strings.HasPrefix(pair, "--"):
			return nil, fmt.Errorf("unexpected option %q", pair)
		}

		key, raw, ok := strings.Cut(pair, "=")
		if !ok {
			return nil, fmt.Errorf("input %q must use k=v", pair)
		}
		if key == "" {
			return nil, errors.New("input key cannot be empty")
		}
		value, parsed, err := parseJSONInputValue(raw)
		if err != nil {
			return nil, fmt.Errorf("input %q has invalid JSON value: %w", key, err)
		}
		if !parsed {
			value = raw
		}
		input[key] = value
	}
	return input, nil
}

func parseJSONInputValue(raw string) (any, bool, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		if looksLikeStructuredJSON(raw) {
			return nil, false, err
		}
		return nil, false, nil
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if looksLikeStructuredJSON(raw) {
			return nil, false, err
		}
		return nil, false, nil
	}
	value, err := normalizeJSONNumbers(value)
	return value, true, err
}

func looksLikeStructuredJSON(raw string) bool {
	raw = strings.TrimSpace(raw)
	return strings.HasPrefix(raw, "{") || strings.HasPrefix(raw, "[") || strings.HasPrefix(raw, `"`)
}

func normalizeJSONNumbers(value any) (any, error) {
	switch value := value.(type) {
	case json.Number:
		raw := value.String()
		if !strings.ContainsAny(raw, ".eE") {
			if integer, err := value.Int64(); err == nil {
				return integer, nil
			}
			if unsigned, err := strconv.ParseUint(raw, 10, 64); err == nil {
				return unsigned, nil
			}
		}
		number, err := value.Float64()
		if err != nil {
			return nil, fmt.Errorf("number %q is out of range", raw)
		}
		return number, nil
	case []any:
		for i := range value {
			normalized, err := normalizeJSONNumbers(value[i])
			if err != nil {
				return nil, err
			}
			value[i] = normalized
		}
	case map[string]any:
		for key, item := range value {
			normalized, err := normalizeJSONNumbers(item)
			if err != nil {
				return nil, err
			}
			value[key] = normalized
		}
	}
	return value, nil
}

type commandResult struct {
	err  error
	code int
}

func finishApplication(result commandResult, closeRuntime, closeLogging func() error) int {
	var runtimeErr error
	if closeRuntime != nil {
		runtimeErr = closeRuntime()
	}
	var loggingErr error
	if closeLogging != nil {
		loggingErr = closeLogging()
	}
	err := errors.Join(result.err, runtimeErr, loggingErr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	if result.code != 0 {
		return result.code
	}
	return ferr.ExitCode(err)
}

func cmdConfig(cfg *config.Config, args []string) int {
	subcommand := "validate"
	if len(args) > 0 {
		subcommand = args[0]
	}
	switch subcommand {
	case "validate":
		for _, diagnostic := range cfg.Diagnostics {
			fmt.Fprintln(os.Stderr, "warning:", diagnostic)
		}
		fmt.Fprintln(os.Stdout, "configuration valid")
		return 0
	case "effective":
		raw, err := yaml.Marshal(sanitizeConfig(cfg))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		_, _ = os.Stdout.Write(raw)
		return 0
	default:
		fmt.Fprintln(os.Stderr, "usage: forge config [validate|effective]")
		return 2
	}
}

const redactedValue = "***"

// sanitizeConfig recursively clones config so newly added secret fields and
// mutable values cannot accidentally leak or alias the live configuration.
func sanitizeConfig(cfg *config.Config) *config.Config {
	if cfg == nil {
		return nil
	}
	return cloneSanitized(reflect.ValueOf(cfg), false, false).Interface().(*config.Config)
}

func cloneSanitized(value reflect.Value, redact, sanitizeURL bool) reflect.Value {
	if !value.IsValid() {
		return value
	}

	switch value.Kind() {
	case reflect.Pointer:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		clone := reflect.New(value.Type().Elem())
		clone.Elem().Set(cloneSanitized(value.Elem(), redact, sanitizeURL))
		return clone
	case reflect.Interface:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		clone := reflect.New(value.Type()).Elem()
		clone.Set(cloneSanitized(value.Elem(), redact, sanitizeURL))
		return clone
	case reflect.Struct:
		clone := reflect.New(value.Type()).Elem()
		clone.Set(value)
		for i := 0; i < value.NumField(); i++ {
			field := value.Type().Field(i)
			if field.PkgPath != "" {
				continue
			}
			clone.Field(i).Set(cloneSanitized(value.Field(i), redact || sensitiveField(field), sanitizeURL || urlField(field)))
		}
		return clone
	case reflect.Map:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		clone := reflect.MakeMapWithSize(value.Type(), value.Len())
		iterator := value.MapRange()
		for iterator.Next() {
			key := iterator.Key()
			redactValue := redact || (key.Kind() == reflect.String && sensitiveName(key.String()))
			sanitizeURLValue := sanitizeURL || (key.Kind() == reflect.String && urlName(key.String()))
			clone.SetMapIndex(cloneSanitized(key, false, false), cloneSanitized(iterator.Value(), redactValue, sanitizeURLValue))
		}
		return clone
	case reflect.Slice:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		if redact && value.Type().Elem().Kind() == reflect.Uint8 {
			clone := reflect.MakeSlice(value.Type(), len(redactedValue), len(redactedValue))
			reflect.Copy(clone, reflect.ValueOf([]byte(redactedValue)))
			return clone
		}
		clone := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
		for i := 0; i < value.Len(); i++ {
			clone.Index(i).Set(cloneSanitized(value.Index(i), redact, sanitizeURL))
		}
		return clone
	case reflect.Array:
		clone := reflect.New(value.Type()).Elem()
		for i := 0; i < value.Len(); i++ {
			clone.Index(i).Set(cloneSanitized(value.Index(i), redact, sanitizeURL))
		}
		return clone
	case reflect.String:
		if redact && value.Len() > 0 {
			clone := reflect.New(value.Type()).Elem()
			clone.SetString(redactedValue)
			return clone
		}
		if sanitizeURL && value.Len() > 0 {
			clone := reflect.New(value.Type()).Elem()
			clone.SetString(sanitizeURLValue(value.String()))
			return clone
		}
	}
	return value
}

func urlField(field reflect.StructField) bool {
	if urlName(field.Name) {
		return true
	}
	name := strings.Split(field.Tag.Get("yaml"), ",")[0]
	return name != "" && name != "-" && urlName(name)
}

func urlName(name string) bool {
	normalized := strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(name))
	return normalized == "url" || strings.HasSuffix(normalized, "url")
}

func sanitizeURLValue(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return sanitizeMalformedURL(raw)
	}

	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return redactedValue
	}
	for key, values := range query {
		for i := range values {
			values[i] = redactedValue
		}
		query[key] = values
	}
	parsed.RawQuery = query.Encode()

	if parsed.User != nil {
		_, hasPassword := parsed.User.Password()
		if hasPassword {
			parsed.User = url.UserPassword(redactedValue, redactedValue)
		} else {
			parsed.User = url.User(redactedValue)
		}
	}
	return parsed.String()
}

func sanitizeMalformedURL(raw string) string {
	if strings.Contains(raw, "?") || strings.Contains(raw, "@") {
		return redactedValue
	}
	return raw
}

func sensitiveField(field reflect.StructField) bool {
	if sensitiveName(field.Name) {
		return true
	}
	name := strings.Split(field.Tag.Get("yaml"), ",")[0]
	return name != "" && name != "-" && sensitiveName(name)
}

func sensitiveName(name string) bool {
	normalized := strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(name))
	if normalized == "headers" || normalized == "env" {
		return true
	}
	for _, marker := range []string{"apikey", "authorization", "cookie", "password", "secret", "credential", "token"} {
		if strings.Contains(normalized, marker) {
			return true
		}
	}
	return false
}

func cmdInteractive(ctx context.Context, rt *runtime.Runtime, agentName, sessionID string, closeRuntime, closeLogging func() error) commandResult {
	sess, err := resolveSession(ctx, rt, agentName, sessionID)
	if err != nil {
		return commandResult{err: err}
	}
	gui.Run(ctx, rt, sess, agentName, func(result gui.ExitResult) {
		code := finishApplication(commandResult{err: result.Err}, closeRuntime, closeLogging)
		if code == 0 && result.SessionID != "" {
			fmt.Fprintf(os.Stdout, "forge --session %s\n", result.SessionID)
		}
		if code == 0 && result.Restart() != nil {
			fmt.Fprintln(os.Stderr, "Cannot reopen project")
			code = 1
		}
		os.Exit(code)
	})
	return commandResult{} // app.Main is non-returning on desktop platforms.
}

func cmdPrompt(ctx context.Context, rt *runtime.Runtime, agentName, sessionID, text string) error {
	sess, err := resolveSession(ctx, rt, agentName, sessionID)
	if err != nil {
		return err
	}
	ch, unsub := rt.Events.Subscribe(eventFilter(sess.ID))
	defer unsub()
	done := make(chan error, 1)
	go func() { done <- rt.Prompt(ctx, sess, agentName, text) }()
	printDone := make(chan struct{})
	go func() {
		cli.PrintEvents(os.Stdout, ch)
		close(printDone)
	}()
	err = <-done
	unsub()
	<-printDone
	if err != nil {
		return err
	}
	return nil
}

func cmdRun(ctx context.Context, rt *runtime.Runtime, agentName, path string, input graph.State) error {
	sess, err := rt.NewSession(ctx, agentName)
	if err != nil {
		return err
	}
	ctx = localUserContext(ctx, sess.ID)
	ch, unsub := rt.Events.Subscribe(eventFilter(sess.ID))
	defer unsub()
	type result struct {
		id  string
		st  graph.State
		err error
	}
	done := make(chan result, 1)
	go func() {
		id, st, err := rt.RunGraphFile(ctx, sess, path, input)
		done <- result{id, st, err}
	}()
	printDone := make(chan struct{})
	go func() {
		cli.PrintEvents(os.Stdout, ch)
		close(printDone)
	}()
	res := <-done
	unsub()
	<-printDone
	if res.err != nil {
		return res.err
	}
	fmt.Fprintf(os.Stdout, "\nrun %s complete\n%s\n", res.id, graph.FormatState(res.st))
	return nil
}

func cmdResume(ctx context.Context, rt *runtime.Runtime, runID string) error {
	ctx = localUserContext(ctx, "")
	ch, unsub := rt.Events.Subscribe(eventFilter(""))
	defer unsub()
	done := make(chan error, 1)
	go func() {
		_, err := rt.Resume(ctx, runID)
		done <- err
	}()
	printDone := make(chan struct{})
	go func() {
		cli.PrintEvents(os.Stdout, ch)
		close(printDone)
	}()
	err := <-done
	unsub()
	<-printDone
	if err != nil {
		return err
	}
	return nil
}

func resolveSession(ctx context.Context, rt *runtime.Runtime, agentName, sessionID string) (*session.Session, error) {
	if sessionID != "" {
		return rt.LoadSession(ctx, sessionID)
	}
	return rt.NewSession(ctx, agentName)
}

func eventFilter(sessionID string) event.EventFilter {
	return event.EventFilter{SessionID: sessionID}
}

func localUserContext(ctx context.Context, sessionID string) context.Context {
	// Direct CLI workflows are user-originated. Runtime replaces this principal
	// for agent and role-bound tool execution, so they cannot inherit approval.
	return authz.WithPrincipal(ctx, authz.Principal{AgentID: "local-user", SessionID: sessionID, Human: true})
}

func printHelp(w io.Writer) {
	fmt.Fprintf(w, `forge — lightweight AI agent harness

Usage:
  forge                         interactive GUI
  forge tools                 inspect detected tools and install plans offline
  forge codevium <action>      prepare, submit, lookup, verify, inspect, propose or recover
  forge prompt <text>           one-shot prompt
  forge agent <name>            start with an agent
  forge agent <name> --prompt   headless agent run
  forge run <workflow.yaml> [--input k=v]...
                                run a graph workflow
  forge resume <run-id>         resume a graph run
  forge config validate        validate effective YAML config
  forge config effective       print redacted effective YAML
  forge version                print build version

Flags:
  --config PATH      config file
  --model NAME       model profile
  --agent NAME       agent name
  --workspace PATH   workspace directory
  --session ID       existing session
  --debug            debug logs
  --verbose          verbose logs
  --version          print build version

Interactive:
  /help [topic]      help dialog
  /init              create .forge in the current directory
  /connect           pick a provider plugin and authenticate
  /model             pick a model from the active connection
  /theme             pick a color theme (YAML in ~/.forge/themes)
  /layout            pick a window layout (YAML in ~/.forge/layouts)
  /session           list sessions by date (forge --session ID to resume)
  /status            show lifecycle status and the next authorized action
  /project           create and interview a project, then begin delivery
  /go                resume autonomous delivery from persisted lifecycle state
  /backlog           open the lifecycle-backed backlog
  /milestone         open milestones and lifecycle controls
  /plan              plan the next authorized phase
  /execute           execute the next authorized claimed task
  /verify            verify the next implemented task or milestone
  /uat               record legacy human milestone acceptance

Providers:
  built-in + ~/.forge/providers/*.yaml
  <workspace>/providers/*.yaml + <workspace>/.forge/providers/*.yaml

Config:
  ~/.forge/config.yaml
  .forge/config.yaml
  %s
`, filepath.Join(".", ".forge", "config.yaml"))
}
