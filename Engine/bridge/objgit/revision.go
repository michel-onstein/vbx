package objgit

import (
	"errors"
	"fmt"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// minPrefix is the shortest abbreviated hash git accepts as a revision.
const minPrefix = 4

// refRules are git's dwim rules, in git's order (gitrevisions(7)). The first
// is restricted to pseudo-ref spellings such as HEAD, as git restricts it.
var refRules = []string{
	"%s",
	"refs/%s",
	"refs/tags/%s",
	"refs/heads/%s",
	"refs/remotes/%s",
	"refs/remotes/%s/HEAD",
}

// ResolveCommit turns a revision into a commit hash by git's rules, for the
// engine's time travel as for objgit's own commands: a full hash is a hash, a
// name that is a ref is that ref — before any abbreviated hash, so a branch
// called `beef` is the branch — and an abbreviated hash must be at least four
// characters and name exactly one object. go-git's ResolveRevision tries the
// hash first, has no minimum and takes the first match, so a branch named
// `2025` resolved to whichever commit began that way.
//
// An annotated tag is peeled to the commit it points at, as `^{commit}` does.
func ResolveCommit(g *git.Repository, rev string) (plumbing.Hash, error) {
	h, err := resolveObject(g, rev)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	return peelToCommit(g, h)
}

// ResolveObject is rev-parse: the object the revision names, an annotated tag
// as the tag object itself.
func ResolveObject(g *git.Repository, rev string) (plumbing.Hash, error) {
	return resolveObject(g, rev)
}

var errAmbiguous = errors.New("ambiguous")

func resolveObject(g *git.Repository, rev string) (plumbing.Hash, error) {
	cut := strings.IndexAny(rev, "~^:@")
	base, rest := rev, ""
	if cut == 0 && rev == "@" {
		base = "HEAD"
	} else if cut >= 0 {
		base, rest = rev[:cut], rev[cut:]
	}
	if base == "" || strings.HasPrefix(rest, ":") || strings.HasPrefix(rest, "@") {
		return plumbing.ZeroHash, fmt.Errorf("unsupported revision %q", rev)
	}
	h, err := resolveName(g, base)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if rest == "" {
		return h, nil
	}
	// The suffix (~3, ^2, ^{commit}) is go-git's, applied to a full hash,
	// which it takes as a hash.
	out, err := g.ResolveRevision(plumbing.Revision(h.String() + rest))
	if err != nil {
		return plumbing.ZeroHash, err
	}
	return *out, nil
}

func resolveName(g *git.Repository, name string) (plumbing.Hash, error) {
	if len(name) == 40 && isHexString(name) {
		return plumbing.NewHash(name), nil
	}
	for i, rule := range refRules {
		if i == 0 && !isPseudoRef(name) {
			continue
		}
		ref, err := g.Reference(plumbing.ReferenceName(fmt.Sprintf(rule, name)), true)
		if err == nil {
			return ref.Hash(), nil
		}
	}
	if len(name) >= minPrefix && len(name) < 40 && isHexString(name) {
		return uniquePrefix(g, strings.ToLower(name))
	}
	return plumbing.ZeroHash, fmt.Errorf("unknown revision %q", name)
}

func isPseudoRef(name string) bool {
	for i := 0; i < len(name); i++ {
		if c := name[i]; (c < 'A' || c > 'Z') && c != '_' {
			return false
		}
	}
	return name != ""
}

// uniquePrefix finds the one object whose hash begins with prefix.
func uniquePrefix(g *git.Repository, prefix string) (plumbing.Hash, error) {
	iter, err := g.Storer.IterEncodedObjects(plumbing.AnyObject)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	defer iter.Close()
	var found plumbing.Hash
	n := 0
	stop := errors.New("stop")
	err = iter.ForEach(func(o plumbing.EncodedObject) error {
		if strings.HasPrefix(o.Hash().String(), prefix) {
			found = o.Hash()
			if n++; n > 1 {
				return stop
			}
		}
		return nil
	})
	if err != nil && err != stop {
		return plumbing.ZeroHash, err
	}
	switch n {
	case 0:
		return plumbing.ZeroHash, fmt.Errorf("unknown revision %q", prefix)
	case 1:
		return found, nil
	}
	return plumbing.ZeroHash, fmt.Errorf("short object ID %s is ambiguous: %w", prefix, errAmbiguous)
}

// peelToCommit follows annotated tags to a commit; anything else is no commit.
func peelToCommit(g *git.Repository, h plumbing.Hash) (plumbing.Hash, error) {
	for range 16 {
		if _, err := g.CommitObject(h); err == nil {
			return h, nil
		}
		t, err := g.TagObject(h)
		if err != nil {
			return plumbing.ZeroHash, fmt.Errorf("%s is not a commit", h)
		}
		if t.TargetType != plumbing.CommitObject && t.TargetType != plumbing.TagObject {
			return plumbing.ZeroHash, fmt.Errorf("%s is not a commit", h)
		}
		h = t.Target
	}
	return plumbing.ZeroHash, fmt.Errorf("tag chain too deep")
}
