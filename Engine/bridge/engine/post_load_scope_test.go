package engine

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"testing"
)

// bv 0.25.2 applies --label and --recipe before every post-load robot
// handler, not only the nine vbx-cli scoped first. Regression (vbx-shz): the
// label commands, the blocker chain, the sprint commands and search answered
// over every bead under either flag, with no scope in the envelope. Each
// expected value here is bv 0.25.2's over the same fixture at parity-check's
// PINNED_CLOCK.

// scopeEnvelope is the part of a payload's envelope a scope shows in.
type scopeEnvelope struct {
	DataHash  string `json:"data_hash"`
	ScopeHash string `json:"scope_hash"`
	Scope     *struct {
		Label       string   `json:"label"`
		Recipe      string   `json:"recipe"`
		GraphRoot   string   `json:"graph_root"`
		Unsupported []string `json:"unsupported"`
	} `json:"scope"`
}

func TestLabelCommandsAnswerOverTheScope(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	// The unscoped demo hash, which bv's label commands carry under any
	// scope: their envelope is ctx.Envelope().
	const demoHash = "0e588914e7e68afcd509715ec5986f236be5660fb00a548b78093a178f97808f"

	type health struct {
		scopeEnvelope
		TotalLabels int `json:"total_labels"`
		Labels      []struct {
			Label string `json:"label"`
		} `json:"labels"`
	}
	got := call[health](t, s, "label_health", map[string]any{"label": "engine"})
	labels := make([]string, 0, len(got.Labels))
	for _, l := range got.Labels {
		labels = append(labels, l.Label)
	}
	sort.Strings(labels)
	// bv v0.27.0 describes the labels of the engine subgraph's core: the
	// labelled beads' own. The whole demo has 22.
	want := "architecture,build,correlation,engine,loader,sandbox,swift,watch"
	if got.TotalLabels != 8 || strings.Join(labels, ",") != want {
		t.Errorf("label_health --label engine: %d labels %v, want bv's 8", got.TotalLabels, labels)
	}
	if got.Scope == nil || got.Scope.Label != "engine" ||
		got.ScopeHash != demoScopeHashes["engine"] || got.DataHash != demoHash {
		t.Errorf("label_health envelope = %+v, want scope engine, bv's hashes", got.scopeEnvelope)
	}

	unknown := call[health](t, s, "label_health", map[string]any{"label": "no-such-label"})
	if unknown.TotalLabels != 0 || unknown.ScopeHash != demoScopeHashes["no-such-label"] {
		t.Errorf("label_health --label no-such-label: %d labels, scope_hash %s",
			unknown.TotalLabels, unknown.ScopeHash)
	}

	type flow struct {
		scopeEnvelope
		Labels []string `json:"labels"`
		Total  int      `json:"total_cross_label_deps"`
	}
	flowed := call[flow](t, s, "label_flow", map[string]any{"recipe": "actionable"})
	if strings.Join(flowed.Labels, ",") != "agents,algorithms,analytics,board,cli,engine,graph,list,release,swift,tree,ui,watch" ||
		flowed.Total != 30 || flowed.Scope == nil || flowed.Scope.Recipe != "actionable" ||
		flowed.ScopeHash != "76d7c394a2f7915e8ac7c4b9833d85543ff9248d3419d5b9d29a5368864e987c" {
		t.Errorf("label_flow --recipe actionable = %+v", flowed)
	}

	type attention struct {
		scopeEnvelope
		TotalLabels int `json:"total_labels"`
	}
	attended := call[attention](t, s, "label_attention", map[string]any{"label": "ui"})
	if attended.TotalLabels != 10 ||
		attended.ScopeHash != "a3960103750fbc81eb578577557c188d0d25c9ad6cce675808000d7527c1b9fc" {
		t.Errorf("label_attention --label ui: %d labels, scope_hash %s",
			attended.TotalLabels, attended.ScopeHash)
	}

	// Unscoped, every label and no scope.
	whole := call[health](t, s, "label_health", nil)
	if whole.TotalLabels != 22 || whole.Scope != nil || whole.DataHash != demoHash {
		t.Errorf("label_health unscoped: %d labels, scope %+v", whole.TotalLabels, whole.Scope)
	}
}

