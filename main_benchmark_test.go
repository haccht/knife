package main

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
)

func generateBenchmarkData(numLines int, numCols int) []byte {
	var sb strings.Builder
	for i := 0; i < numLines; i++ {
		for j := 0; j < numCols; j++ {
			if j > 0 {
				sb.WriteByte(' ')
			}
			fmt.Fprintf(&sb, "col%d_%d", j+1, i)
		}
		sb.WriteByte('\n')
	}
	return []byte(sb.String())
}

func generateCSVBenchmarkData(numLines int, numCols int) []byte {
	var sb strings.Builder
	for i := 0; i < numLines; i++ {
		for j := 0; j < numCols; j++ {
			if j > 0 {
				sb.WriteByte(',')
			}
			fmt.Fprintf(&sb, "val%d_%d", j+1, i)
		}
		sb.WriteByte('\n')
	}
	return []byte(sb.String())
}

func BenchmarkProcessSpaceSeparated(b *testing.B) {
	data := generateBenchmarkData(10000, 10)
	selectors, err := parseSelectors([]string{"1", "3", "5"})
	if err != nil {
		b.Fatal(err)
	}
	opts := options{}

	b.ResetTimer()
	b.SetBytes(int64(len(data)))
	for i := 0; i < b.N; i++ {
		r := bytes.NewReader(data)
		err := process(r, io.Discard, opts, selectors)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkProcessExplicitCSVSingleByte(b *testing.B) {
	data := generateCSVBenchmarkData(10000, 10)
	selectors, err := parseSelectors([]string{"1", "3", "5"})
	if err != nil {
		b.Fatal(err)
	}
	opts := options{Separators: []string{","}}

	b.ResetTimer()
	b.SetBytes(int64(len(data)))
	for i := 0; i < b.N; i++ {
		r := bytes.NewReader(data)
		err := process(r, io.Discard, opts, selectors)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkProcessManyColumnsEarlyExit(b *testing.B) {
	// 50 columns, selecting only columns 1 and 2
	data := generateBenchmarkData(10000, 50)
	selectors, err := parseSelectors([]string{"1", "2"})
	if err != nil {
		b.Fatal(err)
	}
	opts := options{}

	b.ResetTimer()
	b.SetBytes(int64(len(data)))
	for i := 0; i < b.N; i++ {
		r := bytes.NewReader(data)
		err := process(r, io.Discard, opts, selectors)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkProcessArithmetic(b *testing.B) {
	// 10,000 lines with numeric fields
	var sb strings.Builder
	for i := 0; i < 10000; i++ {
		fmt.Fprintf(&sb, "a b c %d %d %d\n", i, i*2, i*3)
	}
	data := []byte(sb.String())
	selectors, err := parseSelectors([]string{"1", "2", "3", "$4+$5+$6"})
	if err != nil {
		b.Fatal(err)
	}
	opts := options{}

	b.ResetTimer()
	b.SetBytes(int64(len(data)))
	for i := 0; i < b.N; i++ {
		r := bytes.NewReader(data)
		err := process(r, io.Discard, opts, selectors)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkComparison(b *testing.B) {
	// Generate 100,000 lines with 5 numeric columns
	var sb strings.Builder
	for i := 0; i < 100000; i++ {
		fmt.Fprintf(&sb, "%d %d %d %d %d\n", (i%100)+1, (i%50)+1, (i%30)+1, (i%20)+1, (i%10)+1)
	}
	data := []byte(sb.String())

	cases := []struct {
		name string
		args []string
	}{
		{"1", []string{"1"}},
		{":", []string{":"}},
		{"2:3", []string{"2:3"}},
		{"$1", []string{"$1"}},
		{"$1_$2", []string{"$1", "$2"}},
		{"-1", []string{"-1"}},
		{"-1:-2", []string{"-1:-2"}},
		{"$1+$2/2", []string{"$1+$2/2"}},
		{"1_2_$1+$2/2", []string{"1", "2", "$1+$2/2"}},
	}

	opts := options{}

	for _, tc := range cases {
		tc := tc
		b.Run(tc.name, func(b *testing.B) {
			selectors, err := parseSelectors(tc.args)
			if err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			b.SetBytes(int64(len(data)))
			for i := 0; i < b.N; i++ {
				r := bytes.NewReader(data)
				err := process(r, io.Discard, opts, selectors)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

