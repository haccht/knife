package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"
)

type tokenizer struct {
	br           *bufio.Reader
	maxLineBytes int
	tokens       [][]byte
	separators   [256]bool
	explicit     bool
	hasSingleSep bool
	singleSep    byte
	maxCols      int
}

func newTokenizer(r io.Reader, seps []string, bufSize int) (*tokenizer, error) {
	explicit := len(seps) > 0
	if !explicit {
		seps = []string{defaultSeparators}
	}

	var sepSet [256]bool
	for _, sep := range seps {
		if explicit && len(sep) != 1 {
			return nil, fmt.Errorf("field separator must be a single byte: %q", sep)
		}
		for i := 0; i < len(sep); i++ {
			sepSet[sep[i]] = true
		}
	}

	hasSingleSep := explicit && len(seps) == 1 && len(seps[0]) == 1
	var singleSep byte
	if hasSingleSep {
		singleSep = seps[0][0]
	}

	return &tokenizer{
		// Leave room for CRLF even when the content fills the entire limit.
		br:           bufio.NewReaderSize(r, bufSize+2),
		maxLineBytes: bufSize,
		tokens:       make([][]byte, 0, 1024),
		separators:   sepSet,
		explicit:     explicit,
		hasSingleSep: hasSingleSep,
		singleSep:    singleSep,
	}, nil
}

func (t *tokenizer) split() ([][]byte, error) {
	line, err := t.br.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		return nil, fmt.Errorf("input line exceeds buffer size")
	}
	if err != nil && err != io.EOF {
		return nil, err
	}
	if err == io.EOF && len(line) == 0 {
		return nil, io.EOF
	}

	trimmedLine := line
	if err == nil {
		// ReadSlice found LF. A lone CR at EOF counts as input.
		trimmedLine = bytes.TrimSuffix(line[:len(line)-1], []byte{'\r'})
	}
	// bufio may allocate a larger buffer than requested for small limits.
	if len(trimmedLine) > t.maxLineBytes {
		return nil, fmt.Errorf("input line exceeds buffer size")
	}

	t.tokens = t.tokens[:0]

	if t.hasSingleSep {
		start := 0
		sep := t.singleSep
		for {
			if t.maxCols > 0 && len(t.tokens) >= t.maxCols {
				return t.tokens, err
			}
			idx := bytes.IndexByte(trimmedLine[start:], sep)
			if idx < 0 {
				t.tokens = append(t.tokens, trimmedLine[start:])
				return t.tokens, err
			}
			t.tokens = append(t.tokens, trimmedLine[start:start+idx])
			start += idx + 1
		}
	}

	if t.explicit {
		start := 0
		for i, c := range trimmedLine {
			if t.separators[c] {
				t.tokens = append(t.tokens, trimmedLine[start:i])
				start = i + 1
				if t.maxCols > 0 && len(t.tokens) >= t.maxCols {
					return t.tokens, err
				}
			}
		}
		t.tokens = append(t.tokens, trimmedLine[start:])
		return t.tokens, err
	}

	start := -1
	for i, c := range trimmedLine {
		if t.separators[c] {
			if start != -1 {
				t.tokens = append(t.tokens, trimmedLine[start:i])
				start = -1
				if t.maxCols > 0 && len(t.tokens) >= t.maxCols {
					return t.tokens, err
				}
			}
		} else {
			if start == -1 {
				start = i
			}
		}
	}
	if start != -1 {
		t.tokens = append(t.tokens, trimmedLine[start:])
	}

	return t.tokens, err
}

func computeMaxColumns(selectors []*selector) int {
	maxCol := 0
	for _, s := range selectors {
		if s.expr != nil {
			for _, inst := range s.expr.instructions {
				if inst.op == opPushCol {
					if inst.colIdx <= 0 {
						return 0
					}
					if inst.colIdx > maxCol {
						maxCol = inst.colIdx
					}
				}
			}
			continue
		}
		if s.ropen || s.lidx <= 0 || s.ridx <= 0 {
			return 0
		}
		if s.lidx > maxCol {
			maxCol = s.lidx
		}
		if s.ridx > maxCol {
			maxCol = s.ridx
		}
	}
	return maxCol
}