func TestBlockerChainIsTracedThroughTheScope(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)
	type chain struct {
		scopeEnvelope
		Chain []struct {
			ID     string `json:"id"`
			IsRoot bool   `json:"is_root"`
		} `json:"chain"`
	}
	roots := func(got chain) string {
		out := []string{}
		for _, entry := range got.Chain {
			if entry.IsRoot {
				out = append(out, entry.ID)
			}
		}
		return strings.Join(out, ",")
	}

	whole := call[chain](t, s, "blocker_chain", map[string]any{"id": "vbx-6"})
	if roots(whole) != "vbx-12,vbx-3" || whole.Scope != nil {
		t.Errorf("unscoped roots = %s, want bv's vbx-12,vbx-3", roots(whole))
	}
	// Under --label graph bv v0.27.0 traces the chain over the whole set, so
	// vbx-3 is a root as it is unscoped, and its data_hash is the unscoped one.
	scoped := call[chain](t, s, "blocker_chain", map[string]any{"id": "vbx-6", "label": "graph"})
	if roots(scoped) != "vbx-12,vbx-3" || len(scoped.Chain) != 3 ||
		scoped.DataHash != "0e588914e7e68afcd509715ec5986f236be5660fb00a548b78093a178f97808f" ||
		scoped.ScopeHash != "f3b19cc641af535a9bc35875223bc396d171f34ae0000c1a16a4bd32b6f77844" {
		t.Errorf("--label graph: roots %s of %d, envelope %+v",
			roots(scoped), len(scoped.Chain), scoped.scopeEnvelope)
	}

	// A bead the scope leaves out is bv's "Issue not found", not a null chain.
	for _, req := range []string{`{"id":"vbx-6","label":"no-such-label"}`, `{"id":"nope"}`} {
		_, err := s.Call("blocker_chain", []byte(req))
		if err == nil || !strings.HasPrefix(err.Error(), "Issue not found: ") {
			t.Errorf("blocker_chain %s: err = %v, want bv's Issue not found", req, err)
		}
	}
}

func TestSprintCommandsAnswerOverTheScope(t *testing.T) {
	setClock(t, readinessClock)
	s := openSprints(t)
	// bv v0.27.0's hashes for --label at-risk: the unscoped data_hash, as
	// every robot envelope carries it since that release, and a scope_hash
	// naming the label.
	const (
		atRiskHash  = "47d454bfc5c24cfeac4e84f60e52b9a7ddf938148113d6dc8d1fb5ef07411afc"
		atRiskScope = "3cd9e41ec43dbfe969b8d4e784085b8dc4bbedf0fc7fbaf65689969851e354ab"
	)
	scope := map[string]any{"label": "at-risk"}

	type list struct {
		scopeEnvelope
		SprintCount int `json:"sprint_count"`
	}
	listed := call[list](t, s, "sprint_list", scope)
	if listed.SprintCount != 3 || listed.DataHash != atRiskHash || listed.ScopeHash != atRiskScope ||
		listed.Scope == nil || listed.Scope.Label != "at-risk" {
		t.Errorf("sprint_list --label at-risk = %+v", listed)
	}

	type show struct {
		scopeEnvelope
		Issues []struct {
			ID     string   `json:"id"`
			Labels []string `json:"labels"`
		} `json:"issues"`
		Missing []string `json:"missing"`
	}
	shown := call[show](t, s, "sprint_show", map[string]any{"id": "spr-sprint-2", "label": "at-risk"})
	if shown.DataHash != atRiskHash || shown.ScopeHash != atRiskScope {
		t.Errorf("sprint_show envelope = %+v", shown.scopeEnvelope)
	}
	// The scope's beads: the label's and their direct neighbours.
	listedIDs := []string{}
	labelled := 0
	for _, issue := range shown.Issues {
		listedIDs = append(listedIDs, issue.ID)
		if slices.Contains(issue.Labels, "at-risk") {
			labelled++
		}
	}
	whole := call[show](t, s, "sprint_show", map[string]any{"id": "spr-sprint-2"})
	// Four of sprint 2's beads, as bv v0.27.0's burndown counts below: the
	// labelled ones, no neighbours.
	if labelled != 4 || strings.Join(listedIDs, ",") != "spr-5,spr-6,spr-8,spr-9" ||
		len(whole.Issues) != 10 {
		t.Errorf("sprint_show lists %v under the scope (%d labelled), %d beads without",
			listedIDs, labelled, len(whole.Issues))
	}
	// A bead the scope leaves out is not missing: missing is what the
	// workspace no longer has — the tombstoned spr-14 and spr-ghost, which no
	// bead ever was — exactly as without a scope.
	if strings.Join(shown.Missing, ",") != strings.Join(whole.Missing, ",") ||
		strings.Join(shown.Missing, ",") != "spr-14,spr-ghost" {
		t.Errorf("sprint_show missing = %v scoped, %v whole", shown.Missing, whole.Missing)
	}

	type burndown struct {
		scopeEnvelope
		TotalIssues int             `json:"total_issues"`
		IdealLine   json.RawMessage `json:"ideal_line"`
	}
	burned := call[burndown](t, s, "burndown", map[string]any{"id": "spr-sprint-2", "label": "at-risk"})
	if burned.TotalIssues != 4 || burned.DataHash != atRiskHash || burned.ScopeHash != atRiskScope {
		t.Errorf("burndown --label at-risk: %d issues, envelope %+v", burned.TotalIssues,
			burned.scopeEnvelope)
	}
	// None of the sprint's beads in scope: no ideal line, written null as bv
	// writes it.
	empty := call[burndown](t, s, "burndown",
		map[string]any{"id": "spr-sprint-2", "label": "no-such-label"})
	if empty.TotalIssues != 0 || string(empty.IdealLine) != "null" {
		t.Errorf("burndown --label no-such-label: %d issues, ideal_line %s", empty.TotalIssues,
			empty.IdealLine)
	}
}

