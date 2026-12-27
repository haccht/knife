package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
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

func TestInvalidIndexSyntax(t *testing.T) {
	invalidCases := []string{"-", "+", "-:", ":-", "1:-", "-:2"}
	for _, c := range invalidCases {
		_, err := parseSelectors([]string{c})
		if err == nil {
			t.Fatalf("expected error for invalid index %q, got nil", c)
		}
		if !strings.Contains(err.Error(), "invalid column index") {
			t.Fatalf("expected 'invalid column index' in error message for %q, got %v", c, err)
		}
	}
}

func TestSplitSelectorAndFileArgs(t *testing.T) {
	// With existing file
	sArgs, fArgs, err := splitSelectorAndFileArgs([]string{"1", "2", "main.go"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(sArgs) != 2 || sArgs[0] != "1" || sArgs[1] != "2" {
		t.Fatalf("unexpected selector args: %v", sArgs)
	}
	if len(fArgs) != 1 || fArgs[0] != "main.go" {
		t.Fatalf("unexpected file args: %v", fArgs)
	}

	// With explicit -- separator
	sArgs, fArgs, err = splitSelectorAndFileArgs([]string{"1", "2", "--", "main.go"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(sArgs) != 2 || len(fArgs) != 1 {
		t.Fatalf("unexpected args: s=%v f=%v", sArgs, fArgs)
	}

	// With stdin '-'
	sArgs, fArgs, err = splitSelectorAndFileArgs([]string{"1", "2", "-"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(sArgs) != 2 || len(fArgs) != 1 || fArgs[0] != "-" {
		t.Fatalf("unexpected args: s=%v f=%v", sArgs, fArgs)
	}

	// With non-existent path
	_, _, err = splitSelectorAndFileArgs([]string{"1", "2", "./non_existent_file.txt"})
	if err == nil {
		t.Fatal("expected error for non existent file path, got nil")
	}
}

func TestSplitSelectorAndFileArgsAbsolutePaths(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.txt")
	second := filepath.ToSlash(filepath.Join(dir, "user@host.txt"))
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("a b\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	for _, selector := range []string{"1:2", "10/2", "$2/$1", "1@/[a-z]+/"} {
		selectors, files, err := splitSelectorAndFileArgs([]string{selector, first, second})
		if err != nil {
			t.Fatalf("%s: %v", selector, err)
		}
		if len(selectors) != 1 || selectors[0] != selector {
			t.Fatalf("%s: unexpected selectors: %v", selector, selectors)
		}
		if len(files) != 2 || files[0] != first || files[1] != second {
			t.Fatalf("%s: unexpected files: %v", selector, files)
		}
	}
}

func TestProcessFiles(t *testing.T) {
	tmpDir := t.TempDir()
	file1 := tmpDir + "/f1.txt"
	file2 := tmpDir + "/f2.txt"

	if err := os.WriteFile(file1, []byte("a 10\nb 20\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file2, []byte("c 30\nd 40\n"), 0644); err != nil {
		t.Fatal(err)
	}

	selectors, err := parseSelectors([]string{"2", "1"})
	if err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	err = processFiles([]string{file1, file2}, &out, options{}, selectors)
	if err != nil {
		t.Fatalf("processFiles failed: %v", err)
	}

	expected := "10 a\n20 b\n30 c\n40 d\n"
	if out.String() != expected {
		t.Fatalf("expected %q, got %q", expected, out.String())
	}
}

func TestProcessDollarPrefixSelectors(t *testing.T) {
	out, err := execute(t, "a b c d e\n", options{}, "$1", "$3", "$-1")
	if err != nil || out != "a c e\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}

	out, err = execute(t, "a b c d e\n", options{}, "$1:$3", "$-2:$-1")
	if err != nil || out != "a b c d e\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestProcessSelectorDisambiguation(t *testing.T) {
	// Tests the specific cases: 3, 3:5, $3, $3:$5, $3+$4+$5, $3+$4+$5/3
	input := "10 20 30 40 50 60\n"

	// 3 -> 3rd col (30)
	out, err := execute(t, input, options{}, "3")
	if err != nil || out != "30\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}

	// 3:5 -> 3rd to 5th col (30 40 50)
	out, err = execute(t, input, options{}, "3:5")
	if err != nil || out != "30 40 50\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}

	// $3 -> 3rd col (30)
	out, err = execute(t, input, options{}, "$3")
	if err != nil || out != "30\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}

	// $3:$5 -> 3rd to 5th col (30 40 50)
	out, err = execute(t, input, options{}, "$3:$5")
	if err != nil || out != "30 40 50\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}

	// $3+$4+$5 -> 30 + 40 + 50 = 120
	out, err = execute(t, input, options{}, "$3+$4+$5")
	if err != nil || out != "120\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}

	// $3+$4+$5/3 -> 30 + 40 + (50 / 3) = 86.66666666666667
	out, err = execute(t, input, options{}, "$3+$4+$5/3")
	if err != nil || !strings.HasPrefix(out, "86.6666") {
		t.Fatalf("out=%q err=%v", out, err)
	}

	// ($3+$4+$5)/3 -> (30 + 40 + 50) / 3 = 40
	out, err = execute(t, input, options{}, "($3+$4+$5)/3")
	if err != nil || out != "40\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}

	// -1 -> last column (60)
	out, err = execute(t, input, options{}, "-1")
	if err != nil || out != "60\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}

	// $-1 -> last column (60)
	out, err = execute(t, input, options{}, "$-1")
	if err != nil || out != "60\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}

	// -1+2 -> arithmetic expression evaluating to 1
	out, err = execute(t, input, options{}, "-1+2")
	if err != nil || out != "1\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestProcessArithmeticExpressions(t *testing.T) {
	input := "a b c 10 20 30\n"

	// Basic sum without =
	out, err := execute(t, input, options{}, "1", "2", "3", "$4+$5+$6")
	if err != nil || out != "a b c 60\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}

	// Range with average expression
	out, err = execute(t, input, options{}, "$1:$3", "($4+$5+$6)/3")
	if err != nil || out != "a b c 20\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}

	// Operator precedence: 4+5+6/3 = 11, (4+5+6)/3 = 5
	out, err = execute(t, input, options{}, "4+5+6/3", "(4+5+6)/3")
	if err != nil || out != "11 5\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}

	// Col plus constant, negative index col, unary minus
	input2 := "5 10 15\n"
	out, err = execute(t, input2, options{}, "$1+10", "($1+$-1)*2", "-$1+10")
	if err != nil || out != "15 40 5\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestProcessArithmeticRejectsUnsupportedOperators(t *testing.T) {
	// % and ^ are not supported
	if _, err := parseSelectors([]string{"1%2"}); err == nil {
		t.Fatal("expected % to be rejected")
	}
	if _, err := parseSelectors([]string{"2^3"}); err == nil {
		t.Fatal("expected ^ to be rejected")
	}
}

func TestProcessArithmeticNonNumericFallback(t *testing.T) {
	input := "abc 10\n"
	out, err := execute(t, input, options{}, "$1+$2")
	if err != nil || out != "10\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestProcessArithmeticWithCommand(t *testing.T) {
	input := "10 20\n"
	out, err := execute(t, input, options{}, "$1+$2|tr 0-9 a-j")
	if err != nil || out != "da\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

