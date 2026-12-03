package httpapi

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tylers2222/agentfall/internal/domain"
)

// Attributes this binary reads. Standard OpenTelemetry names are used where
// they exist (GenAI and VCS semantic conventions); work.* fills the gaps for
// grouping agent work into features and PRs. Every one is optional.
const (
	AttrFeature = "work.feature" // groups spans under one synthesized "Feature" row per trace
	AttrTitle   = "work.title"   // names the whole trace; also the row's title when task.title is not set
	AttrKind    = "work.kind"    // free-form: plan, slice, integrate, qa, ... ; "feature" marks an explicit feature row
	AttrPR      = "work.pr"      // PR number, "owner/name#N" or a PR URL
	AttrBranch  = "work.branch"  // branch, when vcs.ref.head.name is not set

	AttrVCSChange  = "vcs.change.id"       // standard alternative to work.pr
	AttrVCSBranch  = "vcs.ref.head.name"   // standard alternative to work.branch
	AttrVCSRepo    = "vcs.repository.name" // narrows PR lookup when several repos are polled
	AttrVCSRepoURL = "vcs.repository.url.full"

	AttrDetail  = "work.detail"  // one-line result shown on the row, e.g. "12 matches"
	AttrAttempt = "work.attempt" // retry attempt number, 1-based; >1 shows a ×n chip
	AttrCached  = "work.cached"  // true: the span returned without doing the work
)

// viewOptions are the inputs that are not stored data.
type viewOptions struct {
	now        time.Time
	staleAfter time.Duration // a running span with no write for this long is shown as stale
	prs        prIndex
	known      map[string]bool // linked traces that are stored
}

// traceView is the shape the frontend's <AgentTrace> component consumes.
type traceView struct {
	TraceID  string          `json:"traceId"`
	RunID    string          `json:"runId"`
	Title    string          `json:"title"`
	Features []string        `json:"features,omitempty"`
	Model    string          `json:"model,omitempty"`
	Service  string          `json:"service,omitempty"`
	Start    time.Time       `json:"start"`
	Duration float64         `json:"duration"`         // ms
	IdleMs   float64         `json:"idleMs,omitempty"` // part of Duration when no task ran
	Breaks   []breakView     `json:"breaks,omitempty"` // long idle stretches, drawn as narrow breaks
	Running  int             `json:"running"`
	Errors   int             `json:"errors"`
	Spans    []traceSpanView `json:"spans"`
}

// breakView is a long stretch with no task running, in ms from trace start.
type breakView struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// linkView is a span link. Known reports whether the linked trace is stored,
// so the UI only offers a link it can open.
type linkView struct {
	TraceID string `json:"traceId"`
	SpanID  string `json:"spanId"`
	Known   bool   `json:"known"`
}

// traceSpanView mirrors TraceSpan in web/src/components/ui/agent-trace.tsx,
// plus fields the side panel shows.
type traceSpanView struct {
	ID       string  `json:"id"`
	Label    string  `json:"label"`
	Start    float64 `json:"start"` // ms from trace start
	End      float64 `json:"end"`
	Kind     string  `json:"kind"`
	Status   string  `json:"status"`
	ParentID string  `json:"parentId,omitempty"`
	Detail   string  `json:"detail,omitempty"`
	Tokens   int64   `json:"tokens,omitempty"`
	Attempt  int64   `json:"attempt,omitempty"`

	// Actor is who did the work: gen_ai.agent.name, else task.role, else
	// the service. Title is the name without a leading "<actor> · " or
	// "<kind> · ". Synthesized feature rows have no actor.
	Actor    string     `json:"actor,omitempty"`
	Title    string     `json:"title,omitempty"`
	WorkKind string     `json:"workKind,omitempty"`
	PR       *prBadge   `json:"pr,omitempty"`
	Links    []linkView `json:"links,omitempty"`
	Running  bool       `json:"running,omitempty"`
	// Task marks a unit of assigned work (work.* / task.* attributes).
	// Worker is its short worker chip, Steps the agent's own spans in it.
	Task   bool       `json:"task,omitempty"`
	Worker string     `json:"worker,omitempty"`
	Steps  []stepView `json:"steps,omitempty"`

	// For the details panel. Synthesized feature rows have none of these.
	StartTime     *time.Time     `json:"startTime,omitempty"`
	StatusMessage string         `json:"statusMessage,omitempty"`
	Service       string         `json:"service,omitempty"`
	Attributes    map[string]any `json:"attributes,omitempty"`

	feature string    // work.feature, for grouping
	start   time.Time // absolute times, for sizing synthesized rows
	end     time.Time
}

