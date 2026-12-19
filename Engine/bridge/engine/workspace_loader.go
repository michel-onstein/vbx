package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/loader"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
	"github.com/Dicklesworthstone/beads_viewer/pkg/workspace"
)

// A port of bv's multi-repository loader, `workspace.AggregateLoader`, with
// the two places it reaches a tracker made the caller's choice.
//
// bv's loader spawns trackers as part of reading: `loadSingleRepo` binds each
// repository's beads to their origin (`loader.AttachIssueOrigins`, which runs
// `br update --help`), and for a Dolt-backed repository it first refreshes the
// export with `bd export`. Neither is optional in v0.25.2 through v0.29.1, and the App Sandbox
// forbids both — so the app cannot call it. See ADR-020 and BUGS.md,
// 2026-10-01.
//
// Everything else is bv's, line for line: repository enumeration and
// discovery, path resolution, the tombstone split, namespacing and the
// collision check. Each piece is built from bv's exported loader and
// workspace functions; only the unexported orchestration is copied.
// `TestWorkspaceLoaderMatchesBV` holds the port to bv's own loader on the same
// inputs, so an upgrade that changes bv's behaviour fails there rather than
// drifting here. bv's stderr diagnostics are not printed: each goes to the
// reader's warn instead, at the point bv prints it, so vbx-cli can print the
// same lines where bv would (vbx-1l6) and the app stays silent.

// workspaceReader is what a workspace load may do beyond reading files.
type workspaceReader struct {
	// attach binds one repository's beads to their origin, before their ids
	// are namespaced — bv's position for `loader.AttachIssueOrigins`.
	attach func(issues []model.Issue, sourcePath string, complete bool)
	// refreshBDExport runs `bd export` for a Dolt-backed repository before
	// reading its compatibility JSONL, as bv's loader always does.
	refreshBDExport bool
	// warn receives each warning bv prints to stderr outside robot mode, at
	// the point it prints it: a member's source fallback and its parse
	// warnings, every one rather than the ten a LoadResult keeps. Nil
	// discards them.
	warn func(message string)
}

// workspaceReader returns what this session's workspace load may do. Only
// vbx-cli reaches a tracker; the app binds its explanatory origin instead, and
// reads a Dolt repository's export as it stands.
func (s *Session) workspaceReader() workspaceReader {
	if s.config.LiveTrackerActions {
		return workspaceReader{
			attach: func(issues []model.Issue, source string, complete bool) {
				attachLiveOrigins(issues, source, complete)
			},
			refreshBDExport: true,
		}
	}
	return workspaceReader{
		attach: func(issues []model.Issue, _ string, _ bool) { bindAppOrigins(issues) },
	}
}

// loadAllFromConfig is bv's `workspace.LoadAllFromConfig`.
func loadAllFromConfig(configPath string, reader workspaceReader) ([]model.Issue, []workspace.LoadResult, error) {
	config, err := workspace.LoadConfig(configPath)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to load workspace config: %w", err)
	}
	// .bv/workspace.yaml -> workspace root
	l := &aggregateLoader{config: config, root: workspace.ResolveWorkspaceBaseDir(configPath), reader: reader}
	return l.loadAll()
}

// aggregateLoader is bv's `workspace.AggregateLoader`.
type aggregateLoader struct {
	config *workspace.Config
	root   string
	reader workspaceReader
}

// warn passes on a warning bv would print to stderr.
func (l *aggregateLoader) warn(message string) {
	if l.reader.warn != nil {
		l.reader.warn(message)
	}
}

