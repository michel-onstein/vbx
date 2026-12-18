package objgit

import (
	"crypto/sha1"
	"fmt"
	"strings"
	"testing"
)

// revisionRepo has three commits, so the first four characters of an older
// one are free to be used as a branch name.
func revisionRepo(t *testing.T) *testRepo {
	r := newRepo(t)
	for i, msg := range []string{"one", "two", "three"} {
		r.write("a.txt", fmt.Sprintf("%d\n", i))
		r.commit("ada", msg+"\n", "")
	}
	return r
}

// A ref wins over an abbreviated hash, as in git. go-git tried the hash first,
// so a branch named for the start of another commit resolved to that commit
// (vbx-rw5p).
func TestARefIsResolvedBeforeAHashPrefix(t *testing.T) {
	r := revisionRepo(t)
	older := strings.TrimSpace(r.git("rev-parse", "HEAD~2"))
	name := older[:4]
	r.git("branch", name, "HEAD")
	if !strings.HasSuffix(strings.TrimSpace(r.git("rev-parse", name)), strings.TrimSpace(r.git("rev-parse", "HEAD"))) {
		t.Fatal("scenario: git no longer resolves the branch first")
	}
	compare(t, r.dir, "", "rev-parse", name)
	compare(t, r.dir, "", "log", "--format=%H", name)
	compare(t, r.dir, "", "rev-parse", name+"~1")
}

// A name that is all digits is a ref when a ref has it.
func TestANumericBranchNameIsABranch(t *testing.T) {
	r := revisionRepo(t)
	r.git("branch", "2025", "HEAD~1")
	compare(t, r.dir, "", "rev-parse", "2025")
	compare(t, r.dir, "", "log", "--format=%H", "2025")
}

// A prefix under four characters is not a revision in git.
func TestAShortPrefixIsRefused(t *testing.T) {
	r := revisionRepo(t)
	head := strings.TrimSpace(r.git("rev-parse", "HEAD"))
	compare(t, r.dir, "", "rev-parse", head[:3])
	compare(t, r.dir, "", "log", "--format=%H", head[:3])
	compare(t, r.dir, "", "rev-parse", head[:7])
	compare(t, r.dir, "", "rev-parse", head)
}

// Two objects sharing a prefix make it ambiguous; git refuses, go-git took the
// first.
func TestAnAmbiguousPrefixIsRefused(t *testing.T) {
	r := revisionRepo(t)
	seen := map[string]string{}
	var a, b string
	for i := 0; ; i++ {
		body := fmt.Sprintf("blob %d\n", i)
		sum := sha1.Sum([]byte(fmt.Sprintf("blob %d\x00%s", len(body), body)))
		key := fmt.Sprintf("%x", sum[:2])
		if prev, ok := seen[key]; ok {
			a, b = prev, body
			break
		}
		seen[key] = body
	}
	for _, body := range []string{a, b} {
		r.write("blob.txt", body)
		r.git("hash-object", "-w", "blob.txt")
	}
	sum := sha1.Sum([]byte(fmt.Sprintf("blob %d\x00%s", len(a), a)))
	prefix := fmt.Sprintf("%x", sum[:2])
	if out := r.git("cat-file", "--batch-check=%(objectname)", "--batch-all-objects"); strings.Count(out, "\n"+prefix) < 1 && !strings.HasPrefix(out, prefix) {
		t.Fatal("scenario: the objects were not written")
	}
	compare(t, r.dir, "", "rev-parse", prefix)
	compare(t, r.dir, "", "log", "--format=%H", prefix)
}

// rev-parse prints the tag object of an annotated tag, where log walks the
// commit it points at.
func TestAnAnnotatedTagIsTheTagObject(t *testing.T) {
	r := revisionRepo(t)
	r.git("-c", "user.name=ada", "-c", "user.email=a@x", "tag", "-a", "v1", "-m", "release", "HEAD~1")
	r.git("tag", "light", "HEAD~2")
	tag := strings.TrimSpace(r.git("rev-parse", "v1"))
	if tag == strings.TrimSpace(r.git("rev-parse", "v1^{commit}")) {
		t.Fatal("scenario: the tag is not annotated")
	}
	compare(t, r.dir, "", "rev-parse", "v1")
	compare(t, r.dir, "", "rev-parse", "light")
	compare(t, r.dir, "", "log", "--format=%H", "v1")
	compare(t, r.dir, "", "rev-parse", "v1~1")
	compare(t, r.dir, "", "cat-file", "-s", "v1")
}
