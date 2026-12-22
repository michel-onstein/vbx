package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// bv 0.25's robot envelope carries provenance built in `cmd/bv`, which vbx
// cannot import. ADR-023 decides it key by key:
//
//   - output_format, source_path, source_kind and scope_hash are ported here.
//     Each is computable from what the session already holds and means what
//     it means in bv.
//   - load_stats is too (vbx-dv5): bv derives it from the source authority,
//     but only from each source's parse accounting, which vbx's loads keep.
//     Present only when a record was dropped. See loadstats.go.
//   - source_authority and authority_hash are not. They report bv's
//     multi-source selection — candidates ranked by freshness, a stale
//     fallback, per-source authority warnings — and vbx resolves one source
//     without ranking any (ADR-024). A ported value would assert checks vbx
//     never ran, so the parity harness declares them envelope-only instead.
//
// The values are vbx's own, never bv's: in a br 0.7 workspace bv reads
// beads.db where vbx reads issues.jsonl, and the two then disagree on
// source_path and source_kind. ADR-024 keeps vbx's choice; see it for why.

// provenanceScope is the scoping a payload was computed under, for its
// scope_hash. The zero value is the whole project.
type provenanceScope struct {
	label string
	// recipe is the --recipe argument as given — a name or a path — which is
	// what bv reports and hashes.
	recipe string
	// candidates are the beads the payload selects from, when that is not
	// every visible bead — a label scope's core beads, narrowed to what a
	// recipe selected. Nil means all.
	candidates []string
	// graphRoot is --graph-root, which bv v0.27.0 hashes into scope_hash and
	// names in the envelope's scope.
	graphRoot string
	// repo is bv's --repo, which it hashes into scope_hash and names in the
	// envelope's scope.
	repo string
	// unsupported names the scoping flags the command cannot honour, as bv's
	// RobotScope.Unsupported does: the sprint commands read sprint files from
	// disk, so a label or recipe does not narrow them. --as-of's own entry
	// lives on asOf.
	unsupported []string
	// asOf is the revision the payload was answered at, when it was: the
	// envelope then names it and the beads are that revision's.
	asOf *asOfInfo
}

// sourceKindForEnvelope names the loaded source in bv's vocabulary. vbx's
// own kind is "jsonl" for the workspace's local JSONL, which bv calls
// jsonl_local; vbx has no counterpart of bv's jsonl_worktree.
func sourceKindForEnvelope(kind string) string {
	if kind == "jsonl" {
		return "jsonl_local"
	}
	return kind
}

