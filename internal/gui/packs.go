package gui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"forge/internal/authz"
	"forge/internal/event"
	"forge/internal/ferr"
	"forge/internal/graph"
	"forge/internal/help"
	"forge/internal/pack"
	"forge/internal/planning"
	"forge/internal/project"
	"forge/internal/runtime"
	"forge/internal/setup"
	"forge/internal/store"
	"forge/internal/tpl"
)

func (a *App) startPackView(v pack.View) {
	a.pview = packView{spec: v, path: pack.ResolvePath(a.rt.Cfg.Runtime.Workspace, v.Source.Path), values: map[string]string{}}
	a.reloadPackView()
}

func (a *App) reloadPackView() {
	previousStatus := make(map[string]string, len(a.pickItems))
	if a.pickKind == pickView {
		for _, item := range a.pickItems {
			previousStatus[item.ID] = item.Status
		}
	}
	doc, err := a.loadViewDoc(a.pview.spec, a.pview.path)
	if err != nil {
		a.announceError(err.Error())
		a.closeOverlay()
		return
	}
	items := make([]pickItem, 0)
	for _, it := range doc.Sorted(a.pview.spec.Source.Sort) {
		id := fmt.Sprint(it[idField(a.pview.spec)])
		title := pack.FormatTitle(a.pview.spec.Source.Title, it)
		sub := pack.FormatTitle(a.pview.spec.Source.Subtitle, it)
		status := fmt.Sprint(it["status"])
		if a.pview.spec.Source.Subtitle == "" {
			sub = status
		}
		item := pickItem{ID: id, Title: title, Desc: sub, Status: status}
		if previous := previousStatus[id]; previous != "" && previous != status {
			item.PreviousStatus = previous
			item.HighlightUntil = time.Now().Add(3 * time.Second)
		}
		items = append(items, item)
	}
	title := a.pview.spec.Title
	if title == "" {
		title = "List"
	}
	a.openPick(pickView, title, items)
}

func (a *App) handleViewKey(key string) {
	act, ok := a.pview.spec.ActionByKey(key)
	if !ok {
		return
	}
	a.runViewAction(act)
}

func (a *App) selectedPick() (pickItem, bool) {
	items := a.filteredPicks()
	if a.pickIdx < 0 || a.pickIdx >= len(items) {
		return pickItem{}, false
	}
	return items[a.pickIdx], true
}

func (a *App) runViewAction(act pack.Action) {
	sel, hasSel := a.selectedPick()
	switch act.Type {
	case pack.ActionApprove:
		service, err := a.planningService(a.ctx)
		if err != nil {
			a.announceError("Approve lifecycle action: " + err.Error())
			return
		}
		kind, err := approvePlanningLifecycle(a.ctx, service, a.SessionID(), act.Allowed)
		if err != nil {
			a.announceError(err.Error())
			return
		}
		a.announceSuccess("Approved " + string(kind))
		a.refreshUISnapshotAsync()
		a.reloadPackView()
	case pack.ActionForm, pack.ActionAdd:
		a.startViewForm()
	case pack.ActionDelete:
		if !hasSel {
			return
		}
		a.mutateView(func(d *pack.ListDoc) string {
			if d.Remove(idField(a.pview.spec), sel.ID) {
				return "removed " + sel.ID
			}
			return "not found"
		})
	case pack.ActionReorder:
		if !hasSel {
			return
		}
		delta := act.Delta
		if delta == 0 {
			delta = 1
		}
		field := act.Field
		if field == "" {
			field = "priority"
		}
		a.mutateView(func(d *pack.ListDoc) string {
			d.Reorder(idField(a.pview.spec), sel.ID, field, delta)
			return "moved " + sel.ID
		})
	case pack.ActionSet:
		if !hasSel {
			return
		}
		a.mutateView(func(d *pack.ListDoc) string {
			d.Set(idField(a.pview.spec), sel.ID, act.Field, act.Value)
			return "updated " + sel.ID
		})
	case pack.ActionPick:
		if !hasSel || act.From == "" {
			return
		}
		from, ok := a.rt.Packs.View(act.From)
		if !ok {
			a.announceError(act.From + " pack not loaded; run ./deploy.sh")
			return
		}
		field := act.Field
		if field == "" {
			field = "item_ids"
		}
		host := a.pview
		a.pview = packView{
			spec:       from,
			path:       pack.ResolvePath(a.rt.Cfg.Runtime.Workspace, from.Source.Path),
			picking:    true,
			pickField:  field,
			pickHostID: sel.ID,
			returnSpec: host.spec,
			returnPath: host.path,
		}
		a.reloadPackView()
	case pack.ActionSpawn:
		if !hasSel || act.Target == "" {
			return
		}
		a.spawnFromSelection(act, sel.ID)
	case pack.ActionDetail:
		if a.pview.picking && hasSel {
			a.finishPick(sel.ID)
			return
		}
		if !hasSel {
			return
		}
		doc, err := a.loadViewDoc(a.pview.spec, a.pview.path)
		if err != nil {
			a.announceError(err.Error())
			return
		}
		it, _, ok := doc.Get(idField(a.pview.spec), sel.ID)
		if !ok {
			return
		}
		text := formatItem(it)
		if extra := readArtifacts(a.rt.Cfg.Runtime.Workspace, a.pview.spec, sel.ID); extra != "" {
			text += "\n\n" + extra
		}
		title := sel.Title
		if title == "" {
			title = "Details"
		}
		a.showPackDetail(help.Topic{ID: "pack-detail", Title: title, Body: text})
	case pack.ActionWorkflow:
		if act.Workflow == "" {
			return
		}
		input := graph.State{}
		for k, v := range act.Input {
			s := fmt.Sprint(v)
			if hasSel {
				s = strings.ReplaceAll(s, "{{id}}", sel.ID)
			}
			input[k] = s
		}
		if !act.Stay {
			a.closeOverlay()
		}
		a.startWorkflowSequence(act.Workflow, input, act.Next, act.Stay, act.Continue, act.MaxOperations, 0, false)
	}
}

