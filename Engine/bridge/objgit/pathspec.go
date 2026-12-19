package objgit

import (
	"path"
	"strings"
)

// pathspec is the subset of git's pathspec language bv's correlation package
// uses: literal paths (a file, or a directory and everything under it),
// `:(exclude,glob)<dir>/**` to leave a top-level directory out, and
// `:(exclude,glob)**/<name>/**` (bv v0.27.0+) to leave out a directory of
// that name at any depth. Paths are relative to the command's directory, as
// git's are, and stored relative to the worktree root.
type pathspec struct {
	include []string // root-relative; "" matches everything
	exclude []string // root-relative directory prefixes, each ending in "/"
	// excludeAnywhere is `**/<name>/**`: any directory called name at or
	// below base excludes everything under it.
	excludeAnywhere []anywhere
}

// anywhere is one `**/<name>/**` exclusion. base is the root-relative
// directory the glob is anchored at ("" for the root), with a trailing "/"
// unless it is the root.
type anywhere struct {
	base string
	name string
}

// within reports whether p — a file, or a directory with a trailing "/" —
// lies inside a directory called a.name somewhere below a.base. `**/` in a
// glob pathspec matches zero or more whole directories, and `*` never
// crosses a "/", so only whole components match.
func (a anywhere) within(p string) bool {
	rest, ok := strings.CutPrefix(p, a.base)
	if !ok {
		return false
	}
	return strings.HasPrefix(rest, a.name+"/") || strings.Contains(rest, "/"+a.name+"/")
}

// parsePathspec reads the arguments after `--`.
func (r *repo) parsePathspec(args []string) (*pathspec, error) {
	if len(args) == 0 {
		return nil, nil
	}
	ps := &pathspec{}
	for _, arg := range args {
		if strings.HasPrefix(arg, ":(exclude,glob)") {
			pattern := strings.TrimPrefix(arg, ":(exclude,glob)")
			if name, ok := strings.CutPrefix(pattern, "**/"); ok {
				name, ok = strings.CutSuffix(name, "/**")
				if !ok || name == "" || strings.ContainsAny(name, "*?[\\/") {
					return nil, unsupported("pathspec %q", arg)
				}
				base := r.rooted(".")
				if base != "" {
					base += "/"
				}
				ps.excludeAnywhere = append(ps.excludeAnywhere, anywhere{base: base, name: name})
				continue
			}
			dir, ok := strings.CutSuffix(pattern, "/**")
			if !ok || dir == "" || strings.ContainsAny(dir, "*?[\\") {
				return nil, unsupported("pathspec %q", arg)
			}
			// Glob magic anchors at the top of the repository's working
			// directory — the command's directory, for a relative pattern.
			ps.exclude = append(ps.exclude, r.rooted(dir)+"/")
			continue
		}
		if strings.HasPrefix(arg, ":") || strings.ContainsAny(arg, "*?[\\") {
			return nil, unsupported("pathspec %q", arg)
		}
		ps.include = append(ps.include, r.rooted(arg))
	}
	if len(ps.include) == 0 {
		// Only exclusions: git matches them against everything.
		ps.include = []string{r.rooted(".")}
	}
	return ps, nil
}

// rooted turns a path relative to the command's directory into one relative
// to the worktree root, "" meaning the root itself.
func (r *repo) rooted(p string) string {
	joined := path.Clean(path.Join(r.prefix, p))
	if joined == "." {
		return ""
	}
	return joined
}

// matches reports whether a file path is selected.
func (ps *pathspec) matches(p string) bool {
	if ps == nil {
		return true
	}
	for _, ex := range ps.exclude {
		if strings.HasPrefix(p, ex) {
			return false
		}
	}
	for _, ex := range ps.excludeAnywhere {
		if ex.within(p) {
			return false
		}
	}
	for _, in := range ps.include {
		if in == "" || p == in || strings.HasPrefix(p, in+"/") {
			return true
		}
	}
	return false
}

// descend reports whether a directory can hold a selected path, so the tree
// diff need not open the ones that cannot.
func (ps *pathspec) descend(dir string) bool {
	if ps == nil {
		return true
	}
	for _, ex := range ps.exclude {
		if dir+"/" == ex || strings.HasPrefix(dir+"/", ex) {
			return false
		}
	}
	for _, ex := range ps.excludeAnywhere {
		if ex.within(dir + "/") {
			return false
		}
	}
	for _, in := range ps.include {
		if in == "" || dir == in || strings.HasPrefix(dir, in+"/") ||
			strings.HasPrefix(in, dir+"/") {
			return true
		}
	}
	return false
}
