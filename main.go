package main

import (
	"fmt"
	"os"

	flags "github.com/jessevdk/go-flags"
)

const defaultSeparators = " \t\v\f\r"
const defaultOutputDelimiter = " "
const defaultBufferSize = 1 << 20
const unmatchedField = "[UNMATCHED]"

type options struct {
	Separators      []string `short:"F" long:"field-delimiter" description:"Single-byte input field delimiter. Repeat to use multiple delimiters."`
	OutputDelimiter string   `short:"O" long:"output-delimiter" description:"String used to separate output fields (default: space)."`
	BufferSize      int      `long:"buffer-size" description:"Buffer size in bytes for buffered I/O (default: 1MB)"`
	Header          bool     `long:"header" description:"Resolve column selectors from the first input row."`
}

func normalizeOptions(opts options) int {
	bufSize := opts.BufferSize
	if bufSize <= 0 {
		bufSize = defaultBufferSize
	}

	return bufSize
}
func outputDelimiter(opts options) string {
	if opts.OutputDelimiter == "" {
		return defaultOutputDelimiter
	}
	return opts.OutputDelimiter
}

func hasCommandSelector(selectors []*selector) bool {
	for _, s := range selectors {
		if s.cmd != "" {
			return true
		}
	}
	return false
}

func run() error {
	var opts options
	args, err := flags.Parse(&opts)
	if err != nil {
		if fe, ok := err.(*flags.Error); ok && fe.Type == flags.ErrHelp {
			os.Exit(0)
		}
		os.Exit(1)
	}

	selectors, err := parseSelectors(args)
	if err != nil {
		return fmt.Errorf("invalid syntax: %s", err)
	}
	if len(selectors) == 0 {
		return fmt.Errorf("at least one column selector is required")
	}

	return process(os.Stdin, os.Stdout, opts, selectors)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
}