func (a *App) finishPick(pickedID string) {
	ws := a.rt.Cfg.Runtime.Workspace
	if !project.Initialized(ws) {
		a.startInitConfirm()
		return
	}
	doc, err := a.loadViewDoc(a.pview.returnSpec, a.pview.returnPath)
	if err != nil {
		a.announceError(err.Error())
		a.restoreHostView()
		return
	}
	idf := idField(a.pview.returnSpec)
	before := cloneListDoc(doc)
	if !doc.Append(idf, a.pview.pickHostID, a.pview.pickField, pickedID) {
		a.announceError("Host item missing")
		a.restoreHostView()
		return
	}
	if _, err := a.saveViewDoc(a.pview.returnSpec, a.pview.returnPath, before, doc); err != nil {
		a.announceError(err.Error())
		a.restoreHostView()
		return
	}
	a.announceSuccess("Linked " + pickedID + " to " + a.pview.pickHostID)
	a.refreshUISnapshotAsync()
	a.restoreHostView()
}

func (a *App) restoreHostView() {
	a.pview = packView{spec: a.pview.returnSpec, path: a.pview.returnPath}
	a.reloadPackView()
}

func (a *App) spawnFromSelection(act pack.Action, srcID string) {
	target, ok := a.rt.Packs.View(act.Target)
	if !ok {
		a.announceError(act.Target + " pack not loaded; run ./deploy.sh")
		return
	}
	srcDoc, err := a.loadViewDoc(a.pview.spec, a.pview.path)
	if err != nil {
		a.announceError(err.Error())
		return
	}
	src, _, ok := srcDoc.Get(idField(a.pview.spec), srcID)
	if !ok {
		return
	}
	if act.RequireStatus != "" && fmt.Sprint(src["status"]) != act.RequireStatus {
		a.announceWarning(srcID + " requires status " + act.RequireStatus)
		return
	}
	ws := a.rt.Cfg.Runtime.Workspace
	if !project.Initialized(ws) {
		a.startInitConfirm()
		return
	}
	path := pack.ResolvePath(ws, target.Source.Path)
	doc, err := a.loadViewDoc(target, path)
	if err != nil {
		a.announceError(err.Error())
		return
	}
	vals := map[string]string{"title": fmt.Sprint(src["title"]), "done_when": fmt.Sprint(src["notes"])}
	before := cloneListDoc(doc)
	it := doc.Add(target, vals)
	doc.Set(idField(target), fmt.Sprint(it["id"]), "item_ids", []any{srcID})
	replacements, err := a.saveViewDoc(target, path, before, doc)
	if err != nil {
		a.announceError(err.Error())
		return
	}
	createdID := fmt.Sprint(it["id"])
	if replacement := replacements[createdID]; replacement != "" {
		createdID = replacement
	}
	a.announceSuccess("Milestone " + createdID + " from " + srcID)
	a.refreshUISnapshotAsync()
	a.pview = packView{spec: target, path: path}
	a.reloadPackView()
}

func (a *App) startViewForm() {
	fields := a.pview.spec.Fields
	if len(fields) == 0 {
		fields = []pack.Field{{Name: "title", Prompt: "Title", Required: true}}
	}
	a.pview.form = fields
	a.pview.formI = 0
	a.pview.values = map[string]string{}
	a.promptViewField()
}

func (a *App) promptViewField() {
	if a.pview.formI >= len(a.pview.form) {
		a.commitViewForm()
		return
	}
	f := a.pview.form[a.pview.formI]
	prompt := f.Prompt
	if prompt == "" {
		prompt = f.Name
	}
	a.openInput(inputViewField, prompt, false)
}

func (a *App) commitViewForm() {
	a.mutateView(func(d *pack.ListDoc) string {
		it := d.Add(a.pview.spec, a.pview.values)
		return "added " + fmt.Sprint(it["id"])
	})
}

