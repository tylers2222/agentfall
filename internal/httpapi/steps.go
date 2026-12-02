package httpapi

import (
	"path"
	"slices"
	"strings"
)

// Steps: an agent's own spans (Claude Code's claude_code.*, or any GenAI
// span) under a task would be hundreds of rows. They are folded into the
// task's row instead, as Steps. A task is a span that carries work.* or
// task.* attributes. A span is a step of a task when:
//   - its parent is the task (or a step of it) and its service differs from
//     the task's, its name starts with claude_code., or it has gen_ai.* or
//     span.type attributes; anything below a step is a step too;
//   - or its parent is not stored (yet) and it names the task in
//     work.task.span_id. Exporters that send spans only when they end (Claude
//     Code) leave the steps' parent, an agent turn, open for the whole run,
//     so this is how their steps reach the task while it runs. Once the
//     parent arrives, the parent decides.
// A span whose parent is not stored, that names no task, and whose service
// is not a task's goes into one "Unattached steps" row, not to the top
// level. Traces with no task spans are unchanged.

// AttrTaskSpanID names the task span a step belongs to.
const AttrTaskSpanID = "work.task.span_id"

const unattachedID = "steps:unattached"

// stepView is one agent step shown inside its task's bar.
type stepView struct {
	ID     string  `json:"id"`
	Start  float64 `json:"start"` // ms from trace start
	End    float64 `json:"end"`
	Kind   string  `json:"kind"` // tool, llm, hook or other
	Name   string  `json:"name"` // tool name, model, hook or span title
	Arg    string  `json:"arg,omitempty"`
	Status string  `json:"status"` // ok, error or running
	Tokens int64   `json:"tokens,omitempty"`
}

// isTaskSpan reports whether a span is a unit of assigned work. A span that
// names its task (work.task.span_id), or an agent's own span (claude_code.*
// or span.type), is a step, even if it carries task.* attributes copied from
// its resource.
func isTaskSpan(name string, a map[string]any) bool {
	if _, ok := a[AttrTaskSpanID]; ok {
		return false
	}
	if _, ok := a["span.type"]; ok || strings.HasPrefix(name, "claude_code.") {
		return false
	}
	for k := range a {
		if strings.HasPrefix(k, "work.") || strings.HasPrefix(k, "task.") {
			return true
		}
	}
	return false
}

func looksLikeStep(s, task traceSpanView) bool {
	if s.Service != task.Service || strings.HasPrefix(s.Label, "claude_code.") || strings.HasPrefix(s.Title, "claude_code.") {
		return true
	}
	if _, ok := s.Attributes["span.type"]; ok {
		return true
	}
	for k := range s.Attributes {
		if strings.HasPrefix(k, "gen_ai.") && k != "gen_ai.agent.name" {
			return true
		}
	}
	return false
}

// extractSteps removes step spans from spans and attaches the visible ones
// to their task, or to one "Unattached steps" row. Container steps (an agent
// turn) and the parts of a tool call (its execution, a permission wait) are
// folded away.
func extractSteps(spans []traceSpanView) []traceSpanView {
	index := make(map[string]int, len(spans))
	taskServices := map[string]bool{}
	for i, s := range spans {
		index[s.ID] = i
		if s.Task {
			taskServices[s.Service] = true
		}
	}
	if len(taskServices) == 0 {
		return spans
	}
	const unknown, no, unattached = -2, -1, -3
	task := make([]int, len(spans)) // the task a step belongs to, unattached, or no
	for i := range task {
		task[i] = unknown
	}
	isTask := func(j int) bool { return spans[j].Task }
	var resolve func(i, depth int) int
	resolve = func(i, depth int) int {
		if task[i] != unknown {
			return task[i]
		}
		task[i] = no
		if spans[i].Task || depth > 256 {
			return no
		}
		sp := spans[i]
		p, parentKnown := index[sp.ParentID]
		if p == i {
			parentKnown = false
		}
		t := no
		if parentKnown {
			if isTask(p) {
				if looksLikeStep(sp, spans[p]) {
					t = p
				}
			} else {
				t = resolve(p, depth+1)
			}
		}
		if t == no {
			if j, ok := index[attrText(sp.Attributes, AttrTaskSpanID)]; ok && isTask(j) {
				t = j
			} else if !parentKnown && sp.ParentID != "" && !taskServices[sp.Service] {
				t = unattached
			}
		}
		task[i] = t
		return t
	}
	var loose []stepView
	for i, s := range spans {
		t := resolve(i, 0)
		if t == no || isContainerStep(s) || strings.HasPrefix(attrText(s.Attributes, "span.type"), "tool.") {
			continue
		}
		if p, ok := index[s.ParentID]; ok && task[p] != no && stepKind(spans[p]) == "tool" {
			continue
		}
		if t == unattached {
			loose = append(loose, toStep(s))
		} else {
			spans[t].Steps = append(spans[t].Steps, toStep(s))
			// A task with no worker of its own takes its agent's (worker.id
			// on the step, often a resource attribute of the agent's spans).
			if spans[t].Worker == "" && attrText(s.Attributes, "worker.id") != "" {
				spans[t].Worker = workerLabel(s.Attributes, spans[t].Actor)
			}
		}
	}
	out := spans[:0]
	for i, s := range spans {
		if task[i] == no {
			sortSteps(s.Steps)
			out = append(out, s)
		}
	}
	if len(loose) > 0 {
		sortSteps(loose)
		row := traceSpanView{ID: unattachedID, Label: "Unattached steps", Title: "Unattached steps", Kind: "io", Status: "ok",
			Start: loose[0].Start, Detail: plural(len(loose), "step") + " with no known task", Steps: loose}
		for _, st := range loose {
			row.End = max(row.End, st.End)
		}
		out = append(out, row)
	}
	return out
}