type prBadge struct {
	Number int    `json:"number"`
	URL    string `json:"url,omitempty"`
	State  string `json:"state,omitempty"`
	BasePR int    `json:"basePr,omitempty"`
}

func buildTraceView(traceID string, spans []domain.Span, o viewOptions) traceView {
	v := traceView{TraceID: traceID, RunID: shortID(traceID), Spans: make([]traceSpanView, 0, len(spans)+1)}
	if len(spans) == 0 {
		return v
	}
	slices.SortFunc(spans, func(a, b domain.Span) int { return a.Start.Compare(b.Start) })
	t0 := spans[0].Start
	v.Start = t0

	var end time.Time
	for _, s := range spans {
		if v.Service == "" {
			v.Service = s.Service
		}
		if v.Model == "" {
			v.Model = attrText(s.Attributes, "gen_ai.request.model")
		}
		sv := spanView(s, t0, o)
		if sv.end.After(end) {
			end = sv.end
		}
		v.Spans = append(v.Spans, sv)
	}
	// Steps count toward the run's length, not toward its running/failed
	// tallies: a failed tool call inside a task that recovered is not a
	// failed run.
	v.Spans = extractSteps(v.Spans)
	var busy []domain.Interval
	for _, sv := range v.Spans {
		if sv.Task {
			busy = append(busy, domain.Interval{Start: sv.start.UnixNano(), End: sv.end.UnixNano()})
		}
		if sv.Running {
			v.Running++
		} else if sv.Status == "error" {
			v.Errors++
		}
	}
	v.Spans, v.Features = groupFeatures(v.Spans, t0)
	slices.Sort(v.Features)
	v.Duration = ms(end.Sub(t0))
	breaks, idle := domain.IdleBreaks(busy, t0.UnixNano(), end.UnixNano())
	v.IdleMs = ms(idle)
	for _, b := range breaks {
		v.Breaks = append(v.Breaks, breakView{ms(time.Duration(b.Start - t0.UnixNano())), ms(time.Duration(b.End - t0.UnixNano()))})
	}
	v.Title = traceTitle(v.Features, spans)
	return v
}

// groupFeatures puts every work.feature group under one row. The row is the
// group's span with work.kind=feature if there is one, otherwise a
// synthesized span covering the group. The group's top spans (members with
// no member ancestor) are re-parented under that row; every other span keeps
// its own parent. A parent that is not in the trace counts as no parent.
func groupFeatures(spans []traceSpanView, t0 time.Time) ([]traceSpanView, []string) {
	index := make(map[string]int, len(spans))
	for i, s := range spans {
		index[s.ID] = i
	}
	for i := range spans {
		if _, ok := index[spans[i].ParentID]; !ok {
			spans[i].ParentID = "" // orphan: top level of the trace
		}
	}

	var features []string
	members := map[string][]int{}
	for i, s := range spans {
		if s.feature == "" {
			continue
		}
		if _, seen := members[s.feature]; !seen {
			features = append(features, s.feature)
		}
		members[s.feature] = append(members[s.feature], i)
	}

	var synthesized []traceSpanView
	for _, f := range features {
		idx := members[f]
		rootID, explicit := "", -1
		for _, i := range idx {
			if spans[i].WorkKind == "feature" {
				explicit, rootID = i, spans[i].ID
				break
			}
		}
		if explicit < 0 {
			rootID = "work.feature:" + f // not hex, so it never collides with a real span id
		}

		// Tops: members that have no member ancestor (cycle-safe walk).
		var tops []int
		for _, i := range idx {
			if i == explicit || hasAncestor(spans, index, i, f) {
				continue
			}
			tops = append(tops, i)
		}

		if explicit >= 0 {
			for _, i := range tops {
				if !isAncestor(spans, index, i, explicit) { // never make the root its own descendant
					spans[i].ParentID = rootID
				}
			}
			continue
		}

		root := traceSpanView{ID: rootID, Label: "Feature " + f, Kind: "agent", Status: "ok", WorkKind: "feature", feature: f}
		parent, shared := "", true
		running, failed := 0, 0
		for n, i := range idx {
			s := spans[i]
			if n == 0 || s.start.Before(root.start) {
				root.start = s.start
			}
			if s.end.After(root.end) {
				root.end = s.end
			}
			if s.Running {
				running++
			} else if s.Status == "error" {
				failed++
			}
		}
		for n, i := range tops {
			if n == 0 {
				parent = spans[i].ParentID
			} else if spans[i].ParentID != parent {
				shared = false
			}
			spans[i].ParentID = rootID
		}
		if shared {
			root.ParentID = parent // all tops came from one span: keep the feature under it
		}
		root.Start, root.End = ms(root.start.Sub(t0)), ms(root.end.Sub(t0))
		root.Running = running > 0
		switch {
		case failed > 0:
			root.Status = "error"
		case running > 0:
			root.Status = "running"
		}
		root.Detail = groupDetail(len(idx), running, failed)
		synthesized = append(synthesized, root)
	}
	return append(synthesized, spans...), features
}

