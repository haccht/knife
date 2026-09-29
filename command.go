package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
)

func prepareCommandSpecs(selectors []*selector, bufSize int) ([]commandSelector, []*commandRunner, error) {
	commandSelectors := make([]commandSelector, 0, len(selectors))
	runners := make([]*commandRunner, 0)
	byCommand := make(map[string]*commandRunner)

	for _, s := range selectors {
		cs := commandSelector{selector: s}
		if s.cmd != "" {
			runner := byCommand[s.cmd]
			if runner == nil {
				var err error
				runner, err = newCommandRunner(s.cmd, bufSize)
				if err != nil {
					for _, started := range runners {
						close(started.input)
						_ = <-started.done
					}
					return nil, nil, err
				}
				byCommand[s.cmd] = runner
				runners = append(runners, runner)
			}
			cs.runner = runner
		}
		commandSelectors = append(commandSelectors, cs)
	}

	return commandSelectors, runners, nil
}

type commandRunner struct {
	command string
	input   chan []byte
	output  *queue[[]byte]
	done    chan error
	exited  chan struct{}
}

func newCommandRunner(command string, bufSize int) (*commandRunner, error) {
	cmd := exec.Command("sh", "-c", command)
	cmd.Stderr = os.Stderr

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	runner := &commandRunner{
		command: command,
		input:   make(chan []byte, 1024),
		output:  newQueue[[]byte](1024),
		done:    make(chan error, 1),
		exited:  make(chan struct{}),
	}

	writeErr := make(chan error, 1)
	go func() {
		defer close(runner.exited)
		bw := bufio.NewWriterSize(stdin, bufSize)
		for input := range runner.input {
			if _, err := bw.Write(input); err != nil {
				_ = stdin.Close()
				writeErr <- err
				return
			}
			if err := bw.WriteByte('\n'); err != nil {
				_ = stdin.Close()
				writeErr <- err
				return
			}
		}
		if err := bw.Flush(); err != nil {
			_ = stdin.Close()
			writeErr <- err
			return
		}
		writeErr <- stdin.Close()
	}()

	readErr := make(chan error, 1)
	go func() {
		br := bufio.NewReader(stdout)
		for {
			line, err := br.ReadBytes('\n')
			if len(line) > 0 {
				line = bytes.TrimSuffix(line, []byte{'\n'})
				line = bytes.TrimSuffix(line, []byte{'\r'})
				runner.output.push(line)
			}
			if err == io.EOF {
				runner.output.close(nil)
				readErr <- nil
				return
			}
			if err != nil {
				readErr <- err
				runner.output.close(err)
				return
			}
		}
	}()

	go func() {
		var err error
		if writeErr := <-writeErr; writeErr != nil {
			err = writeErr
		}
		if waitErr := cmd.Wait(); waitErr != nil && err == nil {
			err = fmt.Errorf("command %q failed: %w", command, waitErr)
		}
		if readErr := <-readErr; readErr != nil && err == nil {
			err = readErr
		}
		runner.done <- err
	}()

	return runner, nil
}

func waitCommandRunners(runners []*commandRunner) error {
	for _, runner := range runners {
		if err := <-runner.done; err != nil {
			return err
		}
	}
	return nil
}

type queue[T any] struct {
	mu     sync.Mutex
	cond   *sync.Cond
	values []T
	head   int
	closed bool
	err    error
}

func newQueue[T any](capacity int) *queue[T] {
	q := &queue[T]{values: make([]T, 0, capacity)}
	q.cond = sync.NewCond(&q.mu)
	return q
}

func (q *queue[T]) push(v T) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	q.values = append(q.values, v)
	q.cond.Signal()
}

func (q *queue[T]) close(err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	q.closed = true
	q.err = err
	q.cond.Broadcast()
}

func (q *queue[T]) pop() (T, bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for q.head >= len(q.values) && !q.closed {
		q.cond.Wait()
	}
	if q.head >= len(q.values) {
		var zero T
		return zero, false, q.err
	}
	v := q.values[q.head]
	var zero T
	q.values[q.head] = zero
	q.head++
	if q.head > 1024 && q.head*2 >= len(q.values) {
		q.values = append([]T(nil), q.values[q.head:]...)
		q.head = 0
	}
	return v, true, nil
}
