package internal

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

// serverProcess runs the learner's program with its standard streams connected to pipes, so the tester can write
// to stdin and read stdout one line at a time while the program keeps running. tester-utils' Executable only
// hands stdout back once the program exits, which doesn't work for a long-lived server.
type serverProcess struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser

	// lines receives each line the program writes on stdout, without its newline. It's closed when stdout closes.
	lines chan stdoutLine

	mutex        sync.Mutex
	partialLine  []byte // Bytes written on stdout after the last newline.
	stdinClosed  bool
	exitCode     int
	exitedSignal chan struct{} // Closed once the program has exited and exitCode is set.
}

type stdoutLine struct {
	text string

	// endsWithNewline is false for bytes left over when stdout closed.
	endsWithNewline bool
}

func startServerProcess(path string, workingDir string, args []string, logStderrLine func(string)) (*serverProcess, error) {
	cmd := exec.Command(path, args...)
	cmd.Dir = workingDir
	cmd.Env = safeEnvironment()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}

	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	process := &serverProcess{
		cmd:          cmd,
		stdin:        stdin,
		lines:        make(chan stdoutLine, 1000),
		exitedSignal: make(chan struct{}),
	}

	readers := sync.WaitGroup{}
	readers.Add(2)

	go func() {
		defer readers.Done()
		process.readStdout(stdout)
	}()

	go func() {
		defer readers.Done()
		scanner := bufio.NewScanner(stderr)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		for scanner.Scan() {
			logStderrLine(scanner.Text())
		}
		io.Copy(io.Discard, stderr)
	}()

	go func() {
		readers.Wait()
		cmd.Wait()

		process.mutex.Lock()
		process.exitCode = exitCodeOf(cmd.ProcessState)
		process.mutex.Unlock()
		close(process.exitedSignal)
	}()

	return process, nil
}

func (p *serverProcess) readStdout(stdout io.Reader) {
	defer close(p.lines)

	buffer := make([]byte, 32*1024)
	for {
		count, err := stdout.Read(buffer)

		p.mutex.Lock()
		p.partialLine = append(p.partialLine, buffer[:count]...)
		completeLines := []stdoutLine{}
		for {
			newlineIndex := bytes.IndexByte(p.partialLine, '\n')
			if newlineIndex < 0 {
				break
			}

			completeLines = append(completeLines, stdoutLine{text: strings.TrimSuffix(string(p.partialLine[:newlineIndex]), "\r"), endsWithNewline: true})
			p.partialLine = p.partialLine[newlineIndex+1:]
		}
		p.mutex.Unlock()

		for _, line := range completeLines {
			p.lines <- line
		}

		if err != nil {
			break
		}
	}

	p.mutex.Lock()
	leftover := p.partialLine
	p.partialLine = nil
	p.mutex.Unlock()

	if len(leftover) > 0 {
		p.lines <- stdoutLine{text: string(leftover), endsWithNewline: false}
	}
}

// pendingOutput returns what the program has written on stdout since its last newline.
func (p *serverProcess) pendingOutput() string {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	return string(p.partialLine)
}

// writeLine sends one line on the program's stdin.
func (p *serverProcess) writeLine(line string) error {
	_, err := io.WriteString(p.stdin, line+"\n")
	return err
}

func (p *serverProcess) closeStdin() {
	p.mutex.Lock()
	defer p.mutex.Unlock()

	if !p.stdinClosed {
		p.stdinClosed = true
		p.stdin.Close()
	}
}

func (p *serverProcess) hasExited() bool {
	select {
	case <-p.exitedSignal:
		return true
	default:
		return false
	}
}

// waitForExit waits up to timeout for the program to exit, and returns its exit code.
func (p *serverProcess) waitForExit(timeout time.Duration) (int, error) {
	select {
	case <-p.exitedSignal:
		p.mutex.Lock()
		defer p.mutex.Unlock()
		return p.exitCode, nil
	case <-time.After(timeout):
		return 0, errors.New("timed out")
	}
}

// kill stops the program and everything it started (`uv run` starts Python as a child, for example).
func (p *serverProcess) kill() {
	if p.hasExited() {
		return
	}

	p.closeStdin()
	syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
	p.cmd.Process.Kill()

	select {
	case <-p.exitedSignal:
	case <-time.After(2 * time.Second):
	}
}

func exitCodeOf(state *os.ProcessState) int {
	if state == nil {
		return -1
	}

	if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal())
	}

	return state.ExitCode()
}

// safeEnvironment is the tester's environment without secrets, as tester-utils' Executable passes it.
func safeEnvironment() []string {
	environment := []string{}
	for _, variable := range os.Environ() {
		if !strings.HasPrefix(variable, "CODECRAFTERS_SECRET") {
			environment = append(environment, variable)
		}
	}

	return environment
}
