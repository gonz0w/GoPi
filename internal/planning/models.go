// Package planning is the project-local authority for planning and execution.
package planning

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"forge/internal/checkrun"
)

type ProjectStatus string

const (
	ProjectInterviewing    ProjectStatus = "interviewing"
	ProjectBriefReview     ProjectStatus = "brief_review"
	ProjectResearch        ProjectStatus = "project_research"
	ProjectBacklogReview   ProjectStatus = "backlog_review"
	ProjectReady           ProjectStatus = "ready"
	ProjectMilestoneActive ProjectStatus = "milestone_active"
	ProjectComplete        ProjectStatus = "project_complete"
)

type BacklogStatus string

const (
	BacklogDraft     BacklogStatus = "draft"
	BacklogReady     BacklogStatus = "ready"
	BacklogCommitted BacklogStatus = "committed"
	BacklogDelivered BacklogStatus = "delivered"
	BacklogDeferred  BacklogStatus = "deferred"
	BacklogRejected  BacklogStatus = "rejected"
)

type MilestoneStatus string

const (
	MilestoneResearchPending MilestoneStatus = "research_pending"
	MilestoneResearching     MilestoneStatus = "researching"
	MilestoneRoadmapReview   MilestoneStatus = "roadmap_review"
	MilestoneReady           MilestoneStatus = "ready"
	MilestoneExecuting       MilestoneStatus = "executing"
	MilestoneVerifying       MilestoneStatus = "verifying"
	MilestoneUATPending      MilestoneStatus = "uat_pending"
	MilestoneDone            MilestoneStatus = "done"
	MilestoneBlocked         MilestoneStatus = "blocked"
	MilestoneCancelled       MilestoneStatus = "cancelled"
)

type PhaseStatus string

const (
	PhaseSketch    PhaseStatus = "sketch"
	PhasePlanning  PhaseStatus = "planning"
	PhaseReady     PhaseStatus = "ready"
	PhaseExecuting PhaseStatus = "executing"
	PhaseVerifying PhaseStatus = "verifying"
	PhaseComplete  PhaseStatus = "complete"
	PhaseBlocked   PhaseStatus = "blocked"
)

type TaskStatus string

const (
	TaskPending     TaskStatus = "pending"
	TaskClaimed     TaskStatus = "claimed"
	TaskImplemented TaskStatus = "implemented"
	TaskVerified    TaskStatus = "verified"
	TaskRework      TaskStatus = "rework"
	TaskBlocked     TaskStatus = "blocked"
)

type Verdict string

const (
	VerdictPass    Verdict = "pass"
	VerdictFail    Verdict = "fail"
	VerdictBlocked Verdict = "blocked"
)

type Actor struct {
	RunID     string `json:"run_id,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	AgentID   string `json:"agent_id"`
	Human     bool   `json:"human"`
}

type Project struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Status    ProjectStatus `json:"status"`
	Profile   string        `json:"profile,omitempty"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
}