// hasAncestor reports whether span i has an ancestor in feature f.
func hasAncestor(spans []traceSpanView, index map[string]int, i int, f string) bool {
	seen := map[int]bool{i: true}
	for p, ok := index[spans[i].ParentID]; ok && !seen[p]; p, ok = index[spans[p].ParentID] {
		if spans[p].feature == f {
			return true
		}
		seen[p] = true
	}
	return false
}

// isAncestor reports whether span a is an ancestor of span d.
func isAncestor(spans []traceSpanView, index map[string]int, a, d int) bool {
	seen := map[int]bool{d: true}
	for p, ok := index[spans[d].ParentID]; ok && !seen[p]; p, ok = index[spans[p].ParentID] {
		if p == a {
			return true
		}
		seen[p] = true
	}
	return false
}

func groupDetail(n, running, failed int) string {
	parts := []string{plural(n, "span")}
	if running > 0 {
		parts = append(parts, fmt.Sprintf("%d running", running))
	}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", failed))
	}
	return strings.Join(parts, " · ")
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// traceTitle is the first work.title in the trace, else its features, else its
// root span's title. ListTraces (internal/store) follows the same rule.
func traceTitle(features []string, sorted []domain.Span) string {
	var titled domain.Span
	for _, s := range sorted {
		if attrText(s.Attributes, AttrTitle) == "" {
			continue
		}
		if titled.SpanID == "" || (s.Start.Equal(titled.Start) && s.SpanID < titled.SpanID) {
			titled = s
		}
	}
	if titled.SpanID != "" {
		return attrText(titled.Attributes, AttrTitle)
	}
	switch {
	case len(features) == 1:
		return "Feature " + features[0]
	case len(features) > 1:
		return "Features " + strings.Join(features, ", ")
	}
	ids := make(map[string]bool, len(sorted))
	for _, s := range sorted {
		ids[s.SpanID] = true
	}
	for _, s := range sorted {
		if s.ParentSpanID == "" || !ids[s.ParentSpanID] {
			return spanTitle(s, spanActor(s))
		}
	}
	return spanTitle(sorted[0], spanActor(sorted[0]))
}

func spanView(s domain.Span, t0 time.Time, o viewOptions) traceSpanView {
	a := s.Attributes
	sv := traceSpanView{
		ID:       s.SpanID,
		ParentID: s.ParentSpanID,
		Start:    ms(s.Start.Sub(t0)),
		Status:   "ok",
		Tokens:   attrInt(a, "gen_ai.usage.input_tokens") + attrInt(a, "gen_ai.usage.output_tokens"),
		Attempt:  attrInt(a, AttrAttempt),
		WorkKind: attrText(a, AttrKind),
		feature:  attrText(a, AttrFeature),
		start:    s.Start,

		StatusMessage: s.StatusMessage,
		Service:       s.Service,
		Attributes:    a,
	}
	startTime := s.Start
	sv.StartTime = &startTime
	for _, l := range s.Links {
		sv.Links = append(sv.Links, linkView{TraceID: l.TraceID, SpanID: l.SpanID, Known: l.TraceID == s.TraceID || o.known[l.TraceID]})
	}
	sv.Kind, sv.Label = kindAndLabel(s)
	sv.Actor = spanActor(s)
	sv.Title = spanTitle(s, sv.Actor)
	if sv.Task = isTaskSpan(s.Name, a) && sv.WorkKind != "feature"; sv.Task {
		sv.Worker = workerLabel(a, sv.Actor)
	}
	if cached, _ := a[AttrCached].(bool); cached {
		sv.Status = "cached"
	}
	if s.Status == domain.StatusError {
		sv.Status = "error"
	}
	sv.PR = o.prs.find(a)

	// Timing: a running span grows to now, until it goes stale: no write for
	// three heartbeats, or for -stale-after when the producer sends none.
	end, state := s.End, ""
	staleAfter := domain.StaleAfter(s, o.staleAfter)
	switch {
	case !s.Running():
	case o.now.Sub(s.Received) > staleAfter:
		end = s.Received.Add(staleAfter)
		sv.Status = "error"
		state = "stale: no update for " + staleAfter.String()
	default:
		end = o.now
		sv.Running = true
		sv.Status = "running"
		state = "running"
	}
	if end.Before(s.Start) {
		end = s.Start
	}
	sv.End, sv.end = ms(end.Sub(t0)), end

	// Detail: the PR badge, then the most useful state.
	var parts []string
	if sv.PR != nil {
		badge := "PR #" + strconv.Itoa(sv.PR.Number)
		if sv.PR.BasePR != 0 {
			badge += " on #" + strconv.Itoa(sv.PR.BasePR)
		}
		parts = append(parts, badge)
	}
	switch {
	case state != "":
		parts = append(parts, state)
	case attrText(a, AttrDetail) != "":
		parts = append(parts, attrText(a, AttrDetail))
	case s.Status == domain.StatusError && s.StatusMessage != "":
		parts = append(parts, s.StatusMessage)
	}
	sv.Detail = strings.Join(parts, " · ")
	return sv
}

