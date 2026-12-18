package objgit

import (
	"bytes"
	"context"
	"io"
	"os"
	"testing"
)

// benchLines is the shape of one history report: a handful of command lines
// against the same repository.
var benchLines = [][]string{
	{"rev-parse", "HEAD"},
	{"log", "-1", "--format=%H"},
	{"log", "--name-status", "--format=%H", "-n", "200", "--", ".beads"},
	{"log", "--format=%H%x00%an%x00%aI%x00%s", "-n", "200"},
	{"show", "--name-only", "--format=", "HEAD"},
	{"show", "--numstat", "--format=", "HEAD"},
	{"show", "-s", "--format=%aI%x00%cI", "HEAD"},
	{"cat-file", "-s", "HEAD:Package.swift"},
}

func benchDir(b *testing.B) string {
	d := os.Getenv("OBJGIT_BENCH_DIR")
	if d == "" {
		d = "../../.."
	}
	return d
}

// BenchmarkReportPerCallOpen is today's behaviour: each line opens the repository.
func BenchmarkReportPerCallOpen(b *testing.B) {
	dir := benchDir(b)
	for i := 0; i < b.N; i++ {
		for _, a := range benchLines {
			_ = Run(context.Background(), dir, a, nil, io.Discard)
		}
	}
}

// BenchmarkReportSharedOpen opens once and reuses the handle for every line.
func BenchmarkReportSharedOpen(b *testing.B) {
	dir := benchDir(b)
	for i := 0; i < b.N; i++ {
		r, err := open(dir)
		if err != nil {
			b.Fatal(err)
		}
		for _, a := range benchLines {
			var out bytes.Buffer
			switch a[0] {
			case "log":
				_ = r.log(context.Background(), a[1:], &out)
			case "show":
				_ = r.show(context.Background(), a[1:], &out)
			case "rev-parse":
				_ = r.revParse(a[1:], &out)
			case "cat-file":
				_ = r.catFile(context.Background(), a[1:], nil, &out)
			}
		}
	}
}

// BenchmarkOpenOnly isolates the open cost.
func BenchmarkOpenOnly(b *testing.B) {
	dir := benchDir(b)
	for i := 0; i < b.N; i++ {
		if _, err := open(dir); err != nil {
			b.Fatal(err)
		}
	}
}