func (a *App) mutateView(fn func(*pack.ListDoc) string) {
	ws := a.rt.Cfg.Runtime.Workspace
	if !project.Initialized(ws) {
		a.pendingMut = fn
		a.startInitConfirm()
		return
	}
	doc, err := a.loadViewDoc(a.pview.spec, a.pview.path)
	if err != nil {
		a.announceError(err.Error())
		a.reloadPackView()
		return
	}
	before := cloneListDoc(doc)
	msg := fn(doc)
	replacements, err := a.saveViewDoc(a.pview.spec, a.pview.path, before, doc)
	if err != nil {
		a.announceError(err.Error())
		a.reloadPackView()
		return
	}
	for oldID, newID := range replacements {
		msg = strings.ReplaceAll(msg, oldID, newID)
	}
	a.announceSuccess(msg)
	a.refreshUISnapshotAsync()
	a.reloadPackView()
}

type planningProvider interface {
	PlanningService(context.Context) (planning.API, error)
}

func (a *App) loadViewDoc(v pack.View, path string) (*pack.ListDoc, error) {
	if v.Source.Type != "planning" {
		return pack.LoadList(path)
	}
	if !project.Initialized(a.rt.Cfg.Runtime.Workspace) {
		return &pack.ListDoc{Items: []pack.Item{}}, nil
	}
	service, err := a.planningService(a.ctx)
	if err != nil {
		return nil, err
	}
	return planningSourceDoc(a.ctx, service, v.Source)
}

func (a *App) saveViewDoc(v pack.View, path string, before, after *pack.ListDoc) (map[string]string, error) {
	if v.Source.Type != "planning" {
		return nil, after.Save(path)
	}
	entities := planningSourceEntities(v.Source)
	if len(entities) != 1 {
		return nil, fmt.Errorf("composed planning views are read-only")
	}
	service, err := a.planningService(a.ctx)
	if err != nil {
		return nil, err
	}
	return persistPlanningMutation(a.ctx, service, entities[0], before, after)
}

func (a *App) planningService(ctx context.Context) (planning.API, error) {
	provider, ok := any(a.rt).(planningProvider)
	if !ok {
		return nil, fmt.Errorf("runtime does not provide a planning service")
	}
	return provider.PlanningService(ctx)
}

func approvePlanningLifecycle(ctx context.Context, service planning.API, sessionID string, allowed []string) (planning.ActionKind, error) {
	actor := planning.Actor{AgentID: "local-user", SessionID: sessionID, Human: true}
	action, err := service.NextAction(ctx, actor)
	if err != nil {
		return "", fmt.Errorf("get next lifecycle action: %w", err)
	}
	if len(allowed) == 0 {
		return "", fmt.Errorf("approval action must declare allowed lifecycle actions")
	}
	if !slices.Contains(allowed, string(action.Kind)) {
		return "", fmt.Errorf("lifecycle action %q is not allowed by this view", action.Kind)
	}
	switch action.Kind {
	case planning.ActionApproveBacklog:
		if action.BatchID == "" {
			return "", fmt.Errorf("approve backlog: next lifecycle action is missing a batch ID")
		}
		_, err = service.ApproveBacklog(ctx, planning.BacklogApprovalInput{BatchID: action.BatchID, Actor: actor})
	case planning.ActionCreateMilestone:
		if action.ProposalID == "" {
			return "", fmt.Errorf("confirm milestone: next lifecycle action is missing a proposal ID")
		}
		_, err = service.ConfirmMilestone(ctx, action.ProposalID, actor)
	case planning.ActionApproveRoadmap:
		if action.MilestoneID == "" {
			return "", fmt.Errorf("approve roadmap: next lifecycle action is missing a milestone ID")
		}
		_, err = service.ApproveRoadmap(ctx, action.MilestoneID, actor)
	default:
		return "", fmt.Errorf("lifecycle action %q cannot be approved from this view", action.Kind)
	}
	if err != nil {
		return "", fmt.Errorf("approve lifecycle action %q: %w", action.Kind, err)
	}
	return action.Kind, nil
}

func planningSourceEntities(source pack.Source) []string {
	if len(source.Entities) != 0 {
		return source.Entities
	}
	if source.Entity != "" {
		return []string{source.Entity}
	}
	return nil
}

func planningSourceDoc(ctx context.Context, service planning.API, source pack.Source) (*pack.ListDoc, error) {
	doc := &pack.ListDoc{Items: []pack.Item{}}
	entities := planningSourceEntities(source)
	if len(entities) == 0 {
		return nil, fmt.Errorf("planning source requires entity or entities")
	}
	for _, entity := range entities {
		part, err := planningListDoc(ctx, service, entity)
		if err != nil {
			return nil, err
		}
		doc.Items = append(doc.Items, part.Items...)
	}
	return doc, nil
}