// kindAndLabel picks the component kind (icon and colour) and the row label.
// GenAI conventions win; work.kind is the fallback and prefixes the label.
func kindAndLabel(s domain.Span) (kind, label string) {
	a := s.Attributes
	label = s.Name
	op := attrText(a, "gen_ai.operation.name")
	switch op {
	case "invoke_agent", "create_agent", "invoke_workflow":
		kind = "agent"
		label = firstNonEmpty(attrText(a, "gen_ai.agent.name"), attrText(a, "gen_ai.workflow.name"), label)
	case "chat", "text_completion", "generate_content", "embeddings":
		kind = "model"
	case "execute_tool":
		kind = "tool"
		label = firstNonEmpty(attrText(a, "gen_ai.tool.name"), label)
	case "retrieval":
		kind = "io"
	}
	wk := attrText(a, AttrKind)
	if kind == "" {
		kind = workKind(wk)
	}
	// Prefix the kind unless the name already says it ("slice 1", "integrate").
	if wk != "" && wk != "feature" && label != wk && !strings.HasPrefix(label, wk+" ") {
		label = wk + " · " + label
	}
	if label == "" {
		label = s.SpanID
	}
	return kind, label
}

// spanActor resolves who did the work behind a span.
func spanActor(s domain.Span) string {
	return firstNonEmpty(attrText(s.Attributes, "gen_ai.agent.name"), attrText(s.Attributes, "task.role"), strings.TrimSpace(s.Service))
}

// spanTitle is the span's name for people: task.title or work.title when
// set, else the name. Generic GenAI names fall back to
// the tool or agent name, and leading "<actor> · " / "<kind> · " /
// "<operation> " prefixes are dropped, since the row shows those separately.
func spanTitle(s domain.Span, actor string) string {
	a := s.Attributes
	op := attrText(a, "gen_ai.operation.name")
	t := strings.TrimSpace(s.Name)
	if named := firstNonEmpty(attrText(a, "task.title"), attrText(a, AttrTitle)); named != "" {
		t = named
	} else if op != "" && (t == "" || t == op || strings.HasPrefix(t, op+" ")) {
		rest := strings.TrimSpace(strings.TrimPrefix(t, op))
		t = firstNonEmpty(attrText(a, "gen_ai.tool.name"), rest, attrText(a, "gen_ai.agent.name"), attrText(a, "gen_ai.workflow.name"), t)
	}
	drop := []string{actor, attrText(a, AttrKind), attrText(a, "gen_ai.agent.name"), attrText(a, "task.role")}
	for changed := true; changed; {
		changed = false
		head, rest, ok := strings.Cut(t, " · ")
		if !ok || strings.TrimSpace(rest) == "" {
			break
		}
		for _, d := range drop {
			if d != "" && strings.EqualFold(strings.TrimSpace(head), d) {
				t, changed = strings.TrimSpace(rest), true
				break
			}
		}
	}
	return firstNonEmpty(t, s.SpanID)
}

// workKind maps work.kind to an icon. Unknown values are agents.
func workKind(wk string) string {
	switch wk {
	case "plan":
		return "model"
	case "slice", "integrate", "build", "fix":
		return "tool"
	case "qa", "test", "review":
		return "io"
	case "":
		return "io"
	}
	return "agent"
}

