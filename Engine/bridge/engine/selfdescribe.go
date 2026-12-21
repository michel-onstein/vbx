package engine

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// bv's self-description commands: --robot-capabilities, --robot-schema,
// --robot-docs and --robot-help. bv prints static tables from its package
// main, which cannot be imported, so vbx serves bv's own output, captured by
// scripts/vendor-selfdescribe.py at the engine's beads_viewer version and
// embedded here. None of it depends on a workspace, which is why a session
// opened with OpenConfig.Describe answers them without loading one.

//go:embed selfdescribe/*
var selfDescribeFiles embed.FS

// selfDescribeStamp is the generated_at the captures were taken under
// (SOURCE_DATE_EPOCH=1); each call swaps in the real clock.
const selfDescribeStamp = "1970-01-01T00:00:01Z"

// docsTopics are bv's --robot-docs topics, in bv's order.
var docsTopics = []string{"guide", "commands", "examples", "env", "exit-codes", "all"}

type describeRequest struct {
	// What is capabilities, schema, docs or help.
	What string `json:"what"`
	// Topic is the --robot-docs topic.
	Topic string `json:"topic"`
	// Command is --schema-command: one command's schema rather than all.
	Command string `json:"command"`
}

// describe answers one self-description command.
func (s *Session) describe(req []byte) ([]byte, error) {
	r, err := decode[describeRequest](req)
	if err != nil {
		return nil, err
	}
	switch r.What {
	case "capabilities":
		return capturedPayload("capabilities.json")
	case "schema":
		return schemaPayload(strings.TrimSpace(r.Command))
	case "docs":
		return docsPayload(strings.TrimSpace(r.Topic))
	case "help":
		text, err := selfDescribeFiles.ReadFile("selfdescribe/help.txt")
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]string{"message": string(text)})
	}
	return nil, fmt.Errorf("describe: unknown command %q", r.What)
}

// capturedPayload is one capture with its generated_at set to now.
func capturedPayload(name string) ([]byte, error) {
	raw, err := selfDescribeFiles.ReadFile("selfdescribe/" + name)
	if err != nil {
		return nil, err
	}
	stamp := robotNow().UTC().Format("2006-01-02T15:04:05Z")
	return bytes.ReplaceAll(raw, []byte(selfDescribeStamp), []byte(stamp)), nil
}

// schemaPayload is bv's --robot-schema, or with a command its --schema-command.
// An unknown command is an error carrying bv's stderr text: the name, the
// closest match if there is one, and the list.
func schemaPayload(command string) ([]byte, error) {
	whole, err := capturedPayload("schema.json")
	if err != nil {
		return nil, err
	}
	if command == "" {
		return whole, nil
	}
	var schemas struct {
		SchemaVersion string                     `json:"schema_version"`
		GeneratedAt   string                     `json:"generated_at"`
		Commands      map[string]json.RawMessage `json:"commands"`
	}
	if err := json.Unmarshal(whole, &schemas); err != nil {
		return nil, fmt.Errorf("embedded schema: %w", err)
	}
	if schema, ok := schemas.Commands[command]; ok {
		return json.Marshal(map[string]any{
			"schema_version": schemas.SchemaVersion,
			"generated_at":   schemas.GeneratedAt,
			"command":        command,
			"schema":         schema,
		})
	}
	names := make([]string, 0, len(schemas.Commands))
	for name := range schemas.Commands {
		names = append(names, name)
	}
	sort.Strings(names)
	var text strings.Builder
	fmt.Fprintf(&text, "Unknown command: %s\n", command)
	if suggestion := suggestClosest(command, names); suggestion != "" {
		fmt.Fprintf(&text, "Did you mean: %s\n", suggestion)
	}
	text.WriteString("Available commands:")
	for _, name := range names {
		fmt.Fprintf(&text, "\n  %s", name)
	}
	return nil, fmt.Errorf("%s", text.String())
}

// docsPayload is bv's --robot-docs for a topic. An unknown topic is a payload
// carrying `error`, not a failure: bv prints it and exits 2.
func docsPayload(topic string) ([]byte, error) {
	for _, known := range docsTopics {
		if topic == known {
			return capturedPayload("docs_" + topic + ".json")
		}
	}
	result := map[string]any{
		"generated_at":     robotNow().UTC().Format("2006-01-02T15:04:05Z"),
		"output_format":    "json",
		"version":          capturedBVVersion(),
		"topic":            topic,
		"error":            "Unknown topic: " + topic,
		"available_topics": docsTopics,
	}
	if suggestion := suggestClosest(topic, docsTopics); suggestion != "" {
		result["did_you_mean"] = suggestion
		result["suggested_action"] = "Run `bv --robot-docs " + suggestion + "`"
	} else {
		result["suggested_action"] = "Run `bv --robot-docs guide` or `bv --robot-docs all`"
	}
	return json.Marshal(result)
}

// capturedBVVersion is the bv version the captures were taken from, read from
// the guide capture that carries it.
func capturedBVVersion() string {
	raw, err := selfDescribeFiles.ReadFile("selfdescribe/docs_guide.json")
	if err != nil {
		return ""
	}
	var guide struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(raw, &guide) != nil {
		return ""
	}
	return guide.Version
}

// suggestClosest is bv's: the allowed value nearest to value, within a
// distance that grows with its length, ties going to the alphabetically first.
func suggestClosest(value string, allowed []string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" || len(allowed) == 0 {
		return ""
	}
	best := ""
	bestDist := maxSuggestionDistance(value)
	for _, candidate := range allowed {
		normalized := strings.ToLower(strings.TrimSpace(candidate))
		if normalized == "" {
			continue
		}
		dist := levenshteinDistance(value, normalized)
		if dist <= bestDist && (best == "" || dist < bestDist || normalized < strings.ToLower(best)) {
			best = candidate
			bestDist = dist
		}
	}
	return best
}

func maxSuggestionDistance(value string) int {
	switch n := len(value); {
	case n <= 4:
		return 2
	case n <= 10:
		return 3
	default:
		return 4
	}
}

func levenshteinDistance(a, b string) int {
	if a == b {
		return 0
	}
	if a == "" {
		return len(b)
	}
	if b == "" {
		return len(a)
	}
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 0
			if a[i-1] != b[j-1] {
				cost = 1
			}
			cur[j] = min(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}