// loadAll is `AggregateLoader.LoadAll`. Repositories load one after another
// rather than bv's 32-wide errgroup: results are kept in repository order
// either way, so only the wall-clock time differs.
func (l *aggregateLoader) loadAll() ([]model.Issue, []workspace.LoadResult, error) {
	if l.config == nil {
		return nil, nil, fmt.Errorf("workspace config is nil")
	}
	repos, err := l.getRepos()
	if err != nil {
		return nil, nil, err
	}

	known := knownRepoPrefixes(repos)
	results := make([]workspace.LoadResult, len(repos))
	for i, repo := range repos {
		if !repo.IsEnabled() {
			results[i] = workspace.LoadResult{
				RepoName: repo.GetName(), Prefix: repo.GetPrefix(), RepoPath: repo.Path, Disabled: true,
			}
			continue
		}
		results[i] = l.loadSingleRepo(repo, known)
	}

	var allIssues []model.Issue
	var failedRepoNames []string
	var firstRepoErr error
	enabledCount := 0
	issueSource := make(map[string]string)
	collisionSources := make(map[string]map[string]bool)
	for _, result := range results {
		if result.Disabled {
			continue
		}
		enabledCount++
		if result.Error != nil {
			failedRepoNames = append(failedRepoNames, result.RepoName)
			if firstRepoErr == nil {
				firstRepoErr = result.Error
			}
			continue
		}
		identity := workspaceLoadResultIdentity(result)
		record := func(id string) {
			if previous, exists := issueSource[id]; exists {
				if collisionSources[id] == nil {
					collisionSources[id] = map[string]bool{previous: true}
				}
				collisionSources[id][identity] = true
			} else {
				issueSource[id] = identity
			}
		}
		for _, issue := range result.Issues {
			record(issue.ID)
		}
		for _, id := range result.TombstoneIDs {
			record(id)
		}
		allIssues = append(allIssues, result.Issues...)
	}

	if enabledCount == 0 {
		return nil, results, fmt.Errorf("no enabled repositories in workspace")
	}
	if len(failedRepoNames) == enabledCount {
		return nil, results, fmt.Errorf("all %d enabled repositories failed to load (%s): %w",
			enabledCount, strings.Join(failedRepoNames, ", "), firstRepoErr)
	}
	if len(collisionSources) > 0 {
		ids := make([]string, 0, len(collisionSources))
		for id := range collisionSources {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		details := make([]string, 0, len(ids))
		for _, id := range ids {
			sources := make([]string, 0, len(collisionSources[id]))
			for source := range collisionSources[id] {
				sources = append(sources, source)
			}
			sort.Strings(sources)
			details = append(details, fmt.Sprintf("%q from %s", id, strings.Join(sources, ", ")))
		}
		return nil, results, fmt.Errorf("workspace namespacing produced duplicate issue IDs: %s",
			strings.Join(details, "; "))
	}
	return allIssues, results, nil
}

// getRepos is `AggregateLoader.getRepos`: configured then discovered
// repositories, disabled entries included so their paths still suppress
// discovery of the same repository.
func (l *aggregateLoader) getRepos() ([]workspace.RepoConfig, error) {
	var repos []workspace.RepoConfig
	seenEnabledPaths := make(map[string]bool)
	disabledPaths := make(map[string]bool)
	seenPrefixes := make(map[string]bool)
	seenSourceRepos := make(map[string]bool)

	add := func(repo workspace.RepoConfig, discovered bool) error {
		repo = l.applyDefaults(repo)

		if !repo.IsEnabled() {
			if strings.TrimSpace(repo.Path) != "" {
				pathKey, err := l.repoPathKey(repo)
				if err != nil {
					return err
				}
				if disabledPaths[pathKey] {
					return nil
				}
				disabledPaths[pathKey] = true
			}
			repos = append(repos, repo)
			return nil
		}

		pathKey, err := l.repoPathKey(repo)
		if err != nil {
			return err
		}
		if seenEnabledPaths[pathKey] || (discovered && disabledPaths[pathKey]) {
			return nil
		}
		seenEnabledPaths[pathKey] = true

		prefixKey := strings.ToLower(repo.GetPrefix())
		if seenPrefixes[prefixKey] {
			return fmt.Errorf("duplicate workspace prefix %q", repo.GetPrefix())
		}
		sourceRepo := sourceRepoKeyFromPrefix(prefixKey)
		if sourceRepo == "" {
			return fmt.Errorf("workspace prefix %q has no usable source repository key", repo.GetPrefix())
		}
		if seenSourceRepos[sourceRepo] {
			return fmt.Errorf("workspace prefix %q duplicates normalized source repository key %q",
				repo.GetPrefix(), sourceRepo)
		}
		seenPrefixes[prefixKey] = true
		seenSourceRepos[sourceRepo] = true
		repos = append(repos, repo)
		return nil
	}

	for _, repo := range l.config.Repos {
		if err := add(repo, false); err != nil {
			return nil, err
		}
	}
	if l.config.Discovery.Enabled {
		discovered, err := l.discoverRepos()
		if err != nil {
			return nil, err
		}
		for _, repo := range discovered {
			if err := add(repo, true); err != nil {
				return nil, err
			}
		}
	}
	return repos, nil
}

// repoPathKey is bv's identity for a member: its resolved tracker directory,
// so two members sharing a repository but not a tracker stay distinct.
func (l *aggregateLoader) repoPathKey(repo workspace.RepoConfig) (string, error) {
	path := l.resolveRepoPath(repo.Path)
	beadsPath := repo.GetBeadsPath()
	if !filepath.IsAbs(beadsPath) {
		beadsPath = filepath.Join(path, beadsPath)
	}
	abs, err := filepath.Abs(beadsPath)
	if err != nil {
		return "", fmt.Errorf("resolve repo path %q: %w", repo.Path, err)
	}
	return filepath.Clean(abs), nil
}

func (l *aggregateLoader) applyDefaults(repo workspace.RepoConfig) workspace.RepoConfig {
	if repo.BeadsPath == "" && l.config.Defaults.BeadsPath != "" {
		repo.BeadsPath = l.config.Defaults.BeadsPath
	}
	return repo
}

func (l *aggregateLoader) defaultBeadsPath() string {
	if l.config.Defaults.BeadsPath != "" {
		return l.config.Defaults.BeadsPath
	}
	return ".beads"
}

func (l *aggregateLoader) resolveRepoPath(repoPath string) string {
	if !filepath.IsAbs(repoPath) {
		repoPath = filepath.Join(l.root, repoPath)
	}
	return repoPath
}

// discoverRepos is `AggregateLoader.discoverRepos`.
func (l *aggregateLoader) discoverRepos() ([]workspace.RepoConfig, error) {
	root := l.root
	if root == "" {
		root = "."
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace root %q: %w", root, err)
	}

	patterns := l.config.Discovery.Patterns
	if len(patterns) == 0 {
		patterns = workspace.DefaultDiscoveryPatterns()
	}
	excludes := l.config.Discovery.Exclude
	if len(excludes) == 0 {
		excludes = workspace.DefaultExcludePatterns()
	}
	maxDepth := l.config.Discovery.MaxDepth
	if maxDepth == 0 {
		maxDepth = 2
	}

	var repos []workspace.RepoConfig
	seen := make(map[string]bool)
	for _, pattern := range patterns {
		matches, err := filepath.Glob(filepath.Join(rootAbs, filepath.FromSlash(pattern)))
		if err != nil {
			return nil, fmt.Errorf("invalid discovery pattern %q: %w", pattern, err)
		}
		sort.Strings(matches)

		for _, match := range matches {
			info, err := os.Stat(match)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("inspect discovered repository %q: %w", match, err)
			}
			if !info.IsDir() {
				continue
			}
			rel, err := filepath.Rel(rootAbs, match)
			if err != nil {
				return nil, fmt.Errorf("resolve discovered repo %q: %w", match, err)
			}
			rel = filepath.ToSlash(filepath.Clean(rel))
			if discoveryDepth(rel) > maxDepth || discoveryExcluded(rel, excludes) || seen[rel] {
				continue
			}

			beadsPath := l.defaultBeadsPath()
			beadsDir, err := loader.ResolveBeadsDir(filepath.Join(match, beadsPath))
			if err != nil {
				return nil, fmt.Errorf("resolve tracker for discovered repository %q: %w", match, err)
			}
			beadsInfo, err := os.Stat(beadsDir)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("inspect tracker for discovered repository %q: %w", match, err)
			}
			if !beadsInfo.IsDir() {
				continue
			}
			// A Dolt-native tracker is discoverable before its export exists;
			// any other needs a selectable SQLite or JSONL authority.
			if !loader.IsBDWorkspace(beadsDir) && !hasWorkspaceSelectableSource(beadsDir) {
				continue
			}
			repos = append(repos, workspace.RepoConfig{Path: rel, BeadsPath: beadsPath})
			seen[rel] = true
		}
	}
	return repos, nil
}