func planningListDoc(ctx context.Context, service planning.API, entity string) (*pack.ListDoc, error) {
	doc := &pack.ListDoc{Items: []pack.Item{}}
	switch entity {
	case "milestone_proposal":
		action, err := service.NextAction(ctx, planning.Actor{})
		if err != nil {
			return nil, err
		}
		if action.ProposalID == "" {
			return doc, nil
		}
		proposal, err := service.GetMilestoneProposal(ctx, action.ProposalID)
		if err != nil {
			return nil, err
		}
		doc.Items = append(doc.Items, pack.Item{
			"id": proposal.ID, "title": proposal.Title, "description": proposal.Description,
			"done_when": proposal.DoneWhen, "status": "pending_approval", "priority": 0,
			"item_ids": append([]string(nil), proposal.BacklogItemIDs...),
			"created":  formatPlanningTime(proposal.CreatedAt),
		})
	case "backlog":
		items, err := service.ListBacklog(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			doc.Items = append(doc.Items, pack.Item{
				"id": item.ID, "title": item.Title, "notes": item.Notes, "area": item.Area,
				"status": string(item.Status), "priority": item.Position,
				"milestone_ids": append([]string(nil), item.MilestoneIDs...),
				"created":       formatPlanningTime(item.CreatedAt),
				"updated":       formatPlanningTime(item.UpdatedAt),
			})
		}
	case "milestone":
		items, err := service.ListMilestones(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			doc.Items = append(doc.Items, pack.Item{
				"id": item.ID, "title": item.Title, "description": item.Description,
				"done_when": item.DoneWhen, "status": string(item.Status), "priority": item.Position,
				"item_ids": append([]string(nil), item.BacklogItemIDs...),
				"created":  formatPlanningTime(item.CreatedAt),
				"updated":  formatPlanningTime(item.UpdatedAt),
			})
		}
	default:
		return nil, fmt.Errorf("unsupported planning entity %q", entity)
	}
	return doc, nil
}

func formatPlanningTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func persistPlanningMutation(ctx context.Context, service planning.API, entity string, before, after *pack.ListDoc) (map[string]string, error) {
	if entity == "milestone" {
		return nil, fmt.Errorf("planning milestone mutations are unsupported; use lifecycle actions")
	}
	if entity != "backlog" {
		return nil, fmt.Errorf("unsupported planning entity %q", entity)
	}
	beforeByID := indexPlanningItems(before)
	afterByID := indexPlanningItems(after)
	var added, removed []string
	for id := range afterByID {
		if _, ok := beforeByID[id]; !ok {
			added = append(added, id)
		}
	}
	for id := range beforeByID {
		if _, ok := afterByID[id]; !ok {
			removed = append(removed, id)
		}
	}
	if len(added) > 1 || len(removed) > 1 || len(added) != 0 && len(removed) != 0 {
		return nil, fmt.Errorf("planning mutations must change one record at a time")
	}

	contentChanges, positionChanges, err := planningChanges(entity, beforeByID, afterByID)
	if err != nil {
		return nil, err
	}
	if len(added) == 1 {
		return nil, fmt.Errorf("planning backlog add is unsupported; draft backlog through the lifecycle")
	}
	if len(removed) == 1 {
		if len(contentChanges) != 0 || len(positionChanges) != 0 {
			return nil, fmt.Errorf("planning delete cannot include changes to remaining records")
		}
		return nil, service.RemoveBacklog(ctx, removed[0])
	}
	if len(contentChanges) > 1 || len(contentChanges) != 0 && len(positionChanges) != 0 {
		return nil, fmt.Errorf("planning mutations must change one record at a time")
	}
	if len(contentChanges) == 1 {
		id := contentChanges[0]
		_, err := service.UpdateBacklog(ctx, backlogFromItem(afterByID[id], true))
		return nil, err
	}
	if len(positionChanges) == 0 {
		return nil, nil
	}
	return nil, persistPlanningReorder(ctx, service, entity, before, after)
}

func planningChanges(entity string, before, after map[string]pack.Item) ([]string, []string, error) {
	if entity != "backlog" {
		return nil, nil, fmt.Errorf("planning %s mutations are unsupported", entity)
	}
	allowed := map[string]bool{"title": true}
	ignored := map[string]bool{"id": true, "created": true, "updated": true}
	allowed["notes"] = true
	allowed["area"] = true
	ignored["milestone_ids"] = true
	var content, positions []string
	for id, oldItem := range before {
		newItem, ok := after[id]
		if !ok {
			continue
		}
		if itemPosition(oldItem["priority"]) != itemPosition(newItem["priority"]) {
			positions = append(positions, id)
		}
		keys := make(map[string]bool, len(oldItem)+len(newItem))
		for key := range oldItem {
			keys[key] = true
		}
		for key := range newItem {
			keys[key] = true
		}
		changed := false
		for key := range keys {
			if key == "priority" || !planningValueChanged(oldItem[key], newItem[key]) {
				continue
			}
			if ignored[key] {
				return nil, nil, fmt.Errorf("unsupported planning %s field %q", entity, key)
			}
			if !allowed[key] {
				return nil, nil, fmt.Errorf("unsupported planning %s field %q", entity, key)
			}
			changed = true
		}
		if changed {
			content = append(content, id)
		}
	}
	return content, positions, nil
}

func planningValueChanged(left, right any) bool {
	return !reflect.DeepEqual(left, right)
}

func indexPlanningItems(doc *pack.ListDoc) map[string]pack.Item {
	items := make(map[string]pack.Item, len(doc.Items))
	for _, item := range doc.Items {
		items[itemString(item, "id")] = item
	}
	return items
}

