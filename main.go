package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	flags "github.com/jessevdk/go-flags"
)

const defaultSeparators = " \t\v\f\r"
const defaultOutputDelimiter = " "
const defaultBufferSize = 1 << 20
const unmatchedField = "[UNMATCHED]"

type options struct {
	Separators      []string `short:"F" long:"field-delimiter" description:"Single-byte input field delimiter. Repeat to use multiple delimiters."`
	OutputDelimiter string   `short:"O" long:"output-delimiter" description:"String used to separate output fields (default: space)."`
	BufferSize      int      `long:"buffer-size" description:"Maximum input line bytes excluding LF or CRLF (default: 1 MiB)"`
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

func looksLikeSelector(arg string) bool {
	// Check paths before treating a Windows drive colon as a column range.
	path := filepath.ToSlash(arg)
	if filepath.IsAbs(arg) || strings.HasPrefix(path, "./") ||
		strings.HasPrefix(path, "../") || strings.HasPrefix(path, "/") {
		return false
	}
	if strings.HasPrefix(arg, "$") {
		return true
	}
	if strings.Contains(arg, "@") || strings.Contains(arg, "|") || strings.Contains(arg, ":") {
		return true
	}
	// A valid column or expression wins even when a file has the same name.
	_, err := parseColumnSpec(arg)
	return err == nil
}

func splitSelectorAndFileArgs(args []string) ([]string, []string, error) {
	for i, arg := range args {
		if arg == "--" {
			return args[:i], args[i+1:], nil
		}
	}

	splitIdx := len(args)
	for i := len(args) - 1; i >= 0; i-- {
		arg := args[i]
		if arg == "-" {
			splitIdx = i
			continue
		}
		if looksLikeSelector(arg) {
			break
		}
		info, err := os.Stat(arg)
		if err == nil && !info.IsDir() {
			splitIdx = i
			continue
		}
		if strings.Contains(filepath.ToSlash(arg), "/") {
			return nil, nil, fmt.Errorf("%s: no such file or directory", arg)
		}
		break
	}

	return args[:splitIdx], args[splitIdx:], nil
}

func processFiles(files []string, out io.Writer, opts options, selectors []*selector) error {
	if len(files) == 0 {
		return process(os.Stdin, out, opts, selectors)
	}

	for _, f := range files {
		var r io.ReadCloser
		if f == "-" {
			r = io.NopCloser(os.Stdin)
		} else {
			file, err := os.Open(f)
			if err != nil {
				return err
			}
			r = file
		}
		err := process(r, out, opts, selectors)
		_ = r.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func sanitizeArgs(args []string) []string {
	for i, arg := range args {
		negative := len(arg) > 1 && arg[0] == '-' &&
			((arg[1] >= '0' && arg[1] <= '9') || arg[1] == '$' || arg[1] == '(')
		// go-flags consumes the first "--". Insert one so negative selectors
		// and the user's explicit file separator survive option parsing.
		if arg == "--" || negative {
			sanitized := make([]string, 0, len(args)+1)
			sanitized = append(sanitized, args[:i]...)
			sanitized = append(sanitized, "--")
			sanitized = append(sanitized, args[i:]...)
			return sanitized
		}
	}
	return args
}

func run() error {
	var opts options
	p := flags.NewParser(&opts, flags.Default)
	p.Usage = "[OPTIONS] <selector>... [--] [FILE...]"
	args, err := p.ParseArgs(sanitizeArgs(os.Args[1:]))
	if err != nil {
		if fe, ok := err.(*flags.Error); ok && fe.Type == flags.ErrHelp {
			return nil
		}
		return err
	}

	// A leading "--" only ends option parsing (e.g. knife -- -1).
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	selectorArgs, fileArgs, err := splitSelectorAndFileArgs(args)
	if err != nil {
		return err
	}

	selectors, err := parseSelectors(selectorArgs)
	if err != nil {
		return fmt.Errorf("invalid syntax: %s", err)
	}
	if len(selectors) == 0 {
		return fmt.Errorf("at least one column selector is required")
	}

	return processFiles(fileArgs, os.Stdout, opts, selectors)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
}