func discoveryDepth(rel string) int {
	if rel == "" || rel == "." {
		return 0
	}
	return len(strings.Split(filepath.ToSlash(rel), "/"))
}

func discoveryExcluded(rel string, excludes []string) bool {
	rel = filepath.ToSlash(filepath.Clean(rel))
	base := filepath.Base(rel)
	parts := strings.Split(rel, "/")
	for _, raw := range excludes {
		pattern := strings.TrimSpace(raw)
		if pattern == "" {
			continue
		}
		pattern = filepath.ToSlash(filepath.Clean(pattern))
		if pattern == rel || pattern == base {
			return true
		}
		if ok, _ := filepath.Match(filepath.FromSlash(pattern), filepath.FromSlash(rel)); ok {
			return true
		}
		if ok, _ := filepath.Match(filepath.FromSlash(pattern), filepath.FromSlash(base)); ok {
			return true
		}
		for _, part := range parts {
			if pattern == part {
				return true
			}
		}
	}
	return false
}

// loadSingleRepo is `AggregateLoader.loadSingleRepo`, with the bd refresh and
// the origin binding taken from the reader.
func (l *aggregateLoader) loadSingleRepo(repo workspace.RepoConfig, known map[string]bool) workspace.LoadResult {
	ctx := context.Background()
	repo = l.applyDefaults(repo)
	repoPath := l.resolveRepoPath(repo.Path)
	beadsTarget := repo.GetBeadsPath()
	if !filepath.IsAbs(beadsTarget) {
		beadsTarget = filepath.Join(repoPath, beadsTarget)
	}
	result := workspace.LoadResult{
		RepoName: repo.GetName(), Prefix: repo.GetPrefix(), RepoPath: repo.Path, RepoRoot: repoPath,
		SourcePath: beadsTarget,
	}

	beadsDir, redirects, err := loader.ResolveBeadsDirWithTrace(beadsTarget)
	result.WatchPaths = append(result.WatchPaths, redirects...)
	watchDir := beadsDir
	if watchDir == "" && len(redirects) > 0 {
		// A missing redirect target can recover while the viewer is running.
		watchDir = filepath.Dir(redirects[len(redirects)-1])
	}
	if watchDir != "" {
		result.WatchPaths = append(result.WatchPaths,
			filepath.Join(watchDir, "beads.db"),
			filepath.Join(watchDir, "beads.db-wal"),
		)
		for _, name := range loader.PreferredJSONLNames {
			result.WatchPaths = append(result.WatchPaths, filepath.Join(watchDir, name))
		}
		result.WatchPaths = append(result.WatchPaths, filepath.Join(watchDir, "metadata.json"))
	}
	if err != nil {
		result.Error = fmt.Errorf("failed to resolve tracker for %s: %w", repo.GetName(), err)
		return result
	}
	warnSourceFallback := func(message string) {
		message = strings.TrimSpace(message)
		if message == "" {
			return
		}
		result.WarningCount++
		if len(result.AuthorityWarnings) < 10 {
			result.AuthorityWarnings = append(result.AuthorityWarnings, message)
		}
		l.warn(message)
	}
	emitParseWarning := func(message string) {
		result.WarningCount++
		if len(result.ParseWarnings) < 10 {
			result.ParseWarnings = append(result.ParseWarnings, message)
		}
		l.warn(message)
	}

	var (
		issues             []model.Issue
		sourcePath         string
		corruptSQLitePaths []string
	)
	if loader.IsBDWorkspace(beadsDir) {
		jsonlPath, prepErr := loader.PrepareBeadsDirForReadContext(ctx, beadsDir, l.reader.refreshBDExport, warnSourceFallback)
		if prepErr != nil {
			result.SourcePath = beadsDir
			result.Error = fmt.Errorf("failed to load issues from %s: %w", repo.GetName(), prepErr)
			return result
		}
		sourcePath = jsonlPath
		result.SourcePath = sourcePath
		result.SourceKind = sourceKindJSONLLocal
		result.WatchPaths = append(result.WatchPaths, sourcePath)
		options := loader.ParseOptions{Stats: &result.ParseStats, WarningHandler: emitParseWarning}
		issues, err = loader.LoadIssuesFromFileWithOptions(sourcePath, options)
		if err != nil {
			result.Error = fmt.Errorf("failed to load issues from %s: %w", repo.GetName(), err)
			return result
		}
		if result.ParseStats.Valid == 0 && result.ParseStats.Errors+result.ParseStats.Skipped > 0 {
			result.Error = fmt.Errorf(
				"failed to load issues from %s: no issue records (%d non-issue/error lines, 0 valid issues)",
				repo.GetName(), result.ParseStats.Errors+result.ParseStats.Skipped)
			return result
		}
	} else {
		issues, sourcePath, err = loadStandardRepoIssues(beadsDir, &result, &corruptSQLitePaths, warnSourceFallback, emitParseWarning)
		if err != nil {
			if sourcePath != "" {
				result.SourcePath = sourcePath
			} else {
				result.SourcePath = beadsDir
			}
			result.Error = fmt.Errorf("failed to load issues from %s: %w", repo.GetName(), err)
			return result
		}
		result.SourcePath = sourcePath
		result.WatchPaths = append(result.WatchPaths, sourcePath)
		// bv v0.28.0 also watches the chosen database's -wal, and, when the
		// database is a symlink, the target and the -wal SQLite writes beside it.
		if result.SourceKind == sourceKindSQLite && sourcePath != "" {
			result.WatchPaths = append(result.WatchPaths, sourcePath+"-wal")
			if resolvedWAL := resolveWorkspaceTarget(sourcePath) + "-wal"; resolvedWAL != sourcePath+"-wal" {
				if resolvedDB := strings.TrimSuffix(resolvedWAL, "-wal"); resolvedDB != "" && resolvedDB != sourcePath {
					result.WatchPaths = append(result.WatchPaths, resolvedDB)
				}
				result.WatchPaths = append(result.WatchPaths, resolvedWAL)
			}
		}
	}

	// Local references resolve before tombstones are filtered: a deleted local
	// id that resembles another repository's prefix is still local.
	localIDs := make(map[string]bool, len(issues))
	for _, issue := range issues {
		localIDs[issue.ID] = true
	}
	prefix := repo.GetPrefix()
	var tombstoneIDs []string
	visible := issues[:0]
	for i := range issues {
		if issues[i].Status.IsTombstone() {
			tombstoneIDs = append(tombstoneIDs, workspace.QualifyID(issues[i].ID, prefix))
		} else {
			visible = append(visible, issues[i])
		}
	}
	clear(issues[len(visible):])
	issues = visible

	l.reader.attach(issues, sourcePath, result.ParseStats.Errors == 0 && result.ReadErrors == 0 && len(result.AuthorityWarnings) == 0)
	if repoPath != "" {
		fallbackWorkDir := canonicalWorkspaceDir(repoPath)
		preferredWorkDir := fallbackWorkDir
		cleanTarget := filepath.Clean(beadsTarget)
		if base := filepath.Base(cleanTarget); base == ".beads" || base == "_beads" {
			if root := loader.ProjectRootFromBeadsDir(cleanTarget); root != "" {
				preferredWorkDir = canonicalWorkspaceDir(root)
			}
		}
		for i := range issues {
			origin := issues[i].Origin
			if origin == nil {
				continue
			}
			if origin.WorkingDirectory == "" || origin.ReadOnlyReason != "" || len(redirects) > 1 {
				origin.WorkingDirectory = preferredWorkDir
			}
		}
	}
	if result.SourceKind != sourceKindSQLite && sourcePath != "" {
		var probeOrigin *model.IssueOrigin
		if len(issues) > 0 {
			probeOrigin = issues[0].Origin
		} else {
			probe := []model.Issue{{ID: "_probe"}}
			l.reader.attach(probe, sourcePath, len(result.AuthorityWarnings) == 0)
			probeOrigin = probe[0].Origin
		}
		if probeOrigin != nil && probeOrigin.Tracker == "br" && probeOrigin.Database != "" {
			known := false
			for _, corrupt := range corruptSQLitePaths {
				if sameResolvedWorkspaceFilePath(probeOrigin.Database, corrupt) {
					known = true
					break
				}
			}
			if !known {
				if sibErr := validateSQLiteSource(probeOrigin.Database); sibErr != nil {
					corruptSQLitePaths = append(corruptSQLitePaths, probeOrigin.Database)
					warnSourceFallback(fmt.Sprintf("sibling SQLite source %s failed validation: %v", probeOrigin.Database, sibErr))
				}
			}
		}
	}
	if len(corruptSQLitePaths) > 0 || len(result.AuthorityWarnings) > 0 {
		for i := range issues {
			origin := issues[i].Origin
			if origin == nil {
				continue
			}
			for _, corrupt := range corruptSQLitePaths {
				if origin.Database != "" && sameResolvedWorkspaceFilePath(origin.Database, corrupt) {
					origin.Database = ""
					origin.ReadOnlyReason = "sibling SQLite database is corrupt"
					break
				}
			}
			if origin.ReadOnlyReason == "" && len(result.AuthorityWarnings) > 0 {
				origin.ReadOnlyReason = "source authority is incomplete or stale"
			}
		}
	}

	result.Issues = namespaceIssues(issues, prefix, localIDs, known)
	result.TombstoneIDs = tombstoneIDs
	return result
}