type StartProjectInput struct {
	Name           string `json:"name"`
	Profile        string `json:"profile,omitempty"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

type Question struct {
	ID        string     `json:"id"`
	ProjectID string     `json:"project_id"`
	Prompt    string     `json:"prompt"`
	Position  int        `json:"position"`
	Answer    string     `json:"answer,omitempty"`
	Answered  *time.Time `json:"answered_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

type QuestionInput struct {
	Prompt         string `json:"prompt"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

type AnswerInput struct {
	QuestionID     string `json:"question_id"`
	Answer         string `json:"answer"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

type Brief struct {
	ID        string     `json:"id"`
	ProjectID string     `json:"project_id"`
	Body      string     `json:"body"`
	Version   int        `json:"version"`
	Approved  *time.Time `json:"approved_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

type BriefInput struct {
	Body           string `json:"body"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

type Source struct {
	URI   string `json:"uri"`
	Title string `json:"title,omitempty"`
	Notes string `json:"notes,omitempty"`
}

type ResearchInput struct {
	MilestoneID    string   `json:"milestone_id,omitempty"`
	Scope          string   `json:"scope"`
	Summary        string   `json:"summary"`
	Sources        []Source `json:"sources,omitempty"`
	Complete       bool     `json:"complete"`
	IdempotencyKey string   `json:"idempotency_key,omitempty"`
}

type ResearchReport struct {
	ID          string    `json:"id"`
	ProjectID   string    `json:"project_id"`
	MilestoneID string    `json:"milestone_id,omitempty"`
	Scope       string    `json:"scope"`
	Summary     string    `json:"summary"`
	Sources     []Source  `json:"sources"`
	Complete    bool      `json:"complete"`
	CreatedAt   time.Time `json:"created_at"`
}

type BacklogItem struct {
	ID           string        `json:"id" yaml:"id"`
	BatchID      string        `json:"batch_id,omitempty" yaml:"-"`
	Title        string        `json:"title" yaml:"title"`
	Notes        string        `json:"notes,omitempty" yaml:"notes,omitempty"`
	Area         string        `json:"area,omitempty" yaml:"area,omitempty"`
	Status       BacklogStatus `json:"status" yaml:"status"`
	Position     int           `json:"position" yaml:"priority"`
	MilestoneIDs []string      `json:"milestone_ids,omitempty" yaml:"milestone_ids,omitempty"`
	CreatedAt    time.Time     `json:"created_at" yaml:"created"`
	UpdatedAt    time.Time     `json:"updated_at" yaml:"updated"`
}

type BacklogDraftInput struct {
	Items          []BacklogItem `json:"items"`
	IdempotencyKey string        `json:"idempotency_key,omitempty"`
}

type BacklogApprovalInput struct {
	BatchID        string `json:"batch_id"`
	Actor          Actor  `json:"actor"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

type BacklogBatch struct {
	ID         string        `json:"id"`
	ProjectID  string        `json:"project_id"`
	Status     BacklogStatus `json:"status"`
	Items      []BacklogItem `json:"items"`
	ApprovedBy *Actor        `json:"approved_by,omitempty"`
	CreatedAt  time.Time     `json:"created_at"`
	ApprovedAt *time.Time    `json:"approved_at,omitempty"`
}

type Milestone struct {
	ID             string          `json:"id" yaml:"id"`
	ProjectID      string          `json:"project_id,omitempty"`
	Title          string          `json:"title" yaml:"title"`
	Description    string          `json:"description,omitempty" yaml:"description,omitempty"`
	DoneWhen       string          `json:"done_when,omitempty" yaml:"done_when,omitempty"`
	Status         MilestoneStatus `json:"status" yaml:"status"`
	Position       int             `json:"position" yaml:"priority"`
	BacklogItemIDs []string        `json:"backlog_item_ids,omitempty" yaml:"item_ids,omitempty"`
	CreatedAt      time.Time       `json:"created_at" yaml:"created"`
	UpdatedAt      time.Time       `json:"updated_at" yaml:"updated"`
}

type MilestoneProposal struct {
	ID             string     `json:"id"`
	ProjectID      string     `json:"project_id"`
	Title          string     `json:"title"`
	Description    string     `json:"description,omitempty"`
	DoneWhen       string     `json:"done_when"`
	BacklogItemIDs []string   `json:"backlog_item_ids"`
	IdempotencyKey string     `json:"idempotency_key,omitempty"`
	ConfirmedBy    *Actor     `json:"confirmed_by,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	ConfirmedAt    *time.Time `json:"confirmed_at,omitempty"`
	SupersededAt   *time.Time `json:"superseded_at,omitempty"`
}

type Phase struct {
	ID             string      `json:"id"`
	MilestoneID    string      `json:"milestone_id"`
	RoadmapVersion int         `json:"roadmap_version"`
	Title          string      `json:"title"`
	Description    string      `json:"description,omitempty"`
	Status         PhaseStatus `json:"status"`
	Position       int         `json:"position"`
	CreatedAt      time.Time   `json:"created_at"`
	UpdatedAt      time.Time   `json:"updated_at"`
}

type RoadmapPhase struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

type RoadmapInput struct {
	MilestoneID    string         `json:"milestone_id"`
	Phases         []RoadmapPhase `json:"phases"`
	IdempotencyKey string         `json:"idempotency_key,omitempty"`
}

type Roadmap struct {
	ID          string     `json:"id"`
	MilestoneID string     `json:"milestone_id"`
	Version     int        `json:"version"`
	Phases      []Phase    `json:"phases"`
	ApprovedAt  *time.Time `json:"approved_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

type AcceptanceCriterion struct {
	ID          string `json:"id"`
	TaskID      string `json:"task_id"`
	Description string `json:"description"`
	Position    int    `json:"position"`
}

type PlannedCheck = checkrun.Definition

type Task struct {
	ID                 string                `json:"id"`
	PhaseID            string                `json:"phase_id"`
	Title              string                `json:"title"`
	Description        string                `json:"description,omitempty"`
	Status             TaskStatus            `json:"status"`
	Position           int                   `json:"position"`
	DependsOn          []string              `json:"depends_on,omitempty"`
	AcceptanceCriteria []AcceptanceCriterion `json:"acceptance_criteria,omitempty"`
	Checks             []PlannedCheck        `json:"checks,omitempty"`
	Evidence           []Evidence            `json:"evidence,omitempty"`
	CreatedAt          time.Time             `json:"created_at"`
	UpdatedAt          time.Time             `json:"updated_at"`
	CompletedAt        *time.Time            `json:"completed_at,omitempty"`
}

type PlannedTask struct {
	Title              string         `json:"title"`
	Description        string         `json:"description,omitempty"`
	DependsOnPositions []int          `json:"depends_on_positions,omitempty"`
	AcceptanceCriteria []string       `json:"acceptance_criteria"`
	Checks             []PlannedCheck `json:"checks,omitempty"`
}

type PhasePlan struct {
	MilestoneID    string        `json:"milestone_id"`
	PhaseID        string        `json:"phase_id,omitempty"`
	Tasks          []PlannedTask `json:"tasks"`
	IdempotencyKey string        `json:"idempotency_key,omitempty"`
}

type Claim struct {
	ID        string     `json:"id"`
	TaskID    string     `json:"task_id"`
	AttemptID string     `json:"attempt_id"`
	Actor     Actor      `json:"actor"`
	ClaimedAt time.Time  `json:"claimed_at"`
	SettledAt *time.Time `json:"settled_at,omitempty"`
}

type ClaimedTask struct {
	Task    Task    `json:"task"`
	Claim   Claim   `json:"claim"`
	Attempt Attempt `json:"attempt"`
}

type Attempt struct {
	ID         string                   `json:"id"`
	TaskID     string                   `json:"task_id"`
	ClaimID    string                   `json:"claim_id"`
	Actor      Actor                    `json:"actor"`
	CreatedAt  time.Time                `json:"created_at"`
	Settlement *AttemptSettlementRecord `json:"settlement,omitempty"`
}

type AttemptSettlement struct {
	AttemptID      string     `json:"attempt_id"`
	Summary        string     `json:"summary"`
	Evidence       []Evidence `json:"evidence"`
	IdempotencyKey string     `json:"idempotency_key,omitempty"`
}

type AttemptBlock struct {
	AttemptID      string     `json:"attempt_id"`
	Summary        string     `json:"summary"`
	Evidence       []Evidence `json:"evidence"`
	IdempotencyKey string     `json:"idempotency_key,omitempty"`
}

type AttemptSettlementRecord struct {
	Summary   string    `json:"summary"`
	SettledAt time.Time `json:"settled_at"`
}

type Evidence struct {
	Pass                  *checkrun.Pass `json:"-" yaml:"-"`
	ID                    string         `json:"id"`
	TaskID                string         `json:"task_id"`
	AttemptID             string         `json:"attempt_id,omitempty"`
	AcceptanceCriterionID string         `json:"acceptance_criterion_id,omitempty"`
	Kind                  string         `json:"kind"`
	Content               string         `json:"content"`
	URI                   string         `json:"uri,omitempty"`
	CreatedAt             time.Time      `json:"created_at"`
}

type VerificationInput struct {
	TaskID         string     `json:"task_id"`
	Verdict        Verdict    `json:"verdict"`
	Notes          string     `json:"notes,omitempty"`
	Evidence       []Evidence `json:"evidence,omitempty"`
	IdempotencyKey string     `json:"idempotency_key,omitempty"`
}

type VerificationResult struct {
	ID        string     `json:"id"`
	TaskID    string     `json:"task_id"`
	Actor     Actor      `json:"actor"`
	Verdict   Verdict    `json:"verdict"`
	Notes     string     `json:"notes,omitempty"`
	Evidence  []Evidence `json:"evidence,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

type MilestoneValidationInput struct {
	MilestoneID    string     `json:"milestone_id"`
	Verdict        Verdict    `json:"verdict"`
	Notes          string     `json:"notes,omitempty"`
	Evidence       []Evidence `json:"evidence,omitempty"`
	IdempotencyKey string     `json:"idempotency_key,omitempty"`
}

type MilestoneValidation struct {
	ID          string    `json:"id"`
	MilestoneID string    `json:"milestone_id"`
	Actor       Actor     `json:"actor"`
	Verdict     Verdict   `json:"verdict"`
	Notes       string    `json:"notes,omitempty"`
	Current     bool      `json:"current"`
	CreatedAt   time.Time `json:"created_at"`
}

type UATResult struct {
	ID          string    `json:"id"`
	MilestoneID string    `json:"milestone_id,omitempty"`
	Actor       Actor     `json:"actor"`
	Outcome     string    `json:"outcome"`
	Notes       string    `json:"notes"`
	CreatedAt   time.Time `json:"created_at"`
}

type Transition struct {
	ID         int64     `json:"id"`
	EntityType string    `json:"entity_type"`
	EntityID   string    `json:"entity_id"`
	From       string    `json:"from"`
	To         string    `json:"to"`
	Reason     string    `json:"reason"`
	Actor      *Actor    `json:"actor,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

type ActionKind string

const (
	ActionStartProject            ActionKind = "start_project"
	ActionAddOrAnswerQuestion     ActionKind = "answer_question"
	ActionSaveBrief               ActionKind = "save_brief"
	ActionApproveBrief            ActionKind = "approve_brief"
	ActionRecordProjectResearch   ActionKind = "record_project_research"
	ActionDraftBacklog            ActionKind = "draft_backlog"
	ActionApproveBacklog          ActionKind = "approve_backlog"
	ActionCreateMilestone         ActionKind = "create_milestone"
	ActionRecordMilestoneResearch ActionKind = "record_milestone_research"
	ActionSaveRoadmap             ActionKind = "save_roadmap"
	ActionApproveRoadmap          ActionKind = "approve_roadmap"
	ActionPlanNextPhase           ActionKind = "plan_next_phase"
	ActionClaimTask               ActionKind = "claim_task"
	ActionSettleAttempt           ActionKind = "settle_attempt"
	ActionVerifyTask              ActionKind = "verify_task"
	ActionValidateMilestone       ActionKind = "validate_milestone"
	ActionRecordUAT               ActionKind = "record_uat"
	ActionResolveBlocker          ActionKind = "resolve_blocker"
	ActionProjectComplete         ActionKind = "project_complete"
)

type NextAction struct {
	Kind        ActionKind `json:"kind"`
	ProjectID   string     `json:"project_id,omitempty"`
	ProposalID  string     `json:"proposal_id,omitempty"`
	MilestoneID string     `json:"milestone_id,omitempty"`
	PhaseID     string     `json:"phase_id,omitempty"`
	TaskID      string     `json:"task_id,omitempty"`
	AttemptID   string     `json:"attempt_id,omitempty"`
	QuestionID  string     `json:"question_id,omitempty"`
	BatchID     string     `json:"batch_id,omitempty"`
}

type DirectiveEngine interface {
	NextAction(context.Context, Actor) (NextAction, error)
}

type Summary struct {
	Backlog    map[BacklogStatus]int   `json:"backlog"`
	Milestones map[MilestoneStatus]int `json:"milestones"`
	Phases     map[PhaseStatus]int     `json:"phases"`
	Tasks      map[TaskStatus]int      `json:"tasks"`
}

type StatusReport struct {
	Project         *Project   `json:"project,omitempty"`
	ActiveMilestone *Milestone `json:"active_milestone,omitempty"`
	OpenClaims      []Claim    `json:"open_claims,omitempty"`
	Summary         Summary    `json:"summary"`
	NextAction      NextAction `json:"next_action"`
	GeneratedAt     time.Time  `json:"generated_at"`
}

var (
	ErrNotFound          = errors.New("planning: not found")
	ErrConflict          = errors.New("planning: conflict")
	ErrInvalidTransition = errors.New("planning: invalid transition")
)

type ValidationError struct{ Field, Message string }

func (e *ValidationError) Error() string {
	if e.Field == "" {
		return "planning: " + e.Message
	}
	return fmt.Sprintf("planning: %s: %s", e.Field, e.Message)
}
func IsNotFound(err error) bool { return errors.Is(err, ErrNotFound) }
func required(field, value string) error {
	if strings.TrimSpace(value) == "" {
		return &ValidationError{Field: field, Message: "must not be empty"}
	}
	return nil
}

// API contains the planning lifecycle authority.
type API interface {
	StartProject(context.Context, StartProjectInput) (Project, error)
	GetProject(context.Context) (Project, error)
	ListQuestions(context.Context) ([]Question, error)
	AddQuestion(context.Context, QuestionInput) (Question, error)
	AnswerQuestion(context.Context, AnswerInput) (Question, error)
	CurrentBrief(context.Context) (*Brief, error)
	SaveBrief(context.Context, BriefInput) (Brief, error)
	ApproveBrief(context.Context, Actor) (Project, error)
	ListResearch(context.Context, string) ([]ResearchReport, error)
	RecordResearch(context.Context, ResearchInput) (ResearchReport, error)
	DraftBacklog(context.Context, BacklogDraftInput) (BacklogBatch, error)
	ApproveBacklog(context.Context, BacklogApprovalInput) (BacklogBatch, error)
	ProposeMilestone(context.Context, MilestoneProposal) (MilestoneProposal, error)
	GetMilestoneProposal(context.Context, string) (MilestoneProposal, error)
	ConfirmMilestone(context.Context, string, Actor) (Milestone, error)
	ActiveMilestone(context.Context) (*Milestone, error)
	RecordMilestoneResearch(context.Context, ResearchInput) (ResearchReport, error)
	SaveRoadmap(context.Context, RoadmapInput) (Roadmap, error)
	ApproveRoadmap(context.Context, string, Actor) (Roadmap, error)
	PlanNextPhase(context.Context, PhasePlan) (Phase, error)
	ClaimNextTask(context.Context, Actor) (*ClaimedTask, error)
	BeginLoop(context.Context, Actor, string) (*ClaimedTask, error)
	ListOpenClaims(context.Context) ([]Claim, error)
	ReleaseClaim(context.Context, string, Actor) error
	SettleAttempt(context.Context, Actor, AttemptSettlement) (Attempt, error)
	BlockAttempt(context.Context, Actor, AttemptBlock) (Attempt, error)
	RecordVerification(context.Context, Actor, VerificationInput) (VerificationResult, error)
	RecordMilestoneValidation(context.Context, Actor, MilestoneValidationInput) (MilestoneValidation, error)
	RecordUAT(context.Context, UATResult) (UATResult, error)
	ResolveBlocker(context.Context, string, Actor) (Milestone, error)
	CancelMilestone(context.Context, string, Actor) (Milestone, error)
	NextAction(context.Context, Actor) (NextAction, error)
	Status(context.Context) (StatusReport, error)
	CompleteProject(context.Context, Actor) (Project, error)

	ListBacklog(context.Context) ([]BacklogItem, error)
	UpdateBacklog(context.Context, BacklogItem) (BacklogItem, error)
	RemoveBacklog(context.Context, string) error
	ReorderBacklog(context.Context, string, int) error
	ListMilestones(context.Context) ([]Milestone, error)
	ListPhases(context.Context, string) ([]Phase, error)
	ListTasks(context.Context, string) ([]Task, error)
	NextReadyTask(context.Context, string) (*Task, error)
	ListUAT(context.Context, string) ([]UATResult, error)
	Summary(context.Context) (Summary, error)
	Close() error
}
