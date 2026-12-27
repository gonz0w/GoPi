package web

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"forge/internal/ferr"
	"forge/internal/tool"
)

const defaultSearchEndpoint = "https://html.duckduckgo.com/html/"

func Register(registry *tool.Registry) {
	r := newRequester()
	registry.RegisterEffect(Search{requester: r, endpoint: defaultSearchEndpoint}, tool.EffectNetwork)
	registry.RegisterEffect(Fetch{requester: r}, tool.EffectNetwork)
}

type Search struct {
	requester *requester
	endpoint  string
}

func (Search) Name() string { return "web.search" }
func (Search) Description() string {
	return "Search the public web and return readable result text and links."
}
func (Search) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Search the public web", map[string]any{
		"query": map[string]any{"type": "string", "description": "Search query"},
	}, []string{"query"})
}

func (s Search) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		Query string `json:"query"`
	}](input)
	if err != nil {
		return tool.Result{}, ferr.Tool("args", err.Error())
	}
	in.Query = strings.TrimSpace(in.Query)
	if in.Query == "" {
		return fail(ferr.Tool("args", "query is required"))
	}
	endpoint, err := url.Parse(s.endpoint)
	if err != nil {
		return fail(ferr.Tool("search", "invalid search endpoint"))
	}
	query := endpoint.Query()
	query.Set("q", in.Query)
	endpoint.RawQuery = query.Encode()

	content, _, err := s.requester.get(ctx, endpoint, rt)
	if err != nil {
		return fail(err)
	}
	return tool.Result{Content: content}, nil
}

type Fetch struct {
	requester *requester
}

func (Fetch) Name() string { return "web.fetch" }
func (Fetch) Description() string {
	return "Fetch a public HTTPS URL and return readable text without modifying anything."
}
func (Fetch) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Fetch a public HTTPS URL", map[string]any{
		"url": map[string]any{"type": "string", "description": "Public HTTPS URL"},
	}, []string{"url"})
}

func (f Fetch) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		URL string `json:"url"`
	}](input)
	if err != nil {
		return tool.Result{}, ferr.Tool("args", err.Error())
	}
	target, err := url.Parse(strings.TrimSpace(in.URL))
	if err != nil {
		return fail(ferr.Tool("url", "invalid URL"))
	}
	content, finalURL, err := f.requester.get(ctx, target, rt)
	if err != nil {
		return fail(err)
	}
	return tool.Result{Content: clipText("Source: "+finalURL.String()+"\n\n"+content, f.requester.outputLimit())}, nil
}

func fail(err error) (tool.Result, error) {
	return tool.Result{Content: err.Error(), IsError: true}, err
}
