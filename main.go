package main

import (
	"fmt"
	"io"
	"os"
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
	BufferSize      int      `long:"buffer-size" description:"Buffer size in bytes for buffered I/O (default: 1MB)"`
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
	if strings.HasPrefix(arg, "."+string(os.PathSeparator)) ||
		strings.HasPrefix(arg, ".."+string(os.PathSeparator)) ||
		strings.HasPrefix(arg, string(os.PathSeparator)) {
		return false
	}
	if strings.HasPrefix(arg, "$") {
		return true
	}
	if strings.Contains(arg, "@") || strings.Contains(arg, "|") || strings.Contains(arg, ":") {
		return true
	}
	if strings.ContainsAny(arg, "+-*/") {
		syntax, err := parseSelectorSyntax(arg)
		if err == nil {
			if _, err := parseColumnSpec(syntax.column); err == nil {
				return true
			}
		}
	}
	return false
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
		if strings.ContainsRune(arg, os.PathSeparator) || strings.HasPrefix(arg, "."+string(os.PathSeparator)) {
			info, err := os.Stat(arg)
			if err == nil && !info.IsDir() {
				splitIdx = i
				continue
			}
			return nil, nil, fmt.Errorf("%s: no such file or directory", arg)
		}
		info, err := os.Stat(arg)
		if err == nil && !info.IsDir() {
			splitIdx = i
			continue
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
		if arg == "--" {
			return args
		}
		if len(arg) > 1 && arg[0] == '-' && ((arg[1] >= '0' && arg[1] <= '9') || arg[1] == '$' || arg[1] == '(') {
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
	args, err := p.ParseArgs(sanitizeArgs(os.Args[1:]))
	if err != nil {
		if fe, ok := err.(*flags.Error); ok && fe.Type == flags.ErrHelp {
			return nil
		}
		return err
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