// scopeHash is bv's robotScopeHash: the scope's flags, the unscoped data hash
// and the sorted candidate ids, marshalled in that struct shape and hashed.
// The field names and order are part of the hash, so the struct is bv's
// verbatim. GraphRoot joined the struct in bv v0.27.0.
func scopeHash(scope provenanceScope, dataHash string, ids []string) string {
	raw, err := json.Marshal(struct {
		Label, Recipe, Repo, GraphRoot, DataHash string
		IDs                                      []string
	}{scope.label, scope.recipe, scope.repo, scope.graphRoot, dataHash, ids})
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

// scopeIDs returns the sorted ids a scope selects from issues — every visible
// bead, or only the candidates when the scope names some.
func scopeIDs(issues []model.Issue, scope provenanceScope) []string {
	var keep map[string]bool
	if scope.candidates != nil {
		keep = make(map[string]bool, len(scope.candidates))
		for _, id := range scope.candidates {
			keep[id] = true
		}
	}
	ids := make([]string, 0, len(issues))
	for _, issue := range issues {
		if keep == nil || keep[issue.ID] {
			ids = append(ids, issue.ID)
		}
	}
	sort.Strings(ids)
	return ids
}

// provenance returns the envelope keys vbx ports, for a payload computed over
// the session's visible beads with the given data hash.
//
// output_format is "json" because the engine returns JSON; vbx-cli rewrites it
// when it re-encodes the payload as TOON.
func (s *Session) provenance(dataHash string, scope provenanceScope) map[string]any {
	s.mu.RLock()
	source, kind, issues, sources := s.source, s.kind, s.issues, s.sourceLoads
	s.mu.RUnlock()
	if scope.asOf != nil {
		envelope := asOfProvenance(dataHash, scope)
		if scope.asOf.workspace() {
			// bv's workspace --as-of keeps the workspace's own source: the
			// configuration file, read member by member.
			envelope["source_path"], envelope["source_kind"] = source, sourceKindForEnvelope(kind)
		}
		return envelope
	}

	envelope := map[string]any{
		"output_format": "json",
		"scope_hash":    scopeHash(scope, dataHash, scopeIDs(issues, scope)),
	}
	if source != "" {
		envelope["source_path"] = source
	}
	if kind != "" {
		envelope["source_kind"] = sourceKindForEnvelope(kind)
	}
	if stats := robotLoadStats(sources); stats != nil {
		envelope["load_stats"] = stats
	}
	// bv's RobotScope: each flag only when it was given.
	if scope.label != "" || scope.recipe != "" || scope.repo != "" || scope.graphRoot != "" || len(scope.unsupported) > 0 {
		envelope["scope"] = robotScope{
			Label: scope.label, Recipe: scope.recipe, Repo: scope.repo, GraphRoot: scope.graphRoot,
			Unsupported: scope.unsupported,
		}
	}
	return envelope
}

// robotScope is bv's RobotScope. A struct rather than a map, so its keys
// come out in bv's order — label before graph_root — and not sorted: the
// agent brief's files are compared byte for byte (vbx-i8ak).
type robotScope struct {
	Label       string   `json:"label,omitempty"`
	Recipe      string   `json:"recipe,omitempty"`
	Repo        string   `json:"repo,omitempty"`
	GraphRoot   string   `json:"graph_root,omitempty"`
	Unsupported []string `json:"unsupported,omitempty"`
}

// envelopeMode says how envelope treats a key the payload already has.
type envelopeMode int

const (
	// envelopeProvenance adds the provenance keys only, and leaves every key
	// the payload has: its own field is data, and the envelope must never
	// overwrite it.
	envelopeProvenance envelopeMode = iota
	// envelopeFull is envelopeProvenance plus bv's generated_at and data_hash,
	// each added only where the payload has no field of that name, so label
	// health keeps its own generated_at.
	envelopeFull
	// envelopeOverride is bv's withEnvelope for a correlation result: the
	// envelope's generated_at and data_hash replace the payload's own.
	envelopeOverride
)

// envelope is the one place the robot envelope is built. It encodes payload,
// which must encode as a JSON object, and puts the envelope's keys in front of that
// object's bytes: the payload's own values are spliced through as they were
// encoded, never decoded and encoded again. dataHash is the one the caller's
// view carries, so the envelope reads nothing from the session under a lock
// of its own.
//
// The envelope's keys come first, in the order of bv's RobotEnvelope struct
// (envelopeKeyOrder), and the payload's keys follow in the order the payload
// encoded them in, as they do in bv, whose payload structs embed the envelope.
// A key the payload already has — a value of its own, which the envelope never
// overwrites — is lifted into its place in that order, with the payload's value.
func (s *Session) envelope(payload any, dataHash string, scope provenanceScope, mode envelopeMode) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	keys := s.provenance(dataHash, scope)
	if mode != envelopeProvenance {
		keys["generated_at"] = robotNow().UTC().Format(time.RFC3339)
		keys["data_hash"] = dataHash
	}
	return spliceKeys(raw, keys, mode == envelopeOverride)
}