// bv's source-type names (internal/datasource, which Go forbids importing).
const (
	sourceKindSQLite     = "sqlite"
	sourceKindJSONLLocal = "jsonl_local"
)

// canonicalWorkspaceDir is bv's canonicalizeDir: absolute, symlinks resolved.
func canonicalWorkspaceDir(dir string) string {
	clean := filepath.Clean(dir)
	if abs, err := filepath.Abs(clean); err == nil {
		if eval, evalErr := filepath.EvalSymlinks(abs); evalErr == nil {
			return filepath.Clean(eval)
		}
		return filepath.Clean(abs)
	}
	return clean
}

func sameResolvedWorkspaceFilePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	norm := func(p string) string {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if eval, err := filepath.EvalSymlinks(p); err == nil {
			p = eval
		}
		return filepath.Clean(p)
	}
	return norm(a) == norm(b)
}

// hasWorkspaceSelectableSource is bv's: a JSONL export, or any source bv's
// DiscoverSources finds in the tracker directory with worktree sources skipped
// — since v0.28.0 that includes a database metadata.json names.
func hasWorkspaceSelectableSource(beadsDir string) bool {
	if _, err := loader.FindJSONLPath(beadsDir); err == nil {
		return true
	}
	if resolved, err := loader.ResolveBeadsDir(beadsDir); err != nil {
		return false
	} else if resolved != "" {
		beadsDir = resolved
	}
	return len(workspaceCandidates(beadsDir)) > 0
}

