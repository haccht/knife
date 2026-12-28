package main

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

type opType int

const (
	opPushConst opType = iota
	opPushCol
	opAdd
	opSub
	opMul
	opDiv
	opNeg
)

type instruction struct {
	op     opType
	val    float64
	colIdx int // 1-based, positive or negative
}

type expression struct {
	raw          string
	instructions []instruction
	stackSize    int
}

func parseExpression(input string) (*expression, error) {
	tokens, err := tokenizeExpr(input)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, fmt.Errorf("empty expression")
	}
	instructions, err := parseToRPN(tokens)
	if err != nil {
		return nil, err
	}

	// Validate instruction stream has valid operand counts
	depth, maxDepth := 0, 0
	for _, inst := range instructions {
		switch inst.op {
		case opPushConst, opPushCol:
			depth++
			maxDepth = max(maxDepth, depth)
		case opNeg:
			if depth < 1 {
				return nil, fmt.Errorf("invalid expression %q: missing operand for unary minus", input)
			}
		case opAdd, opSub, opMul, opDiv:
			if depth < 2 {
				return nil, fmt.Errorf("invalid expression %q: insufficient operands for operator", input)
			}
			depth--
		}
	}
	if depth != 1 {
		return nil, fmt.Errorf("invalid expression %q: invalid syntax", input)
	}

	return &expression{
		raw:          input,
		instructions: instructions,
		stackSize:    maxDepth,
	}, nil
}

func (e *expression) evaluate(tokens [][]byte, stack []float64) float64 {
	sp := 0
	numTokens := len(tokens)

	for _, inst := range e.instructions {
		switch inst.op {
		case opPushConst:
			stack[sp] = inst.val
			sp++
		case opPushCol:
			col := inst.colIdx
			if col < 0 {
				col = numTokens + col + 1
			}
			val := 0.0
			if col >= 1 && col <= numTokens {
				token := tokens[col-1]
				if parsed, err := strconv.ParseFloat(string(token), 64); err == nil {
					val = parsed
				}
			}
			stack[sp] = val
			sp++
		case opAdd:
			sp--
			stack[sp-1] += stack[sp]
		case opSub:
			sp--
			stack[sp-1] -= stack[sp]
		case opMul:
			sp--
			stack[sp-1] *= stack[sp]
		case opDiv:
			sp--
			stack[sp-1] /= stack[sp]
		case opNeg:
			stack[sp-1] = -stack[sp-1]
		}
	}

	if sp > 0 {
		return stack[0]
	}
	return 0
}

// Tokenizer for expressions
type exprTokenType int

const (
	tokNumber exprTokenType = iota
	tokCol
	tokOp
	tokLParen
	tokRParen
)

type exprToken struct {
	typ    exprTokenType
	val    float64
	str    string
	colIdx int
}

func tokenizeExpr(s string) ([]exprToken, error) {
	var tokens []exprToken
	i := 0
	n := len(s)

	for i < n {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}

		if c == '(' {
			tokens = append(tokens, exprToken{typ: tokLParen, str: "("})
			i++
			continue
		}
		if c == ')' {
			tokens = append(tokens, exprToken{typ: tokRParen, str: ")"})
			i++
			continue
		}

		if c == '+' || c == '*' || c == '/' {
			tokens = append(tokens, exprToken{typ: tokOp, str: string(c)})
			i++
			continue
		}

		if c == '-' {
			// Unary minus if it's at the start or follows a binary/unary operator or '('
			isUnary := len(tokens) == 0 || tokens[len(tokens)-1].typ == tokOp || tokens[len(tokens)-1].typ == tokLParen
			if isUnary {
				tokens = append(tokens, exprToken{typ: tokOp, str: "u-"})
			} else {
				tokens = append(tokens, exprToken{typ: tokOp, str: "-"})
			}
			i++
			continue
		}

		// Column reference starting with '$'
		if c == '$' {
			i++
			if i >= n {
				return nil, fmt.Errorf("unexpected end of expression after '$'")
			}
			if s[i] == '{' {
				closing := strings.IndexByte(s[i+1:], '}')
				if closing < 0 {
					return nil, fmt.Errorf("unclosed '${' in expression")
				}
				content := strings.TrimSpace(s[i+1 : i+1+closing])
				i = i + 1 + closing + 1
				idx, err := strconv.Atoi(content)
				if err != nil || idx == 0 {
					return nil, fmt.Errorf("invalid column index '${%s}' in expression", content)
				}
				tokens = append(tokens, exprToken{typ: tokCol, colIdx: idx})
				continue
			}

			// Column index like $1 or $-1
			start := i
			if s[i] == '-' || s[i] == '+' {
				i++
			}
			if i < n && unicode.IsDigit(rune(s[i])) {
				for i < n && unicode.IsDigit(rune(s[i])) {
					i++
				}
				idx, err := strconv.Atoi(s[start:i])
				if err != nil || idx == 0 {
					return nil, fmt.Errorf("invalid column index '$%s'", s[start:i])
				}
				tokens = append(tokens, exprToken{typ: tokCol, colIdx: idx})
				continue
			}

			return nil, fmt.Errorf("invalid column reference after '$' at position %d", start)
		}

		// Number constant
		if unicode.IsDigit(rune(c)) || c == '.' {
			start := i
			hasDot := c == '.'
			i++
			for i < n {
				if s[i] == '.' {
					if hasDot {
						return nil, fmt.Errorf("invalid number at %q", s[start:i+1])
					}
					hasDot = true
					i++
				} else if unicode.IsDigit(rune(s[i])) {
					i++
				} else {
					break
				}
			}
			numStr := s[start:i]
			val, err := strconv.ParseFloat(numStr, 64)
			if err != nil {
				return nil, fmt.Errorf("invalid number %q: %w", numStr, err)
			}
			tokens = append(tokens, exprToken{typ: tokNumber, val: val, str: numStr})
			continue
		}

		return nil, fmt.Errorf("unexpected character %q in expression", string(c))
	}

	return tokens, nil
}

