package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

func execute(t *testing.T, input string, opts options, args ...string) (string, error) {
	t.Helper()

	selectors, err := parseSelectors(args)
	if err != nil {
		return "", err
	}

	var out bytes.Buffer
	err = process(strings.NewReader(input), &out, opts, selectors)
	return out.String(), err
}

func TestProcessFinalLineWithoutNewline(t *testing.T) {
	out, err := execute(t, "a b", options{}, "2")
	if err != nil || out != "b\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestProcessExplicitSeparatorRemovesCRLF(t *testing.T) {
	out, err := execute(t, "a,b\r\n", options{Separators: []string{","}}, "2")
	if err != nil || out != "b\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestProcessOmitsOutOfRangeFields(t *testing.T) {
	out, err := execute(t, "a b c\n", options{}, "0", "99", "-99", "2")
	if err != nil || out != "b\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestProcessClipsRangesToExistingFields(t *testing.T) {
	out, err := execute(t, "a b c\n", options{}, "2:99", "-99:1", "99:99")
	if err != nil || out != "b c a\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestProcessRejectsLineLargerThanBuffer(t *testing.T) {
	_, err := execute(t, strings.Repeat("a", 32)+"\n", options{BufferSize: 16}, "1")
	if err == nil || !strings.Contains(err.Error(), "exceeds buffer size") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestProcessRejectsNoSelectors(t *testing.T) {
	var out bytes.Buffer
	err := process(strings.NewReader("a b\n"), &out, options{}, nil)
	if err == nil || !strings.Contains(err.Error(), "at least one") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestProcessHeaderNames(t *testing.T) {
	out, err := execute(t, "user pid status\nalice 10 ok\n", options{Header: true}, "status", "user")
	if err != nil || out != "status user\nok alice\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestProcessHeaderNameRange(t *testing.T) {
	out, err := execute(t, "user pid status\nalice 10 ok\n", options{Header: true}, "status:user")
	if err != nil || out != "status pid user\nok 10 alice\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestProcessHeaderWithCommandAndFinalLineWithoutNewline(t *testing.T) {
	out, err := execute(t, "user status\nalice ok", options{Header: true}, "user", "status|tr a-z A-Z")
	if err != nil || out != "user STATUS\nalice OK\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestProcessRejectsUnknownOrDuplicateHeader(t *testing.T) {
	if _, err := execute(t, "user pid\n", options{Header: true}, "status"); err == nil {
		t.Fatal("expected unknown header error")
	}
	if _, err := execute(t, "user user\n", options{Header: true}, "user"); err == nil {
		t.Fatal("expected duplicate header error")
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestProcessReturnsWriteError(t *testing.T) {
	selectors, _ := parseSelectors([]string{"1"})
	err := process(strings.NewReader("a\n"), failingWriter{}, options{BufferSize: 1}, selectors)
	if err == nil || !strings.Contains(err.Error(), "write failed") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestProcessCommandEarlyExitDoesNotDeadlock(t *testing.T) {
	input := strings.Repeat("a\n", 3000)
	done := make(chan error, 1)
	go func() {
		_, err := execute(t, input, options{}, "1|head -n 1")
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected command cardinality error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("process deadlocked after command exited early")
	}
}

func TestProcessPlainSelector(t *testing.T) {
	out, err := execute(t, "a b c\n", options{}, "2")
	if err != nil {
		t.Fatalf("process returned error: %v", err)
	}
	if out != "b\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestProcessOutputDelimiter(t *testing.T) {
	out, err := execute(t, "a b c\n", options{OutputDelimiter: "\t"}, "1:3")
	if err != nil {
		t.Fatalf("process returned error: %v", err)
	}
	if out != "a\tb\tc\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestProcessRegexSelectorMixed(t *testing.T) {
	out, err := execute(t, "alpha id=123 z9\nbeta id=77 none\n", options{}, "1", "2@[0-9]+", "3@[0-9]+")
	if err != nil {
		t.Fatalf("process returned error: %v", err)
	}
	if out != "alpha 123 9\nbeta 77 [UNMATCHED]\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestProcessRegexSelectorAllowsSpacesAroundOperator(t *testing.T) {
	out, err := execute(t, "id=123 alpha\nid=77 beta\n", options{}, "1 @ [0-9]+")
	if err != nil {
		t.Fatalf("process returned error: %v", err)
	}
	if out != "123\n77\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestProcessRegexSelectorRange(t *testing.T) {
	out, err := execute(t, "a1 b22 c333\n", options{}, "1:3@[0-9]+")
	if err != nil {
		t.Fatalf("process returned error: %v", err)
	}
	if out != "1 22 333\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestProcessRegexSelectorReverseRange(t *testing.T) {
	out, err := execute(t, "aa11 bb22 cc33\n", options{}, "3:1@[a-z]+")
	if err != nil {
		t.Fatalf("process returned error: %v", err)
	}
	if out != "cc bb aa\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestProcessRegexSelectorOpenNegativeRange(t *testing.T) {
	out, err := execute(t, "a1 b22 c333\n", options{}, "-2:@[0-9]+")
	if err != nil {
		t.Fatalf("process returned error: %v", err)
	}
	if out != "22 333\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestProcessRegexSelectorPrintsUnmatchedMarker(t *testing.T) {
	out, err := execute(t, "abc def\n", options{}, "1:2@[0-9]+")
	if err != nil {
		t.Fatalf("process returned error: %v", err)
	}
	if out != "[UNMATCHED] [UNMATCHED]\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestProcessRegexSelectorPreservesFieldPositionWhenUnmatched(t *testing.T) {
	out, err := execute(t, "first abc third\n", options{}, "1", "2@[0-9]+", "3")
	if err != nil {
		t.Fatalf("process returned error: %v", err)
	}
	if out != "first [UNMATCHED] third\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestProcessCommandSelector(t *testing.T) {
	out, err := execute(t, "u a b c id=123 z\nv d e f x99 y\n", options{}, "1", "4", "5|grep -oE [0-9]+", "6")
	if err != nil {
		t.Fatalf("process returned error: %v", err)
	}
	if out != "u c 123 z\nv f 99 y\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestProcessOutputDelimiterWithCommandSelector(t *testing.T) {
	out, err := execute(t, "a b\n", options{OutputDelimiter: ","}, "1", "2|tr b B")
	if err != nil {
		t.Fatalf("process returned error: %v", err)
	}
	if out != "a,B\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestProcessCommandSelectorAllowsSpacesAroundOperator(t *testing.T) {
	out, err := execute(t, "a\nb\n", options{}, "1 | sed 's/^/#/'")
	if err != nil {
		t.Fatalf("process returned error: %v", err)
	}
	if out != "#a\n#b\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestProcessCommandMayContainAtSign(t *testing.T) {
	out, err := execute(t, "a\n", options{}, "1|sed 's/$/@example/'")
	if err != nil || out != "a@example\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestProcessRegexCommandSelector(t *testing.T) {
	out, err := execute(t, "alice id=123\nbob id=77\n", options{}, "1", "2@[0-9]+|sed 's/^/#/'")
	if err != nil {
		t.Fatalf("process returned error: %v", err)
	}
	if out != "alice #123\nbob #77\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestProcessDelimitedRegexWithAlternationAndCommand(t *testing.T) {
	out, err := execute(t, "id=123\nname=alice\n", options{}, "1@/[0-9]+|[a-z]+$/|tr a-z A-Z")
	if err != nil || out != "123\nALICE\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestDelimitedRegexMatchesLegacyRegex(t *testing.T) {
	legacy, err := execute(t, "id=123\n", options{}, "1@[0-9]+")
	if err != nil {
		t.Fatal(err)
	}
	delimited, err := execute(t, "id=123\n", options{}, "1@/[0-9]+/")
	if err != nil || delimited != legacy {
		t.Fatalf("legacy=%q delimited=%q err=%v", legacy, delimited, err)
	}
}

func TestDelimitedRegexAllowsEscapedSlash(t *testing.T) {
	out, err := execute(t, "path=/a/b\n", options{}, `1@/\/a\/b/`)
	if err != nil || out != "/a/b\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestGenSpecsRejectsUnterminatedDelimitedRegex(t *testing.T) {
	if _, err := parseSelectors([]string{"1@/foo|bar"}); err == nil {
		t.Fatal("expected unterminated regexp error")
	}
}

func TestProcessCommandSelectorAllowsBufferedOutput(t *testing.T) {
	out, err := execute(t, "a 1\nb 2\nc 3\n", options{}, "1", "2|awk '{ xs[NR] = $1 } END { for (i = 1; i <= NR; i++) print xs[i] * 10 }'")
	if err != nil {
		t.Fatalf("process returned error: %v", err)
	}
	if out != "a 10\nb 20\nc 30\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestGenSpecsRejectsEmptyCommand(t *testing.T) {
	if _, err := parseSelectors([]string{"1|"}); err == nil {
		t.Fatal("expected missing command error")
	}
}

func TestProcessExplicitSeparatorKeepsEmptyFields(t *testing.T) {
	out, err := execute(t, "a,,,c\n", options{Separators: []string{","}}, "1:4")
	if err != nil {
		t.Fatalf("process returned error: %v", err)
	}
	if out != "a   c\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestProcessExplicitMultipleSeparators(t *testing.T) {
	out, err := execute(t, "a,-,c\n", options{Separators: []string{",", "-"}}, "1:5")
	if err != nil {
		t.Fatalf("process returned error: %v", err)
	}
	if out != "a   c\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestGenSpecsInvalidRegex(t *testing.T) {
	if _, err := parseSelectors([]string{"1@("}); err == nil {
		t.Fatal("expected invalid regexp error")
	}
}

func TestProcessRejectsMultiByteSeparator(t *testing.T) {
	_, err := execute(t, "a::b\n", options{Separators: []string{"::"}}, "1:2")
	if err == nil {
		t.Fatal("expected invalid separator error")
	}
}