// workspaceCandidate is one source a member could be read from — bv's
// datasource.DataSource, reduced to what the choice needs.
type workspaceCandidate struct {
	sqlite   bool
	path     string
	modTime  time.Time
	priority int
}

// workspaceCandidates is bv's DiscoverSources for a tracker directory, with
// worktree sources skipped as the workspace loader asks: a SQLite store
// (metadata.json's, confined to the tracker directory, then beads.db) and the
// preferred local JSONL export. A metadata.json naming another backend means
// no SQLite candidate at all, beads.db included.
func workspaceCandidates(beadsDir string) []workspaceCandidate {
	var out []workspaceCandidate
	if !loader.IsBDWorkspace(beadsDir) {
		out = append(out, workspaceSQLiteCandidates(beadsDir)...)
	}
	if preferred, err := loader.FindJSONLPath(beadsDir); err == nil {
		if info, serr := os.Stat(preferred); serr == nil && info.Mode().IsRegular() {
			out = append(out, workspaceCandidate{path: preferred, modTime: info.ModTime(), priority: 50})
		}
	}
	return out
}

// workspaceSQLiteCandidates is bv's discoverSQLiteSources.
func workspaceSQLiteCandidates(beadsDir string) []workspaceCandidate {
	var candidates []string
	seen := map[string]bool{}
	addCandidate := func(p string) {
		clean := filepath.Clean(p)
		key := clean
		if abs, err := filepath.Abs(clean); err == nil && abs != "" {
			key = filepath.Clean(abs)
		}
		if resolved, err := filepath.EvalSymlinks(key); err == nil && resolved != "" {
			key = filepath.Clean(resolved)
		}
		if !seen[clean] && !seen[key] {
			seen[clean] = true
			seen[key] = true
			candidates = append(candidates, clean)
		}
	}
	var meta struct {
		Backend  string `json:"backend"`
		Database string `json:"database"`
	}
	if readWorkspaceMetadata(beadsDir, &meta) {
		backend := strings.ToLower(strings.TrimSpace(meta.Backend))
		if backend != "" && backend != "sqlite" {
			return nil
		}
		if metaPath, ok := metadataPathWithinDir(beadsDir, meta.Database); ok {
			addCandidate(metaPath)
		}
	}
	addCandidate(filepath.Join(beadsDir, "beads.db"))

	var out []workspaceCandidate
	for _, p := range candidates {
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			continue
		}
		mod := info.ModTime()
		if wal, werr := os.Stat(resolveWorkspaceTarget(p) + "-wal"); werr == nil && wal.ModTime().After(mod) {
			mod = wal.ModTime()
		}
		out = append(out, workspaceCandidate{sqlite: true, path: p, modTime: mod, priority: 100})
	}
	return out
}

