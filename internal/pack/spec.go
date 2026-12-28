package pack

import (
	"forge/internal/config"
	"gopkg.in/yaml.v3"
)

type Manifest struct {
	ID          string       `yaml:"id"`
	Name        string       `yaml:"name"`
	Description string       `yaml:"description"`
	Version     int          `yaml:"version"`
	Managed     bool         `yaml:"managed"`
	Launch      []LaunchItem `yaml:"launch"`
	Requires    []Require    `yaml:"requires"`
}

type LaunchItem struct {
	Slash string `yaml:"slash"`
	Hint  string `yaml:"hint"`
}

type Require struct {
	Bin  string `yaml:"bin"`
	Hint string `yaml:"hint"`
	Why  string `yaml:"why"`
}

type Skill struct {
	ID          string   `yaml:"id"`
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Always      bool     `yaml:"always"`
	Prompt      string   `yaml:"prompt"`
	Tools       []string `yaml:"tools"`
}

const (
	KindView     = "view"
	KindAgent    = "agent"
	KindWorkflow = "workflow"
	KindPrompt   = "prompt"
)

type Command struct {
	ID               string            `yaml:"id"`
	Slash            string            `yaml:"slash"`
	Description      string            `yaml:"description"`
	InitWorkspace    bool              `yaml:"init_workspace"`
	Kind             string            `yaml:"kind"`
	View             string            `yaml:"view"`
	Agent            string            `yaml:"agent"`
	Workflow         string            `yaml:"workflow"`
	Prompt           string            `yaml:"prompt"`
	Subs             map[string]SubCmd `yaml:"subs"`
	Need             string            `yaml:"need"`
	Next             string            `yaml:"next"`
	Input            map[string]any    `yaml:"input"`
	Continue         map[string]string `yaml:"continue"`
	StartActions     []string          `yaml:"start_actions"`
	StartError       string            `yaml:"start_error"`
	ResumeClaims     bool              `yaml:"resume_claims"`
	MaxOperations    int               `yaml:"max_operations"`
	MaxTurnRollovers int               `yaml:"max_turn_rollovers"`
}

type SubCmd struct {
	Type   string `yaml:"type"`
	Field  string `yaml:"field"`
	Arg    string `yaml:"arg"`
	Action string `yaml:"action"`
}

type View struct {
	ID       string         `yaml:"id"`
	Title    string         `yaml:"title"`
	Source   Source         `yaml:"source"`
	Defaults map[string]any `yaml:"defaults"`
	IDPrefix string         `yaml:"id_prefix"`
	Fields   []Field        `yaml:"fields"`
	Actions  []Action       `yaml:"actions"`
	Modal    ModalSpec      `yaml:"modal"`
	Detail   []string       `yaml:"detail"`
	Intro    string         `yaml:"intro"`
	Empty    string         `yaml:"empty"`
}

type ModalSpec struct {
	Width  string `yaml:"width"`
	Height string `yaml:"height"`
	Align  string `yaml:"align"`
}

type Source struct {
	Type     string   `yaml:"type"`
	Entity   string   `yaml:"entity"`
	Entities []string `yaml:"entities"`
	Path     string   `yaml:"path"`
	Key      string   `yaml:"key"`
	IDField  string   `yaml:"id_field"`
	Title    string   `yaml:"title"`
	Subtitle string   `yaml:"subtitle"`
	Sort     string   `yaml:"sort"`
}

type Field struct {
	Name     string `yaml:"name"`
	Prompt   string `yaml:"prompt"`
	Required bool   `yaml:"required"`
	Optional bool   `yaml:"optional"`
	Default  string `yaml:"default"`
}

const (
	ActionForm     = "form"
	ActionAdd      = "add"
	ActionDelete   = "delete"
	ActionReorder  = "reorder"
	ActionSet      = "set"
	ActionDetail   = "detail"
	ActionPick     = "pick"
	ActionSpawn    = "spawn"
	ActionWorkflow = "workflow"
	ActionApprove  = "approve"
)

type Action struct {
	ID            string            `yaml:"id"`
	Key           string            `yaml:"key"`
	Type          string            `yaml:"type"`
	Field         string            `yaml:"field"`
	Delta         int               `yaml:"delta"`
	Value         any               `yaml:"value"`
	Workflow      string            `yaml:"workflow"`
	Input         map[string]any    `yaml:"input"`
	From          string            `yaml:"from"`
	Target        string            `yaml:"target"`
	RequireStatus string            `yaml:"require_status"`
	Stay          bool              `yaml:"stay"`
	Next          string            `yaml:"next"`
	Continue      map[string]string `yaml:"continue"`
	MaxOperations int               `yaml:"max_operations"`
	Allowed       []string          `yaml:"allowed"`
}

type Pack struct {
	artifacts yaml.Node
	Manifest  Manifest
	Dir       string
	Agents    map[string]config.Agent
	Policies  map[string]config.Policy
	Skills    map[string]Skill
	Commands  map[string]Command
	Views     map[string]View
	Workflows map[string]string
	HelpDir   string
	Launch    []LaunchItem
	Requires  []Require
}