// prIndex finds the polled PR for a span by work.pr / vcs.change.id, or by
// branch when the span names one.
type prIndex struct {
	byNumber map[int][]domain.PullRequest
	byBranch map[string][]domain.PullRequest
}

func newPRIndex(prs []domain.PullRequest) prIndex {
	idx := prIndex{byNumber: map[int][]domain.PullRequest{}, byBranch: map[string][]domain.PullRequest{}}
	for _, p := range prs {
		idx.byNumber[p.Number] = append(idx.byNumber[p.Number], p)
		idx.byBranch[p.HeadRef] = append(idx.byBranch[p.HeadRef], p)
	}
	return idx
}

var prRefRe = regexp.MustCompile(`^#?(\d{1,9})$|^([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)#(\d{1,9})$|^https://github\.com/([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)/pull/(\d{1,9})(?:[/?#].*)?$`)

func (x prIndex) find(a map[string]any) *prBadge {
	repo := repoName(a)
	ref := firstNonEmpty(attrText(a, AttrPR), attrText(a, AttrVCSChange))
	if ref != "" {
		num, refRepo, ok := parsePRRef(ref)
		if !ok {
			return nil
		}
		repo = firstNonEmpty(refRepo, repo)
		if p, ok := pick(x.byNumber[num], repo); ok {
			return badge(p)
		}
		// Not polled (or polling is off): still show the badge. The link is
		// built from the parsed repo and number, never taken from the attribute.
		b := &prBadge{Number: num}
		if repo != "" {
			b.URL = "https://github.com/" + repo + "/pull/" + strconv.Itoa(num)
		}
		return b
	}
	branch := firstNonEmpty(attrText(a, AttrVCSBranch), attrText(a, AttrBranch))
	if branch == "" {
		return nil
	}
	if p, ok := pick(x.byBranch[branch], repo); ok {
		return badge(p)
	}
	return nil
}

func parsePRRef(ref string) (num int, repo string, ok bool) {
	m := prRefRe.FindStringSubmatch(strings.TrimSpace(ref))
	if m == nil {
		return 0, "", false
	}
	for _, pair := range [][2]int{{1, 0}, {3, 2}, {5, 4}} {
		if m[pair[0]] != "" {
			n, err := strconv.Atoi(m[pair[0]])
			if pair[1] > 0 {
				repo = m[pair[1]]
			}
			return n, repo, err == nil && n > 0
		}
	}
	return 0, "", false
}

// pick returns the PR in repo, or the newest candidate when the repo is
// unknown. A number shared by several repos without a repo hint is ambiguous.
func pick(cands []domain.PullRequest, repo string) (domain.PullRequest, bool) {
	if repo != "" {
		for _, p := range cands {
			if strings.EqualFold(p.Repo, repo) {
				return p, true
			}
		}
		return domain.PullRequest{}, false
	}
	if len(cands) == 0 {
		return domain.PullRequest{}, false
	}
	repos := map[string]bool{}
	for _, p := range cands {
		repos[p.Repo] = true
	}
	if len(repos) > 1 {
		return domain.PullRequest{}, false
	}
	return cands[0], true
}

func badge(p domain.PullRequest) *prBadge {
	b := &prBadge{Number: p.Number, State: p.State, BasePR: p.BasePR}
	if repoRe.MatchString(p.Repo) {
		b.URL = "https://github.com/" + p.Repo + "/pull/" + strconv.Itoa(p.Number)
	}
	return b
}

var repoRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// repoName reads owner/name from vcs.repository.name or the repository URL.
func repoName(a map[string]any) string {
	if n := attrText(a, AttrVCSRepo); repoRe.MatchString(n) {
		return n
	}
	if u, err := url.Parse(attrText(a, AttrVCSRepoURL)); err == nil && u.Host == "github.com" {
		if n := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git"); repoRe.MatchString(n) {
			return n
		}
	}
	return ""
}

// attrText reads any scalar attribute as text, so an int where a string was
// expected (or the reverse) still works. Lists and maps read as "".
func attrText(a map[string]any, key string) string {
	switch x := a[key].(type) {
	case string:
		return strings.TrimSpace(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	}
	return ""
}

func attrInt(a map[string]any, key string) int64 {
	switch x := a[key].(type) {
	case int64:
		return x
	case float64: // attributes read back from SQLite JSON
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0
		}
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	}
	return 0
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func shortID(id string) string {
	if len(id) > 8 {
		return "run_" + id[:8]
	}
	return "run_" + id
}

func ms(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}