// maxWorkspaceMetadataBytes is bv's ceiling on metadata.json.
const maxWorkspaceMetadataBytes = 1 << 20

// readWorkspaceMetadata is bv's datasource.ReadMetadataJSON: metadata.json is
// read only when it is a regular file — not a symlink, FIFO or device — that
// stays the same file between the check and the read, and is at most 1 MiB.
func readWorkspaceMetadata(beadsDir string, dst any) bool {
	metaPath := filepath.Join(beadsDir, "metadata.json")
	linfo, err := os.Lstat(metaPath)
	if err != nil || !linfo.Mode().IsRegular() || linfo.Size() > maxWorkspaceMetadataBytes {
		return false
	}
	f, err := os.Open(metaPath)
	if err != nil {
		return false
	}
	defer f.Close()
	finfo, err := f.Stat()
	if err != nil || !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) || finfo.Size() > maxWorkspaceMetadataBytes {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxWorkspaceMetadataBytes+1))
	if err != nil || len(raw) > maxWorkspaceMetadataBytes {
		return false
	}
	return json.Unmarshal(raw, dst) == nil
}

// metadataPathWithinDir is bv's datasource.ResolveMetadataPathWithinDir: the
// database metadata.json names counts only when it is a regular file inside
// the tracker directory, both as written and with symlinks resolved.
func metadataPathWithinDir(beadsDir, target string) (string, bool) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", false
	}
	baseAbs, err := filepath.Abs(beadsDir)
	if err != nil {
		return "", false
	}
	baseCanon, err := filepath.EvalSymlinks(baseAbs)
	if err != nil || baseCanon == "" {
		return "", false
	}
	candidate := target
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(baseAbs, candidate)
	}
	candAbs, err := filepath.Abs(candidate)
	if err != nil {
		return "", false
	}
	isWithin := func(base, p string) bool {
		rel, relErr := filepath.Rel(base, p)
		return relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	if !isWithin(baseAbs, candAbs) && (!filepath.IsAbs(target) || !isWithin(baseCanon, candAbs)) {
		return "", false
	}
	candCanon, err := filepath.EvalSymlinks(candAbs)
	if err != nil || candCanon == "" || !isWithin(baseCanon, candCanon) {
		return "", false
	}
	info, err := os.Stat(candCanon)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	return candAbs, true
}

// resolveWorkspaceTarget is bv's resolveSourceTargetPath: it follows a
// symlinked database to the file SQLite creates its -wal beside, through a
// dangling link as far as the links go.
func resolveWorkspaceTarget(p string) string {
	if strings.TrimSpace(p) == "" {
		return p
	}
	absPath, err := filepath.Abs(p)
	if err != nil {
		absPath = filepath.Clean(p)
	}
	if resolved, err := filepath.EvalSymlinks(absPath); err == nil && resolved != "" {
		return resolved
	}
	cur := absPath
	for depth := 0; depth < 8; depth++ {
		linkTarget, err := os.Readlink(cur)
		if err != nil {
			break
		}
		if !filepath.IsAbs(linkTarget) {
			linkTarget = filepath.Join(filepath.Dir(cur), linkTarget)
		}
		cur = filepath.Clean(linkTarget)
		if resolved, err := filepath.EvalSymlinks(cur); err == nil && resolved != "" {
			return resolved
		}
	}
	if evalDir, err := filepath.EvalSymlinks(filepath.Dir(cur)); err == nil && evalDir != "" {
		return filepath.Join(evalDir, filepath.Base(cur))
	}
	return cur
}