func canUseFastPath(selectors []*selector, opts options) (bool, []int) {
	var indices []int
	for _, s := range selectors {
		if s.re != nil || s.cmd != "" || s.expr != nil {
			return false, nil
		}
		if s.rangeSpec {
			if s.lopen || s.ropen || s.lidx <= 0 || s.ridx <= 0 {
				return false, nil
			}
			step := 1
			if s.lidx > s.ridx {
				step = -1
			}
			for i := s.lidx; ; i += step {
				indices = append(indices, i-1)
				if i == s.ridx {
					break
				}
			}
		} else {
			if s.lidx <= 0 {
				return false, nil
			}
			indices = append(indices, s.lidx-1)
		}
	}
	return true, indices
}

// Expressions run sequentially in each stream, so one stack serves every
// selector and row without sharing mutable state between streams.
func newExpressionStack(selectors []*selector) []float64 {
	size := 0
	for _, s := range selectors {
		if s.expr != nil {
			size = max(size, s.expr.stackSize)
		}
	}
	return make([]float64, size)
}

func process(r io.Reader, out io.Writer, opts options, selectors []*selector) error {
	if len(selectors) == 0 {
		return fmt.Errorf("at least one column selector is required")
	}
	if hasCommandSelector(selectors) {
		return processWithCommands(r, out, opts, selectors)
	}

	bufSize := normalizeOptions(opts)
	delimiter := outputDelimiter(opts)
	w := bufio.NewWriterSize(out, bufSize)
	t, err := newTokenizer(r, opts.Separators, bufSize)
	if err != nil {
		return err
	}
	t.maxCols = computeMaxColumns(selectors)

	if fastOk, indices := canUseFastPath(selectors, opts); fastOk {
		for {
			tokens, err := t.split()
			if err == io.EOF && tokens == nil {
				break
			}
			if err != nil && err != io.EOF {
				return fmt.Errorf("unable to read: %s", err)
			}
			first := true
			for _, idx := range indices {
				if idx < len(tokens) {
					if first {
						first = false
					} else {
						if _, writeErr := w.WriteString(delimiter); writeErr != nil {
							return writeErr
						}
					}
					if _, writeErr := w.Write(tokens[idx]); writeErr != nil {
						return writeErr
					}
				}
			}
			if writeErr := w.WriteByte('\n'); writeErr != nil {
				return writeErr
			}
			if err == io.EOF {
				break
			}
		}
		return w.Flush()
	}

	stack := newExpressionStack(selectors)
	var numBuf [64]byte
	for {
		tokens, err := t.split()
		if err == io.EOF && tokens == nil {
			break
		}
		if err != nil && err != io.EOF {
			return fmt.Errorf("unable to read: %s", err)
		}

		first := true
		for _, s := range selectors {
			if s.expr != nil {
				if first {
					first = false
				} else {
					if _, writeErr := w.WriteString(delimiter); writeErr != nil {
						return writeErr
					}
				}
				val := s.expr.evaluate(tokens, stack)
				field := strconv.AppendFloat(numBuf[:0], val, 'f', -1, 64)
				if _, writeErr := w.Write(s.selectField(field)); writeErr != nil {
					return writeErr
				}
				continue
			}

			l, r, step, ok := s.bounds(len(tokens))
			if !ok {
				continue
			}
			for i := l; ; i += step {
				if first {
					first = false
				} else {
					if _, writeErr := w.WriteString(delimiter); writeErr != nil {
						return writeErr
					}
				}
				if _, writeErr := w.Write(s.selectField(tokens[i])); writeErr != nil {
					return writeErr
				}
				if i == r {
					break
				}
			}
		}
		if writeErr := w.WriteByte('\n'); writeErr != nil {
			return writeErr
		}
		if err == io.EOF {
			break
		}
	}

	return w.Flush()
}

type outputField struct {
	value  []byte
	runner *commandRunner
}