func cloneListDoc(doc *pack.ListDoc) *pack.ListDoc {
	clone := &pack.ListDoc{Items: make([]pack.Item, 0, len(doc.Items))}
	for _, item := range doc.Items {
		copyItem := make(pack.Item, len(item))
		for key, value := range item {
			switch typed := value.(type) {
			case []string:
				copyItem[key] = append([]string(nil), typed...)
			case []any:
				copyItem[key] = append([]any(nil), typed...)
			default:
				copyItem[key] = value
			}
		}
		clone.Items = append(clone.Items, copyItem)
	}
	return clone
}

func backlogFromItem(item pack.Item, includeID bool) planning.BacklogItem {
	result := planning.BacklogItem{
		Title: itemString(item, "title"), Notes: itemString(item, "notes"), Area: itemString(item, "area"),
		Status: planning.BacklogStatus(itemString(item, "status")), Position: itemPosition(item["priority"]),
	}
	if includeID {
		result.ID = itemString(item, "id")
	}
	return result
}

func itemString(item pack.Item, field string) string {
	value := item[field]
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

func itemStrings(value any) []string {
	var result []string
	switch values := value.(type) {
	case []string:
		result = append(result, values...)
	case []any:
		for _, value := range values {
			result = append(result, fmt.Sprint(value))
		}
	case string:
		if values != "" {
			result = append(result, values)
		}
	}
	return result
}

func itemPosition(value any) int {
	switch position := value.(type) {
	case int:
		return position
	case int64:
		return int(position)
	case float64:
		return int(position)
	case string:
		result, _ := strconv.Atoi(position)
		return result
	default:
		return 0
	}
}

func persistPlanningReorder(ctx context.Context, service planning.API, entity string, before, after *pack.ListDoc) error {
	if entity != "backlog" {
		return fmt.Errorf("planning %s reorder is unsupported", entity)
	}
	current := planningOrder(before)
	target := planningOrder(after)
	if len(current) != len(target) {
		return fmt.Errorf("planning reorder changed the record set")
	}
	for position, wanted := range target {
		if current[position] == wanted {
			continue
		}
		found := -1
		for i := position + 1; i < len(current); i++ {
			if current[i] == wanted {
				found = i
				break
			}
		}
		if found < 0 {
			return fmt.Errorf("planning reorder contains unknown record %q", wanted)
		}
		err := service.ReorderBacklog(ctx, wanted, position+1)
		if err != nil {
			return err
		}
		copy(current[position+1:found+1], current[position:found])
		current[position] = wanted
	}
	return nil
}

func planningOrder(doc *pack.ListDoc) []string {
	items := doc.Sorted("priority")
	result := make([]string, 0, len(items))
	for _, item := range items {
		result = append(result, itemString(item, "id"))
	}
	return result
}

func (a *App) startInitConfirm() {
	ws := a.rt.Cfg.Runtime.Workspace
	a.openPick(pickInit, "Initialize Forge project?", []pickItem{
		{ID: "yes", Title: "Yes, create .forge here", Desc: ws},
		{ID: "no", Title: "Not now", Desc: "Don't save pack data"},
	})
}

func (a *App) finishInit(id string) {
	a.closeOverlay()
	if id != "yes" {
		a.pendingMut = nil
		a.announceWarning("Save cancelled; run /init to enable pack data")
		return
	}
	if err := project.Init(a.rt.Cfg.Runtime.Workspace); err != nil {
		a.pendingMut = nil
		a.announceError(err.Error())
		return
	}
	a.announceSuccess("Project initialized")
	a.refreshUISnapshotAsync()
	fn := a.pendingMut
	a.pendingMut = nil
	if fn != nil {
		a.mutateView(fn)
	}
}

func (a *App) startWorkflow(name string, input graph.State, next string, stay bool) {
	a.startWorkflowSequence(name, input, next, stay, nil, 1, 0, false)
}

func (a *App) startWorkflowSequence(name string, input graph.State, next string, stay bool, continuations map[string]string, maxOperations, maxTurnRollovers int, resumeClaims bool) {
	if !stay {
		a.closeOverlay()
	}
	if !project.Initialized(a.rt.Cfg.Runtime.Workspace) {
		a.startInitConfirm()
		return
	}
	g, err := a.rt.LoadGraph(name)
	if err != nil {
		a.announceError(err.Error())
		return
	}
	if runtime.GraphNeedsModel(g) && !a.rt.HasModel() {
		a.announceWarning("No model loaded; /connect first")
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	recoveryActor := planning.Actor{AgentID: "local-user", SessionID: a.SessionID(), Human: true}
	ctx = authz.WithPrincipal(ctx, authz.Principal{AgentID: recoveryActor.AgentID, SessionID: recoveryActor.SessionID, Human: true})
	a.cancel = cancel
	a.busy = true
	a.activeStartedAt = time.Now()
	a.status = "running " + name
	rt := a.rt
	sess := a.sess
	a.worker(func(context.Context) {
		if maxOperations <= 0 {
			maxOperations = 8
		}
		workflow := name
		workflowInput := input
		var st graph.State
		var err error
		operations := 0
		continuationPending := false
		actionAttempts := make(map[planning.NextAction]int)
		resumeRunID := ""
		if resumeClaims {
			planningService, planningErr := rt.PlanningService(ctx)
			if planningErr != nil {
				err = planningErr
			} else {
				resumeRunID, err = resumableClaimRunID(ctx, planningService, rt.Store.LoadRun, recoveryActor)
			}
		}
		for operations < maxOperations {
			if err != nil {
				break
			}
			continuationPending = false
			start := func() (string, graph.State, error) {
				return rt.RunGraphFile(ctx, sess, workflow, workflowInput)
			}
			resume := func(runID string) (graph.State, error) {
				return rt.Resume(ctx, runID)
			}
			_, st, err = runWorkflowOperation(start, resume, resumeRunID, maxTurnRollovers)
			resumeRunID = ""
			operations++
			if err != nil || len(continuations) == 0 {
				break
			}
			planningService, planningErr := rt.PlanningService(ctx)
			if planningErr != nil {
				err = planningErr
				break
			}
			action, planningErr := planningService.NextAction(ctx, planning.Actor{})
			if planningErr != nil {
				err = planningErr
				break
			}
			if action.Kind == planning.ActionProjectComplete {
				projectState, projectErr := planningService.GetProject(ctx)
				if projectErr != nil {
					err = projectErr
					break
				}
				if projectState.Status == planning.ProjectComplete {
					break
				}
			}
			actionAttempts[action]++
			if actionAttempts[action] >= 8 {
				err = fmt.Errorf("workflow made no lifecycle progress after %d attempts at %s", actionAttempts[action], action.Kind)
				break
			}
			nextWorkflow := continuations[string(action.Kind)]
			if nextWorkflow == "" {
				break
			}
			if nextWorkflow != workflow {
				nextInput := make(graph.State, len(workflowInput))
				for key, value := range workflowInput {
					nextInput[key] = value
				}
				nextInput["args"] = ""
				workflowInput = nextInput
			}
			workflow = nextWorkflow
			continuationPending = true
		}
		if err == nil && continuationPending {
			err = fmt.Errorf("workflow continuation limit reached after %d operations", maxOperations)
		}
		note := ""
		if st != nil {
			if v, ok := st["error"]; ok {
				note = fmt.Sprint(v)
			} else if v, ok := st["result"]; ok {
				note = fmt.Sprint(v)
			}
		}
		if err == nil {
			rt.Events.Publish(event.New(event.WorkflowCompleted, "workflow/"+name, "", sess.ID, map[string]any{
				"workflow": name, "operations": operations,
			}))
		}
		a.post(func() {
			a.busy = false
			a.cancelling = false
			a.cancel = nil
			a.status = "ready"
			if err != nil {
				a.discardIncompleteModelBlocks()
			} else {
				a.reconcileTranscriptFromSession()
			}
			if err != nil && !errors.Is(err, context.Canceled) {
				a.err = err.Error()
				if !a.lastIsError(err.Error()) {
					a.add("error", name+": "+err.Error())
				}
			} else if errors.Is(err, context.Canceled) {
				a.err = ""
			} else {
				a.err = ""
				if n := expandNext(next, stateID(input)); n != "" {
					a.add("system", n)
				}
			}
			if note != "" && !a.lastIsError(note) {
				if err == nil || note != err.Error() {
					a.add("system", note)
				}
			}
		})
	})
}

type workflowStart func() (string, graph.State, error)
type workflowResume func(string) (graph.State, error)

func runWorkflowOperation(start workflowStart, resume workflowResume, resumeRunID string, maxTurnRollovers int) (string, graph.State, error) {
	runID := resumeRunID
	var st graph.State
	var err error
	if runID == "" {
		runID, st, err = start()
	} else {
		st, err = resume(runID)
	}
	rollovers := 0
	for isRecoverableWorkflowError(err) && rollovers < maxTurnRollovers {
		st, err = resume(runID)
		rollovers++
	}
	if isRecoverableWorkflowError(err) && maxTurnRollovers > 0 {
		err = fmt.Errorf("workflow exhausted %d recovery rollovers: %w", maxTurnRollovers, err)
	}
	return runID, st, err
}

func isMaxTurns(err error) bool {
	var target *ferr.Error
	return errors.As(err, &target) && target.Kind == ferr.KindRuntime && target.Code == "max_turns"
}

func isRecoverableWorkflowError(err error) bool {
	if isMaxTurns(err) {
		return true
	}
	var target *ferr.Error
	if !errors.As(err, &target) || !target.Retryable || target.Meta == nil {
		return false
	}
	safe, _ := target.Meta["safe_to_resume"].(bool)
	return safe
}

func resumableClaimRunID(ctx context.Context, service planning.API, loadRun func(context.Context, string) (*store.Run, error), recoveryActor planning.Actor) (string, error) {
	claims, err := service.ListOpenClaims(ctx)
	if err != nil {
		return "", fmt.Errorf("list open lifecycle claims: %w", err)
	}
	if len(claims) == 0 {
		return "", nil
	}
	if len(claims) != 1 {
		return "", fmt.Errorf("cannot automatically resume %d open lifecycle claims", len(claims))
	}
	runID := claims[0].Actor.RunID
	if runID == "" {
		if err := service.ReleaseClaim(ctx, claims[0].ID, recoveryActor); err != nil {
			return "", fmt.Errorf("release ownerless task claim %s: %w", claims[0].ID, err)
		}
		return "", nil
	}
	run, err := loadRun(ctx, runID)
	if err != nil {
		return "", fmt.Errorf("load owning workflow run %s: %w", runID, err)
	}
	if run != nil && run.Kind == "graph" && run.Status != "ok" {
		return runID, nil
	}
	if run != nil && run.Kind != "graph" && run.Status == "running" {
		return "", fmt.Errorf("open task claim %s is not owned by a resumable workflow run", claims[0].ID)
	}
	if err := service.ReleaseClaim(ctx, claims[0].ID, recoveryActor); err != nil {
		return "", fmt.Errorf("release orphaned task claim %s: %w", claims[0].ID, err)
	}
	return "", nil
}

func (a *App) pickNeed(cmd pack.Command, viewID string) {
	v, ok := a.rt.Packs.View(viewID)
	if !ok {
		a.announceError("No view " + viewID + "; run ./deploy.sh then retry " + cmd.Slash)
		return
	}
	path := pack.ResolvePath(a.rt.Cfg.Runtime.Workspace, v.Source.Path)
	doc, err := a.loadViewDoc(v, path)
	if err != nil {
		a.announceError(err.Error())
		return
	}
	items := make([]pickItem, 0)
	for _, it := range doc.Sorted(v.Source.Sort) {
		id := fmt.Sprint(it[idField(v)])
		title := pack.FormatTitle(v.Source.Title, it)
		items = append(items, pickItem{ID: id, Title: title, Desc: fmt.Sprint(it["status"])})
	}
	if len(items) == 0 {
		a.announceWarning("No " + viewID + " items; add one first")
		return
	}
	a.needCmd = cmd
	title := v.Title
	if title == "" {
		title = viewID
	}
	a.openPick(pickNeedItem, cmd.Slash+" — "+title, items)
}

func (a *App) dispatchPackCommand(cmd pack.Command, args string) {
	if cmd.InitWorkspace && !project.Initialized(a.rt.Cfg.Runtime.Workspace) {
		if err := project.Init(a.rt.Cfg.Runtime.Workspace); err != nil {
			a.announceError(err.Error())
			return
		}
		a.announceSuccess("Project initialized")
		a.refreshUISnapshotAsync()
	}
	fields := strings.Fields(args)
	if len(fields) > 0 && cmd.Subs != nil {
		if sub, ok := cmd.Subs[fields[0]]; ok {
			a.dispatchSub(cmd, sub, strings.Join(fields[1:], " "))
			return
		}
	}
	switch cmd.Kind {
	case pack.KindView:
		v, ok := a.rt.Packs.View(cmd.View)
		if !ok {
			a.announceError("Unknown view " + cmd.View)
			return
		}
		a.startPackView(v)
	case pack.KindAgent:
		prompt := cmd.Prompt
		if prompt == "" || prompt == "{{args}}" {
			prompt = args
		}
		if prompt == "" {
			prompt = cmd.Description
		}
		a.agent = cmd.Agent
		a.submit(prompt)
	case pack.KindWorkflow:
		if len(cmd.StartActions) > 0 {
			if !project.Initialized(a.rt.Cfg.Runtime.Workspace) {
				a.announceWarning(cmd.StartError)
				return
			}
			service, err := a.planningService(a.ctx)
			if err != nil {
				a.announceError(err.Error())
				return
			}
			action, err := service.NextAction(a.ctx, planning.Actor{})
			if err != nil {
				a.announceError(err.Error())
				return
			}
			if !slices.Contains(cmd.StartActions, string(action.Kind)) {
				message := cmd.StartError
				if message == "" {
					message = fmt.Sprintf("%s cannot start while the next lifecycle action is %s", cmd.Slash, action.Kind)
				}
				a.announceWarning(message)
				return
			}
		}
		if cmd.Need != "" && strings.TrimSpace(args) == "" {
			a.pickNeed(cmd, cmd.Need)
			return
		}
		a.startWorkflowSequence(cmd.Workflow, commandInput(cmd, args), cmd.Next, false, cmd.Continue, cmd.MaxOperations, cmd.MaxTurnRollovers, cmd.ResumeClaims)
	case pack.KindPrompt:
		text := cmd.Prompt
		if args != "" {
			text = strings.TrimSpace(text + "\n" + args)
		}
		a.submit(text)
	default:
		if cmd.View != "" {
			if v, ok := a.rt.Packs.View(cmd.View); ok {
				a.startPackView(v)
				return
			}
		}
		a.announceWarning("Unhandled command " + cmd.Slash)
	}
}

func (a *App) dispatchSub(cmd pack.Command, sub pack.SubCmd, rest string) {
	v, ok := a.rt.Packs.View(cmd.View)
	if !ok {
		a.announceError("Unknown view")
		return
	}
	a.pview = packView{spec: v, path: pack.ResolvePath(a.rt.Cfg.Runtime.Workspace, v.Source.Path)}
	switch sub.Type {
	case "action":
		for _, action := range v.Actions {
			if action.ID == sub.Action {
				a.dispatchViewAction(action)
				return
			}
		}
		a.announceError("Unknown view action " + sub.Action)
	case "add":
		field := sub.Field
		if field == "" {
			field = "title"
		}
		a.mutateView(func(d *pack.ListDoc) string {
			it := d.Add(v, map[string]string{field: rest})
			return "added " + fmt.Sprint(it["id"]) + " " + rest
		})
	case "delete":
		a.mutateView(func(d *pack.ListDoc) string {
			if d.Remove(idField(v), rest) {
				return "removed " + rest
			}
			return "not found"
		})
	case "echo", "list":
		doc, err := a.loadViewDoc(v, a.pview.path)
		if err != nil {
			a.announceError(err.Error())
			return
		}
		var b strings.Builder
		for _, it := range doc.Sorted(v.Source.Sort) {
			b.WriteString(pack.FormatTitle(v.Source.Title, it))
			b.WriteByte('\n')
		}
		if b.Len() == 0 {
			b.WriteString("(empty)")
		}
		title := v.Title
		if title == "" {
			title = cmd.Slash
		}
		a.showHelpTopic(help.Topic{ID: "pack-list", Title: title, Body: b.String()})
	default:
		a.startPackView(v)
	}
}

func (a *App) startSetup() {
	if a.setup == nil || len(a.setup.Recipes) == 0 {
		a.announceWarning("Setup recipes missing; keep packs/setup in git or run ./deploy.sh")
		return
	}
	ws := a.rt.Cfg.Runtime.Workspace
	if !project.Initialized(ws) {
		a.startInitConfirm()
		return
	}
	a.setupItems = a.setup.Scan(ws)
	items := make([]pickItem, 0, len(a.setupItems))
	for i, it := range a.setupItems {
		st := "miss"
		if it.Have {
			st = "ok"
		}
		desc := it.Why
		if !it.Have && it.Command != "" {
			desc = it.Manager + ": " + it.Command
		}
		if desc == "" {
			desc = it.Stack
		}
		items = append(items, pickItem{ID: fmt.Sprintf("%d", i), Title: st + "  " + it.Bin, Desc: desc})
	}
	if len(items) == 0 {
		a.announceInfo("No stacks detected from project files, globs, or documentation")
		return
	}
	a.openPick(pickSetup, "Setup — enter to install missing", items)
}

func (a *App) setupPicked(id string) {
	var idx int
	if _, err := fmt.Sscanf(id, "%d", &idx); err != nil || idx < 0 || idx >= len(a.setupItems) {
		return
	}
	it := a.setupItems[idx]
	if it.Have {
		a.announceInfo(it.Bin + " already on PATH")
		a.startSetup()
		return
	}
	if it.Command == "" {
		a.announceError("No install recipe for " + it.Bin + "; add install: to packs/setup/recipes")
		a.closeOverlay()
		return
	}
	a.setupPend = it
	a.openPick(pickSetupConfirm, "Install "+it.Bin+"?", []pickItem{
		{ID: "yes", Title: "Yes, run this", Desc: it.Command},
		{ID: "no", Title: "Cancel", Desc: "do not install"},
	})
}

func (a *App) setupConfirm(id string) {
	if id != "yes" {
		a.setupPend = setup.Item{}
		a.startSetup()
		return
	}
	cmd := a.setupPend.Command
	intel := a.setupPend.Intel
	ws := a.rt.Cfg.Runtime.Workspace
	a.closeOverlay()
	a.status = "installing"
	a.announceInfo("Running " + cmd)
	a.worker(func(parent context.Context) {
		ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
		defer cancel()
		out, err := setup.Install(ctx, a.rt.Host, ws, cmd)
		if err == nil {
			_ = setup.EnableIntel(ws, intel)
		}
		a.post(func() {
			a.status = "ready"
			if err != nil {
				a.err = ""
				a.announceError(err.Error())
				body := err.Error()
				if out != "" {
					body += "\n\n" + out
				}
				a.showHelpTopic(help.Topic{ID: "setup-output", Title: "Setup failed", Body: body})
				return
			} else {
				a.err = ""
				a.announceSuccess("Installed")
				if out != "" {
					a.showHelpTopic(help.Topic{ID: "setup-output", Title: "Setup output", Body: out})
					return
				}
			}
			a.startSetup()
		})
	})
}

func readArtifacts(ws string, v pack.View, id string) string {
	paths := v.Detail
	if len(paths) == 0 {
		return ""
	}
	vars := map[string]any{"id": id}
	var b strings.Builder
	for _, p := range paths {
		p = tpl.Expand(p, vars)
		raw, err := os.ReadFile(filepath.Join(ws, p))
		if err != nil {
			continue
		}
		fmt.Fprintf(&b, "--- %s ---\n%s\n", p, strings.TrimSpace(string(raw)))
	}
	return strings.TrimSpace(b.String())
}