func opPrecedence(op string) int {
	switch op {
	case "u-":
		return 3
	case "*", "/":
		return 2
	case "+", "-":
		return 1
	default:
		return 0
	}
}

func isRightAssociative(op string) bool {
	return op == "u-"
}

// Shunting-Yard algorithm to produce RPN instructions
func parseToRPN(tokens []exprToken) ([]instruction, error) {
	var output []instruction
	var opStack []exprToken

	// RPN validation alone cannot detect misplaced operands or empty groups.
	expectOperand := true
	for _, tok := range tokens {
		startsOperand := tok.typ == tokNumber || tok.typ == tokCol || tok.typ == tokLParen || tok.str == "u-"
		if expectOperand != startsOperand {
			if expectOperand {
				return nil, fmt.Errorf("expected operand before %q", tok.str)
			}
			return nil, fmt.Errorf("expected operator before %q", tok.str)
		}
		expectOperand = tok.typ == tokOp || tok.typ == tokLParen

		switch tok.typ {
		case tokNumber:
			output = append(output, instruction{op: opPushConst, val: tok.val})
		case tokCol:
			output = append(output, instruction{op: opPushCol, colIdx: tok.colIdx})
		case tokOp:
			p1 := opPrecedence(tok.str)
			for len(opStack) > 0 && opStack[len(opStack)-1].typ == tokOp {
				top := opStack[len(opStack)-1].str
				p2 := opPrecedence(top)
				if (isRightAssociative(tok.str) && p1 < p2) || (!isRightAssociative(tok.str) && p1 <= p2) {
					inst, err := opToInstruction(top)
					if err != nil {
						return nil, err
					}
					output = append(output, inst)
					opStack = opStack[:len(opStack)-1]
				} else {
					break
				}
			}
			opStack = append(opStack, tok)
		case tokLParen:
			opStack = append(opStack, tok)
		case tokRParen:
			foundLParen := false
			for len(opStack) > 0 {
				top := opStack[len(opStack)-1]
				opStack = opStack[:len(opStack)-1]
				if top.typ == tokLParen {
					foundLParen = true
					break
				}
				inst, err := opToInstruction(top.str)
				if err != nil {
					return nil, err
				}
				output = append(output, inst)
			}
			if !foundLParen {
				return nil, fmt.Errorf("mismatched parentheses: extra ')'")
			}
		}
	}

	if expectOperand {
		return nil, fmt.Errorf("expected operand at end of expression")
	}
	for len(opStack) > 0 {
		top := opStack[len(opStack)-1]
		opStack = opStack[:len(opStack)-1]
		if top.typ == tokLParen {
			return nil, fmt.Errorf("mismatched parentheses: unclosed '('")
		}
		inst, err := opToInstruction(top.str)
		if err != nil {
			return nil, err
		}
		output = append(output, inst)
	}

	return output, nil
}

func opToInstruction(op string) (instruction, error) {
	switch op {
	case "+":
		return instruction{op: opAdd}, nil
	case "-":
		return instruction{op: opSub}, nil
	case "*":
		return instruction{op: opMul}, nil
	case "/":
		return instruction{op: opDiv}, nil
	case "u-":
		return instruction{op: opNeg}, nil
	default:
		return instruction{}, fmt.Errorf("unknown operator %q", op)
	}
}