type commandSelector struct {
	selector *selector
	runner   *commandRunner
}

func processWithCommands(r io.Reader, out io.Writer, opts options, selectors []*selector) error {
	bufSize := normalizeOptions(opts)
	delimiter := outputDelimiter(opts)
	t, err := newTokenizer(r, opts.Separators, bufSize)
	if err != nil {
		return err
	}
	t.maxCols = computeMaxColumns(selectors)

	commandSelectors, runners, err := prepareCommandSpecs(selectors, bufSize)
	if err != nil {
		return err
	}

	rows := newQueue[[]outputField](1024)
	producerDone := make(chan struct{})
	cancelProducer := make(chan struct{})
	var cancelOnce sync.Once
	cancel := func() {
		cancelOnce.Do(func() {
			close(cancelProducer)
		})
	}

	go func() {
		defer close(producerDone)
		defer func() {
			for _, runner := range runners {
				close(runner.input)
			}
		}()
		stack := newExpressionStack(selectors)
		var numBuf [64]byte
		for {
			tokens, err := t.split()
			if err == io.EOF && tokens == nil {
				break
			}
			if err != nil && err != io.EOF {
				rows.close(fmt.Errorf("unable to read: %s", err))
				return
			}

			row := make([]outputField, 0, len(selectors))
			for _, cs := range commandSelectors {
				if cs.selector.expr != nil {
					val := cs.selector.expr.evaluate(tokens, stack)
					rawVal := strconv.AppendFloat(numBuf[:0], val, 'f', -1, 64)
					field := bytes.Clone(cs.selector.selectField(rawVal))
					outField := outputField{value: field}
					if cs.runner != nil {
						select {
						case cs.runner.input <- field:
						case <-cs.runner.exited:
							rows.close(fmt.Errorf("command %q terminated before consuming all selected fields", cs.runner.command))
							return
						case <-cancelProducer:
							return
						}
						outField.runner = cs.runner
					}
					row = append(row, outField)
					continue
				}

				l, r, step, ok := cs.selector.bounds(len(tokens))
				if !ok {
					continue
				}
				for i := l; ; i += step {
					field := bytes.Clone(cs.selector.selectField(tokens[i]))
					outField := outputField{value: field}
					if cs.runner != nil {
						select {
						case cs.runner.input <- field:
						case <-cs.runner.exited:
							rows.close(fmt.Errorf("command %q terminated before consuming all selected fields", cs.runner.command))
							return
						case <-cancelProducer:
							return
						}
						outField.runner = cs.runner
					}
					row = append(row, outField)
					if i == r {
						break
					}
				}
			}
			rows.push(row)
			if err == io.EOF {
				break
			}
		}
		rows.close(nil)
	}()

	w := bufio.NewWriterSize(out, bufSize)
	finish := func() error {
		cancel()
		<-producerDone
		return waitCommandRunners(runners)
	}
	for {
		row, ok, err := rows.pop()
		if err != nil {
			_ = finish()
			return err
		}
		if !ok {
			break
		}

		for i, field := range row {
			if i > 0 {
				if _, err := w.WriteString(delimiter); err != nil {
					_ = finish()
					return err
				}
			}
			value := field.value
			if field.runner != nil {
				result, ok, err := field.runner.output.pop()
				if err != nil {
					_ = finish()
					return err
				}
				if !ok {
					_ = finish()
					return fmt.Errorf("command %q returned fewer lines than selected fields", field.runner.command)
				}
				value = result
			}
			if _, err := w.Write(value); err != nil {
				_ = finish()
				return err
			}
		}
		if err := w.WriteByte('\n'); err != nil {
			_ = finish()
			return err
		}
	}
	if err := w.Flush(); err != nil {
		_ = finish()
		return err
	}

	if err := finish(); err != nil {
		return err
	}
	for _, runner := range runners {
		extra, ok, err := runner.output.pop()
		if err != nil {
			return err
		}
		if ok {
			return fmt.Errorf("command %q returned extra output line: %q", runner.command, extra)
		}
	}

	return nil
}