func TestSearchReturnsOnlyTheScopesBeads(t *testing.T) {
	s, err := Open(OpenConfig{Path: writableFeedbackFixture(t, "search")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	type found struct {
		scopeEnvelope
		Results []struct {
			IssueID string `json:"issue_id"`
		} `json:"results"`
	}
	ids := func(got found) string {
		out := []string{}
		for _, r := range got.Results {
			out = append(out, r.IssueID)
		}
		return strings.Join(out, ",")
	}

	whole := call[found](t, s, "search", map[string]any{"query": "tax-7", "limit": 3})
	if ids(whole) != "tax-7,srch-2,srch-3" {
		t.Errorf("unscoped = %s, want bv's tax-7,srch-2,srch-3", ids(whole))
	}
	// finance labels tax-7 alone: the decoys around it are not eligible.
	scoped := call[found](t, s, "search", map[string]any{"query": "tax-7", "limit": 3, "label": "finance"})
	if ids(scoped) != "tax-7" || scoped.Scope == nil || scoped.Scope.Label != "finance" ||
		scoped.ScopeHash != "7cf3a6d8b08a5769f9ca4be171e33355a247215d84da1c4c09d991d926f6cc89" {
		t.Errorf("--label finance = %s, envelope %+v", ids(scoped), scoped.scopeEnvelope)
	}
	none := call[found](t, s, "search", map[string]any{"query": "tax-7", "limit": 3, "label": "nope"})
	if ids(none) != "" {
		t.Errorf("--label nope = %s, want nothing", ids(none))
	}
}

// Every newly scoped method refuses a recipe that does not resolve, as the
// first nine do (TestUnresolvableRecipeScopeIsAnError).
func TestPostLoadMethodsRefuseAnUnresolvableRecipe(t *testing.T) {
	s := openSprints(t)
	for method, req := range map[string]string{
		"label_health":    `{}`,
		"label_flow":      `{}`,
		"label_attention": `{}`,
		"blocker_chain":   `{"id":"spr-1"}`,
		"sprint_list":     `{}`,
		"sprint_show":     `{"id":"spr-sprint-2"}`,
		"burndown":        `{"id":"spr-sprint-2"}`,
	} {
		var body map[string]any
		_ = json.Unmarshal([]byte(req), &body)
		body["recipe"] = "no-such-recipe"
		raw, _ := json.Marshal(body)
		if _, err := s.Call(method, raw); err == nil || err.Error() != `unknown recipe "no-such-recipe"` {
			t.Errorf("%s with an unknown recipe: err = %v, want bv's", method, err)
		}
	}
}

func openSprints(t *testing.T) *Session {
	t.Helper()
	s, err := Open(OpenConfig{Path: sprintsFixturePath(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// bv v0.30.0's --graph-root scopes every robot command, not five (vbx-987b.4.3):
// scopeLoadedIssues roots the issues at the bead's descendants, the envelope
// names the root and hashes the subgraph, and a root outside the scope is an
// error. Expected values are bv v0.30.0's over the demo at readinessClock.
func TestGraphRootScopesEveryCommand(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)

	type planned struct {
		scopeEnvelope
		Tracks []struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		} `json:"tracks"`
	}
	ids := func(p planned) []string {
		var out []string
		for _, track := range p.Tracks {
			for _, item := range track.Items {
				out = append(out, item.ID)
			}
		}
		sort.Strings(out)
		return out
	}
	rooted := call[planned](t, s, "plan", map[string]any{"graph_root": "vbx-3"})
	if rooted.Scope == nil || rooted.Scope.GraphRoot != "vbx-3" {
		t.Errorf("plan --graph-root vbx-3 scope = %+v, want graph_root vbx-3", rooted.Scope)
	}
	whole := call[planned](t, s, "plan", nil)
	got, all := ids(rooted), ids(whole)
	if len(got) == 0 || len(got) >= len(all) || slices.Contains(got, "vbx-12") {
		t.Errorf("plan --graph-root vbx-3 planned %v of %v, want the descendants of vbx-3 alone", got, all)
	}
	if rooted.DataHash == whole.DataHash || rooted.ScopeHash == whole.ScopeHash {
		t.Errorf("a rooted envelope kept the unscoped hashes: %+v", rooted.scopeEnvelope)
	}

	// A label that does not hold the root, and a bead that is not there, leave
	// the root out of scope for every command.
	for _, method := range []string{"plan", "label_health", "suggest", "alerts", "forecast", "capacity"} {
		for _, req := range []string{
			`{"graph_root":"vbx-3","label":"ui","target":"all"}`,
			`{"graph_root":"no-such-bead","target":"all"}`,
		} {
			_, err := s.Call(method, []byte(req))
			if err == nil || !strings.HasPrefix(err.Error(), "Root issue not found: ") {
				t.Errorf("%s %s: %v, want bv's root not found", method, req, err)
			}
		}
	}
}

// bv v0.30.0's --export / --export-md honour --graph-root (vbx-8051): the
// report covers the root's descendant subgraph, a leaf exports one bead, and a
// root outside the scope is bv's error. The unrooted export was every bead.
func TestGraphRootScopesTheExport(t *testing.T) {
	setClock(t, readinessClock)
	s := openDemoFull(t)

	whole := call[reportShape](t, s, "export_report", map[string]any{})
	rooted := call[reportShape](t, s, "export_report", map[string]any{"graph_root": "vbx-3"})
	if rooted.IssueCount == 0 || rooted.IssueCount >= whole.IssueCount {
		t.Fatalf("--graph-root vbx-3 exported %d of %d beads, want its descendants alone",
			rooted.IssueCount, whole.IssueCount)
	}
	// The exported beads are the descendants the plan reads for the same root.
	exported := func(graphRoot string) []string {
		r := call[reportShape](t, s, "export_report", map[string]any{"format": "json", "graph_root": graphRoot})
		var doc struct {
			Issues []struct {
				ID string `json:"id"`
			} `json:"issues"`
		}
		if err := json.Unmarshal([]byte(r.Content), &doc); err != nil {
			t.Fatalf("decoding the JSON report: %v", err)
		}
		var ids []string
		for _, issue := range doc.Issues {
			ids = append(ids, issue.ID)
		}
		sort.Strings(ids)
		return ids
	}
	ids := exported("vbx-3")
	if len(ids) != rooted.IssueCount || !slices.Contains(ids, "vbx-3") || slices.Contains(ids, "vbx-12") {
		t.Errorf("--graph-root vbx-3 exported %v, want %d beads from vbx-3 down", ids, rooted.IssueCount)
	}

	if _, err := s.Call("export_report", []byte(`{"graph_root":"no-such-bead"}`)); err == nil ||
		!strings.HasPrefix(err.Error(), "Root issue not found: ") {
		t.Errorf("export under a missing root: %v, want bv's root not found", err)
	}
}