func sortSteps(steps []stepView) {
	slices.SortStableFunc(steps, func(a, b stepView) int {
		switch {
		case a.Start < b.Start:
			return -1
		case a.Start > b.Start:
			return 1
		}
		return 0
	})
}

func isContainerStep(s traceSpanView) bool {
	switch attrText(s.Attributes, "span.type") {
	case "interaction", "agent", "session":
		return true
	}
	switch attrText(s.Attributes, "gen_ai.operation.name") {
	case "invoke_agent", "create_agent", "invoke_workflow":
		return true
	}
	return false
}

func stepKind(s traceSpanView) string {
	a := s.Attributes
	st := attrText(a, "span.type")
	op := attrText(a, "gen_ai.operation.name")
	switch {
	case st == "llm_request" || strings.HasSuffix(s.Label, "llm_request"),
		op == "chat" || op == "text_completion" || op == "generate_content":
		return "llm"
	case st == "tool" || op == "execute_tool" || attrText(a, "tool_name") != "":
		return "tool"
	case st == "hook" || strings.HasSuffix(s.Label, ".hook"):
		return "hook"
	}
	return "other"
}

// stepArgKeys are the attributes that say what a tool call acted on, in order.
var stepArgKeys = []string{"full_command", "command", "file_path", "path", "pattern", "url", "query", "description", "gen_ai.tool.call.arguments"}

func toStep(s traceSpanView) stepView {
	a := s.Attributes
	st := stepView{ID: s.ID, Start: s.Start, End: s.End, Kind: stepKind(s), Status: s.Status}
	switch {
	case s.Running:
		st.Status = "running"
	case s.Status == "error", a["success"] == false:
		st.Status = "error"
	default:
		st.Status = "ok"
	}
	st.Tokens = s.Tokens + attrInt(a, "input_tokens") + attrInt(a, "output_tokens")
	switch st.Kind {
	case "tool":
		st.Name = firstNonEmpty(attrText(a, "tool_name"), attrText(a, "gen_ai.tool.name"), s.Title)
		for _, k := range stepArgKeys {
			if v := attrText(a, k); v != "" {
				if k == "file_path" || k == "path" {
					v = path.Base(v)
				}
				st.Arg = oneLine(v, 120)
				break
			}
		}
	case "llm":
		st.Name = firstNonEmpty(attrText(a, "model"), attrText(a, "gen_ai.request.model"), "LLM")
	case "hook":
		st.Name = firstNonEmpty(attrText(a, "hook_name"), attrText(a, "hook_event"), attrText(a, "hook.name"), "hook")
	default:
		st.Name = strings.TrimPrefix(s.Title, "claude_code.")
	}
	return st
}

// oneLine collapses whitespace and cuts s to max runes.
func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		return string(r[:max-1]) + "…"
	}
	return s
}

// workerLabel is the short worker chip: worker.id, else host.name.
// A trailing number becomes W<n>; otherwise the value without a leading
// "<actor>-".
func workerLabel(a map[string]any, actor string) string {
	v := firstNonEmpty(attrText(a, "worker.id"), attrText(a, "host.name"))
	if v == "" {
		return ""
	}
	i := len(v)
	for i > 0 && v[i-1] >= '0' && v[i-1] <= '9' {
		i--
	}
	if i < len(v) && len(v)-i <= 3 {
		n := strings.TrimLeft(v[i:], "0")
		return "W" + firstNonEmpty(n, "0")
	}
	if actor != "" && len(v) > len(actor)+1 && strings.EqualFold(v[:len(actor)], actor) && strings.ContainsRune("-_.:/", rune(v[len(actor)])) {
		v = v[len(actor)+1:]
	}
	return oneLine(v, 10)
}