// envelopeKeyOrder is the order of bv's RobotEnvelope fields in cmd/bv/main.go,
// which is the order bv's encoder writes them in. Keys vbx does not port
// (version, source_authority, authority_hash) are simply never present.
var envelopeKeyOrder = []string{
	"generated_at", "data_hash", "output_format", "version", "source_path",
	"source_kind", "as_of", "as_of_commit", "scope", "load_stats",
	"source_authority", "authority_hash", "scope_hash",
}

// spliceKeys puts keys in front of the members of the JSON object raw. A key
// raw already has keeps raw's value (lifted into the envelope's order), unless replace is set: then raw's own generated_at and data_hash
// are dropped first so that keys' values stand.
func spliceKeys(raw []byte, keys map[string]any, replace bool) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return nil, fmt.Errorf("provenance needs a JSON object")
	}
	type member struct {
		key   string
		value json.RawMessage
	}
	var members []member
	present := map[string]bool{}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := token.(string)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}
		if replace && (key == "generated_at" || key == "data_hash") {
			continue
		}
		members = append(members, member{key, value})
		present[key] = true
	}

	names := make([]string, 0, len(keys))
	for name := range keys {
		if !present[name] {
			names = append(names, name)
		}
	}
	// The payload's own envelope-named members are lifted into the envelope's
	// order below, with their own bytes.
	lifted := map[string]json.RawMessage{}
	for _, name := range envelopeKeyOrder {
		if !present[name] {
			continue
		}
		for _, m := range members {
			if m.key == name {
				lifted[name] = m.value
				names = append(names, name)
				break
			}
		}
	}
	// bv's struct order first; a key bv's envelope has no field for follows,
	// sorted, so the output never depends on map iteration.
	sort.Strings(names)
	rank := map[string]int{}
	for i, name := range envelopeKeyOrder {
		rank[name] = i + 1
	}
	sort.SliceStable(names, func(i, j int) bool {
		ri, rj := rank[names[i]], rank[names[j]]
		if ri == 0 || rj == 0 {
			return ri != 0 && rj == 0
		}
		return ri < rj
	})

	var out bytes.Buffer
	out.Grow(len(raw) + 256)
	out.WriteByte('{')
	first := true
	write := func(key string, value []byte) error {
		if !first {
			out.WriteByte(',')
		}
		first = false
		encodedKey, err := json.Marshal(key)
		if err != nil {
			return err
		}
		out.Write(encodedKey)
		out.WriteByte(':')
		out.Write(value)
		return nil
	}
	for _, name := range names {
		if value, ok := lifted[name]; ok {
			if err := write(name, value); err != nil {
				return nil, err
			}
			continue
		}
		encoded, err := json.Marshal(keys[name])
		if err != nil {
			return nil, err
		}
		if err := write(name, encoded); err != nil {
			return nil, err
		}
	}
	for _, m := range members {
		if _, ok := lifted[m.key]; ok {
			continue
		}
		if err := write(m.key, m.value); err != nil {
			return nil, err
		}
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// asOfProvenance is the envelope keys for a payload answered as of a
// revision: bv names the revision as given, the commit it resolved to, and a
// git source, and hashes the revision's beads into scope_hash. The session's
// own load statistics describe the present, so none are reported.
func asOfProvenance(dataHash string, scope provenanceScope) map[string]any {
	envelope := map[string]any{
		"output_format": "json",
		"scope_hash":    scopeHash(scope, dataHash, scopeIDs(scope.asOf.issues, scope)),
		"source_path":   ".beads@" + scope.asOf.ref,
		"source_kind":   "git",
		"as_of":         scope.asOf.ref,
		"as_of_commit":  scope.asOf.commit,
	}
	named := robotScope{
		Label: scope.label, Recipe: scope.recipe, Repo: scope.repo, GraphRoot: scope.graphRoot,
		Unsupported: scope.asOf.unsupported,
	}
	if named.Label != "" || named.Recipe != "" || named.Repo != "" || named.GraphRoot != "" || len(named.Unsupported) > 0 {
		envelope["scope"] = named
	}
	return envelope
}
