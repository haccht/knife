package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestInputLineByteLimit(t *testing.T) {
	for _, limit := range []int{1, 8, 16, 32} {
		for _, end := range []string{"\n", "\r\n", ""} {
			for _, n := range []int{limit, limit + 1} {
				t.Run(fmt.Sprintf("limit=%d/size=%d/end=%q", limit, n, end), func(t *testing.T) {
					line := strings.Repeat("x", n)
					out, err := execute(t, line+end, options{BufferSize: limit}, "1")
					if n > limit {
						if err == nil || !strings.Contains(err.Error(), "exceeds buffer size") {
							t.Fatalf("expected line size error, got %v", err)
						}
						return
					}
					if err != nil || out != line+"\n" {
						t.Fatalf("out=%q err=%v", out, err)
					}
				})
			}
		}
	}
}

func TestInputLineLimitCountsBytesPerRow(t *testing.T) {
	opts := options{BufferSize: 3}
	out, err := execute(t, "あ\r\n123\nい", opts, "1")
	if err != nil || out != "あ\n123\nい\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if _, err := execute(t, "あa\n", opts, "1"); err == nil {
		t.Fatal("accepted four bytes with a three-byte limit")
	}
}

func TestInputLineLimitCountsLoneCRAtEOF(t *testing.T) {
	if _, err := execute(t, "abc\r", options{BufferSize: 3}, "1"); err == nil {
		t.Fatal("accepted four bytes with a three-byte limit")
	}
}