func sortWorkspaceCandidates(sources []workspaceCandidate) {
	rank := func(c workspaceCandidate) int {
		if c.sqlite {
			return 0
		}
		name := filepath.Base(c.path)
		for i, preferred := range loader.PreferredJSONLNames {
			if name == preferred {
				return len(loader.PreferredJSONLNames) - i
			}
		}
		return 0
	}
	sort.Slice(sources, func(i, j int) bool {
		left, right := sources[i], sources[j]
		if !left.modTime.Equal(right.modTime) {
			return left.modTime.After(right.modTime)
		}
		if left.priority != right.priority {
			return left.priority > right.priority
		}
		if rl, rr := rank(left), rank(right); rl != rr {
			return rl > rr
		}
		return left.path < right.path
	})
}

// maxJSONLErrorRate is bv's datasource.DefaultValidationOptions().MaxJSONLErrorRate.
const maxJSONLErrorRate = 0.10

// loadStandardRepoIssues is bv's `loadStandardRepoIssues`: the freshest of a
// member's sources, falling back to the next when it is unreadable or mostly
// errors. SQLite is read through vbx's own reader (sqlite.go), because bv's
// is in an internal package.
func loadStandardRepoIssues(
	beadsDir string,
	result *workspace.LoadResult,
	corruptSQLitePaths *[]string,
	warnSourceFallback func(string),
	emitParseWarning func(string),
) ([]model.Issue, string, error) {
	sources := workspaceCandidates(beadsDir)
	if len(sources) == 0 {
		// Delegate to FindJSONLPath to preserve exact missing-source diagnostics.
		jsonlPath, findErr := loader.FindJSONLPath(beadsDir)
		if findErr != nil {
			return nil, beadsDir, findErr
		}
		sources = []workspaceCandidate{{path: jsonlPath, priority: 50}}
	}
	sortWorkspaceCandidates(sources)

	var lastErr error
	var lastSourcePath string
	for idx, candidate := range sources {
		hasMore := idx < len(sources)-1
		lastSourcePath = candidate.path

		if candidate.sqlite {
			if valErr := validateSQLiteSource(candidate.path); valErr != nil {
				lastErr = valErr
				*corruptSQLitePaths = append(*corruptSQLitePaths, candidate.path)
				if hasMore {
					warnSourceFallback(fmt.Sprintf("SQLite source %s failed validation, falling back: %v", candidate.path, valErr))
					continue
				}
				return nil, candidate.path, valErr
			}
			snapshot, stats, dropped, readErr := LoadSQLite(candidate.path)
			if readErr != nil {
				lastErr = readErr
				*corruptSQLitePaths = append(*corruptSQLitePaths, candidate.path)
				if hasMore {
					warnSourceFallback(fmt.Sprintf("SQLite source %s failed during read, falling back: %v", candidate.path, readErr))
					continue
				}
				return nil, candidate.path, readErr
			}
			errCount := stats.Errors
			total := stats.Valid + errCount
			if errCount > 0 && hasMore && (total == 0 || float64(errCount)/float64(total) > maxJSONLErrorRate) {
				lastErr = fmt.Errorf("SQLite source %s had %d issue/read errors", candidate.path, errCount)
				*corruptSQLitePaths = append(*corruptSQLitePaths, candidate.path)
				warnSourceFallback(fmt.Sprintf("SQLite source %s had %d errors, falling back", candidate.path, errCount))
				continue
			}
			result.SourceKind = sourceKindSQLite
			result.ParseStats = stats
			for _, w := range dropped {
				emitParseWarning(w)
			}
			return snapshot, candidate.path, nil
		}

		var stats loader.ParseStats
		var buffered []string
		options := loader.ParseOptions{
			Stats:          &stats,
			WarningHandler: func(msg string) { buffered = append(buffered, msg) },
		}
		issues, loadErr := loader.LoadIssuesFromFileWithOptions(candidate.path, options)
		if loadErr != nil {
			lastErr = loadErr
			if hasMore {
				warnSourceFallback(fmt.Sprintf("JSONL source %s failed to read, falling back: %v", candidate.path, loadErr))
				continue
			}
			return nil, candidate.path, loadErr
		}
		if stats.Valid == 0 && stats.Errors+stats.Skipped > 0 {
			emptyErr := fmt.Errorf("no issue records (%d non-issue/error lines, 0 valid issues)", stats.Errors+stats.Skipped)
			lastErr = emptyErr
			if hasMore {
				warnSourceFallback(fmt.Sprintf("JSONL source %s contained no valid issues, falling back: %v", candidate.path, emptyErr))
				continue
			}
			result.ParseStats = stats
			for _, w := range buffered {
				emitParseWarning(w)
			}
			return nil, candidate.path, emptyErr
		}
		if hasMore && stats.ErrorRate() > maxJSONLErrorRate {
			lastErr = fmt.Errorf("JSONL error rate %.1f%% exceeds max %.1f%%", stats.ErrorRate()*100, maxJSONLErrorRate*100)
			warnSourceFallback(fmt.Sprintf("JSONL source %s exceeded error threshold (%.1f%%), falling back", candidate.path, stats.ErrorRate()*100))
			continue
		}
		result.SourceKind = sourceKindJSONLLocal
		result.ParseStats = stats
		for _, w := range buffered {
			emitParseWarning(w)
		}
		return issues, candidate.path, nil
	}

	if lastErr == nil {
		lastErr = fmt.Errorf("no valid issue source found in %s", beadsDir)
	}
	return nil, lastSourcePath, lastErr
}

