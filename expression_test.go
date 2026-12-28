package main

import (
	"strconv"
	"strings"
	"testing"
)

func TestInvalidExpressionOrder(t *testing.T) {
	for _, input := range []string{
		"1+()2", "1 2+", "1+2()", "1+(2*)3", "($1 $2+)", "1(2)", "(1)(2)",
		"()", "1+", "*2", "1+*2", "(-)", "(2", "2)",
	} {
		if _, err := parseExpression(input); err == nil {
			t.Errorf("accepted malformed expression %q", input)
		}
	}
}

func TestExpressionUnaryMinus(t *testing.T) {
	out, err := execute(t, "3 4\n", options{}, "1--2", "-($1+$2)", "2*-(-$2)", "$1+-2")
	if err != nil || out != "3 -7 8 1\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestDeepExpression(t *testing.T) {
	for _, depth := range []int{64, 65, 256} {
		t.Run(strconv.Itoa(depth), func(t *testing.T) {
			// Both constant and field pushes can reach the maximum depth.
			left := strings.Repeat("1+(", depth-1)
			right := strings.Repeat(")", depth-1)
			out, err := execute(t, "1\n2\n", options{}, left+"1"+right, left+"$1"+right, "$1+1")
			n := strconv.Itoa(depth)
			want := n + " " + n + " 2\n" + n + " " + strconv.Itoa(depth+1) + " 3\n"
			if err != nil || out != want {
				t.Fatalf("got %q, err %v, want %q", out, err, want)
			}
		})
	}
}
