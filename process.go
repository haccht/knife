package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
)

type tokenizer struct {
	br         *bufio.Reader
	tokens     [][]byte
	separators [256]bool
	explicit   bool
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

	return &tokenizer{
		br:         bufio.NewReaderSize(r, bufSize),
		tokens:     make([][]byte, 0, 1024),
		separators: sepSet,
		explicit:   explicit,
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

	trimmedLine := bytes.TrimSuffix(line, []byte{'\n'})
	trimmedLine = bytes.TrimSuffix(trimmedLine, []byte{'\r'})

	t.tokens = t.tokens[:0]
	if t.explicit {
		start := 0
		for i, c := range trimmedLine {
			if t.separators[c] {
				t.tokens = append(t.tokens, trimmedLine[start:i])
				start = i + 1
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

func process(r io.Reader, out io.Writer, opts options, selectors []*selector) error {
	if len(selectors) == 0 {
		return fmt.Errorf("at least one column selector is required")
	}
	if err := validateSelectorsForOptions(selectors, opts); err != nil {
		return err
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

	headerResolved := !opts.Header
	for {
		tokens, err := t.split()
		if err == io.EOF && tokens == nil {
			break
		}
		if err != nil && err != io.EOF {
			return fmt.Errorf("unable to read: %s", err)
		}
		if !headerResolved {
			if resolveErr := resolveHeaderSelectors(selectors, tokens); resolveErr != nil {
				return resolveErr
			}
			headerResolved = true
		}

		first := true
		for _, s := range selectors {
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

	commandSelectors, runners, err := prepareCommandSpecs(selectors, bufSize)
	if err != nil {
		return err
	}

	rows := newQueue[[]outputField](1024)
	producerDone := make(chan struct{})
	go func() {
		defer close(producerDone)
		defer func() {
			for _, runner := range runners {
				close(runner.input)
			}
		}()
		headerResolved := !opts.Header
		for {
			tokens, err := t.split()
			if err == io.EOF && tokens == nil {
				break
			}
			if err != nil && err != io.EOF {
				rows.close(fmt.Errorf("unable to read: %s", err))
				return
			}
			if !headerResolved {
				if resolveErr := resolveHeaderSelectors(selectors, tokens); resolveErr != nil {
					rows.close(resolveErr)
					return
				}
				headerResolved = true
			}

			row := make([]outputField, 0, len(selectors))
			for _, cs := range commandSelectors {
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