// validateSQLiteSource is bv's `validateSQLite` without the issue count: the
// file opens read-only, passes `integrity_check`, and has an `issues` table
// with the id, title and status columns.
func validateSQLiteSource(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("cannot access file: %w", err)
	}
	if info.IsDir() {
		return fmt.Errorf("path is a directory, not a file")
	}
	db, err := sql.Open("sqlite", sqliteReadOnlyDSN(path))
	if err != nil {
		return fmt.Errorf("cannot open database: %w", err)
	}
	defer db.Close()

	ctx := context.Background()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("cannot begin read-only transaction: %w", err)
	}
	defer tx.Rollback()

	var integrity string
	if err := tx.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil {
		return fmt.Errorf("integrity check failed: %w", err)
	}
	if integrity != "ok" {
		return fmt.Errorf("database corrupt: %s", integrity)
	}
	var table string
	err = tx.QueryRowContext(ctx, "SELECT name FROM sqlite_master WHERE type='table' AND name='issues'").Scan(&table)
	if err == sql.ErrNoRows {
		return fmt.Errorf("missing issues table")
	}
	if err != nil {
		return fmt.Errorf("cannot query schema: %w", err)
	}
	rows, err := tx.QueryContext(ctx, "PRAGMA table_info(issues)")
	if err != nil {
		return fmt.Errorf("cannot query table info: %w", err)
	}
	defer rows.Close()
	columns := map[string]bool{}
	for rows.Next() {
		var cid, notNull, pk int
		var name, colType string
		var dflt interface{}
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return fmt.Errorf("cannot scan column info: %w", err)
		}
		columns[strings.ToLower(name)] = true
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("error iterating column info: %w", err)
	}
	for _, col := range []string{"id", "title", "status"} {
		if !columns[col] {
			return fmt.Errorf("missing required column: %s", col)
		}
	}
	return nil
}

func workspaceLoadResultIdentity(result workspace.LoadResult) string {
	if strings.TrimSpace(result.RepoPath) != "" {
		return fmt.Sprintf("%q (path %q)", result.RepoName, result.RepoPath)
	}
	return fmt.Sprintf("%q", result.RepoName)
}

func knownRepoPrefixes(repos []workspace.RepoConfig) map[string]bool {
	prefixes := make(map[string]bool, len(repos))
	for _, repo := range repos {
		if !repo.IsEnabled() {
			continue
		}
		if prefix := repo.GetPrefix(); prefix != "" {
			prefixes[prefix] = true
		}
	}
	return prefixes
}

func sourceRepoKeyFromPrefix(prefix string) string {
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(prefix), "-:_"))
}

// namespaceIssues is `AggregateLoader.namespaceIssues`: the prefix on every
// id, dependency and comment reference, in place.
func namespaceIssues(issues []model.Issue, prefix string, localIDs, known map[string]bool) []model.Issue {
	sourceRepo := sourceRepoKeyFromPrefix(prefix)
	for i := range issues {
		issue := &issues[i]
		issue.ID = workspace.QualifyID(issue.ID, prefix)
		issue.SourceRepo = sourceRepo
		for _, dep := range issue.Dependencies {
			if dep == nil {
				continue
			}
			dep.IssueID = workspace.QualifyID(dep.IssueID, prefix)
			// A local id is qualified; one already carrying a known prefix is
			// an external reference; anything else is assumed local.
			if localIDs[dep.DependsOnID] || !hasKnownPrefix(dep.DependsOnID, known) {
				dep.DependsOnID = workspace.QualifyID(dep.DependsOnID, prefix)
			}
		}
		for _, comment := range issue.Comments {
			if comment != nil {
				comment.IssueID = workspace.QualifyID(comment.IssueID, prefix)
			}
		}
	}
	return issues
}

func hasKnownPrefix(id string, known map[string]bool) bool {
	for prefix := range known {
		if len(id) > len(prefix) && id[:len(prefix)] == prefix {
			return true
		}
	}
	return false
}
