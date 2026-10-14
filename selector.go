package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type selector struct {
	lidx      int
	ridx      int
	lopen     bool
	ropen     bool
	re        *regexp.Regexp
	cmd       string
	lname     string
	rname     string
	rangeSpec bool
}

type selectorSyntax struct {
	column     string
	pattern    string
	command    string
	hasPattern bool
	hasCommand bool
}

func resolveBound(idx int, open bool, openValue int, tokenCount int) int {
	if open {
		idx = openValue
	}
	if idx < 0 {
		idx = tokenCount + idx + 1
	}
	return idx
}

func (s *selector) bounds(tokenCount int) (int, int, int, bool) {
	if tokenCount == 0 {
		return 0, 0, 0, false
	}

	l := resolveBound(s.lidx, s.lopen, 1, tokenCount)
	r := resolveBound(s.ridx, s.ropen, tokenCount, tokenCount)
	if !s.rangeSpec && (l < 1 || l > tokenCount) {
		return 0, 0, 0, false
	}
	step := 1
	if l > r {
		step = -1
		if l > tokenCount {
			l = tokenCount
		}
		if r < 1 {
			r = 1
		}
		if l < 1 || r > tokenCount || l < r {
			return 0, 0, 0, false
		}
	} else {
		if l < 1 {
			l = 1
		}
		if r > tokenCount {
			r = tokenCount
		}
		if l > tokenCount || r < 1 || l > r {
			return 0, 0, 0, false
		}
	}
	return l - 1, r - 1, step, true
}

func (s *selector) selectField(token []byte) []byte {
	if s.re == nil {
		return token
	}

	match := s.re.Find(token)
	if match == nil {
		return []byte(unmatchedField)
	}
	return match
}

func parseIndex(part string) (int, error) {
	if part == "" {
		return 0, nil
	}
	if part == "-" || part == "+" {
		return 0, fmt.Errorf("invalid column index: %q", part)
	}
	return strconv.Atoi(part)
}

func parseColumnSpec(arg string) (*selector, error) {
	left, right, hasRange := strings.Cut(arg, ":")
	if !hasRange {
		if left == "-" || left == "+" {
			return nil, fmt.Errorf("invalid column index: %q", left)
		}
		idx, err := strconv.Atoi(left)
		if err != nil {
			if left == "" {
				return nil, err
			}
			return &selector{lname: left, rname: left}, nil
		}
		return &selector{lidx: idx, ridx: idx}, nil
	}

	if left == "-" || left == "+" {
		return nil, fmt.Errorf("invalid column index: %q", left)
	}
	if right == "-" || right == "+" {
		return nil, fmt.Errorf("invalid column index: %q", right)
	}

	lidx, lerr := parseIndex(left)
	ridx, rerr := parseIndex(right)
	if lerr != nil && left != "" {
		lidx = 0
	}
	if rerr != nil && right != "" {
		ridx = 0
	}
	return &selector{lidx: lidx, ridx: ridx, lname: nameOnError(left, lerr), rname: nameOnError(right, rerr), lopen: left == "", ropen: right == "", rangeSpec: true}, nil
}

func nameOnError(value string, err error) string {
	if err != nil {
		return value
	}
	return ""
}

func resolveHeaderSelectors(selectors []*selector, header [][]byte) error {
	positions := make(map[string]int, len(header))
	for i, field := range header {
		name := string(field)
		if _, exists := positions[name]; exists {
			return fmt.Errorf("duplicate header %q", name)
		}
		positions[name] = i + 1
	}
	for _, s := range selectors {
		if s.lname != "" {
			idx, ok := positions[s.lname]
			if !ok {
				return fmt.Errorf("unknown header %q", s.lname)
			}
			s.lidx = idx
		}
		if s.rname != "" {
			idx, ok := positions[s.rname]
			if !ok {
				return fmt.Errorf("unknown header %q", s.rname)
			}
			s.ridx = idx
		}
	}
	return nil
}

func validateSelectorsForOptions(selectors []*selector, opts options) error {
	if opts.Header {
		return nil
	}
	for _, s := range selectors {
		if s.lname != "" || s.rname != "" {
			return fmt.Errorf("named column selectors require --header")
		}
	}
	return nil
}

func parseSelectors(args []string) ([]*selector, error) {
	selectors := make([]*selector, 0, len(args))

	for _, arg := range args {
		syntax, err := parseSelectorSyntax(arg)
		if err != nil {
			return nil, err
		}
		columnSpec := strings.TrimSpace(syntax.column)
		pattern := strings.TrimSpace(syntax.pattern)
		command := strings.TrimSpace(syntax.command)

		parsed, err := parseColumnSpec(columnSpec)
		if err != nil {
			return nil, err
		}
		if syntax.hasPattern {
			if pattern == "" {
				return nil, fmt.Errorf("missing regexp in selector: %s", arg)
			}

			re, err := regexp.Compile(pattern)
			if err != nil {
				return nil, fmt.Errorf("invalid regexp in selector %q: %w", arg, err)
			}
			parsed.re = re
		}
		if syntax.hasCommand {
			if command == "" {
				return nil, fmt.Errorf("missing command in selector: %s", arg)
			}
			parsed.cmd = command
		}

		selectors = append(selectors, parsed)
	}
	return selectors, nil
}

func parseSelectorSyntax(arg string) (selectorSyntax, error) {
	at := strings.IndexByte(arg, '@')
	pipe := strings.IndexByte(arg, '|')
	if at < 0 || (pipe >= 0 && pipe < at) {
		column, command, hasCommand := strings.Cut(arg, "|")
		return selectorSyntax{column: column, command: command, hasCommand: hasCommand}, nil
	}
	column := arg[:at]
	extraction := arg[at+1:]

	if strings.HasPrefix(strings.TrimSpace(extraction), "/") {
		leadingSpace := len(extraction) - len(strings.TrimLeft(extraction, " \t"))
		delimited := extraction[leadingSpace:]
		closing := closingSlash(delimited)
		if closing < 0 {
			return selectorSyntax{}, fmt.Errorf("unterminated regexp in selector: %s", arg)
		}
		pattern := unescapeSlashDelimiter(delimited[1:closing])
		remainder := strings.TrimSpace(delimited[closing+1:])
		if remainder == "" {
			return selectorSyntax{column: column, pattern: pattern, hasPattern: true}, nil
		}
		if !strings.HasPrefix(remainder, "|") {
			return selectorSyntax{}, fmt.Errorf("unexpected text after regexp in selector: %s", arg)
		}
		return selectorSyntax{column: column, pattern: pattern, command: remainder[1:], hasPattern: true, hasCommand: true}, nil
	}

	pattern, command, hasCommand := strings.Cut(extraction, "|")
	return selectorSyntax{column: column, pattern: pattern, command: command, hasPattern: true, hasCommand: hasCommand}, nil
}

func closingSlash(value string) int {
	escaped := false
	for i := 1; i < len(value); i++ {
		if value[i] == '/' && !escaped {
			return i
		}
		if value[i] == '\\' {
			escaped = !escaped
		} else {
			escaped = false
		}
	}
	return -1
}

func unescapeSlashDelimiter(value string) string {
	var result strings.Builder
	result.Grow(len(value))
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' && i+1 < len(value) {
			if value[i+1] == '/' {
				result.WriteByte('/')
				i++
				continue
			}
			result.WriteByte(value[i])
			i++
			result.WriteByte(value[i])
			continue
		}
		result.WriteByte(value[i])
	}
	return result.String()
}
