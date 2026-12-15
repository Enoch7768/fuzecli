package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type terminalManager struct {
	mu sync.Mutex
	sessions map[string]*terminalSession
}

type terminalSession struct {
	id string
	cmd *exec.Cmd
	stdin io.WriteCloser
	stdout io.ReadCloser
	stderr io.ReadCloser
	cancel context.CancelFunc
}

func newTerminalManager() *terminalManager {
	return &terminalManager{sessions: make(map[string]*terminalSession)}
}

func (m *terminalManager) start(root string) (*terminalSession, error) {
	ctx, cancel := context.WithCancel(context.Background())
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		if shell, err := exec.LookPath("pwsh.exe"); err == nil {
			cmd = exec.CommandContext(ctx, shell, "-NoLogo", "-NoProfile", "-NoExit", "-Command", "function prompt { [string]::Empty }")
		} else if shell, err := exec.LookPath("powershell.exe"); err == nil {
			cmd = exec.CommandContext(ctx, shell, "-NoLogo", "-NoProfile", "-NoExit", "-Command", "function prompt { [string]::Empty }")
		} else {
			cmd = exec.CommandContext(ctx, "cmd.exe", "/Q", "/K", "prompt $G")
		}
	} else {
		shell := strings.TrimSpace(os.Getenv("SHELL"))
		if shell == "" || !filepath.IsAbs(shell) {
			if candidate, err := exec.LookPath("bash"); err == nil { shell = candidate } else { shell = "/bin/sh" }
		}
		if strings.Contains(strings.ToLower(filepath.Base(shell)), "bash") {
			cmd = exec.CommandContext(ctx, shell, "--noprofile", "--norc", "-s")
		} else {
			cmd = exec.CommandContext(ctx, shell)
		}
	}
	cmd.Dir = root
	cmd.Env = os.Environ()
	in, err := cmd.StdinPipe()
	if err != nil { cancel(); return nil, err }
	stdout, err := cmd.StdoutPipe()
	if err != nil { cancel(); return nil, err }
	stderr, err := cmd.StderrPipe()
	if err != nil { cancel(); return nil, err }
	if err := cmd.Start(); err != nil { cancel(); return nil, err }
	id := fmt.Sprintf("%d-%d", time.Now().UnixNano(), os.Getpid())
	s := &terminalSession{id: id, cmd: cmd, stdin: in, stdout: stdout, stderr: stderr, cancel: cancel}
	m.mu.Lock()
	m.sessions[id] = s
	m.mu.Unlock()
	return s, nil
}

func (m *terminalManager) stop(id string) {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s != nil {
		_ = s.stdin.Close()
		s.cancel()
	}
}

type lspSpec struct {
	Command string
	Args []string
}

func lspForLanguage(language string) (lspSpec, bool) {
	switch strings.ToLower(strings.TrimSpace(language)) {
	case "go": return lspSpec{"gopls", []string{"serve"}}, true
	case "typescript", "javascript": return lspSpec{"typescript-language-server", []string{"--stdio"}}, true
	case "python": return lspSpec{"pyright-langserver", []string{"--stdio"}}, true
	case "rust": return lspSpec{"rust-analyzer", nil}, true
	case "php": return lspSpec{"intelephense", []string{"--stdio"}}, true
	case "java": return lspSpec{"jdtls", nil}, true
	case "c", "cpp": return lspSpec{"clangd", nil}, true
	case "ruby": return lspSpec{"ruby-lsp", nil}, true
	case "kotlin": return lspSpec{"kotlin-language-server", nil}, true
	default: return lspSpec{}, false
	}
}

func startLanguageServer(root, language string) (*exec.Cmd, io.WriteCloser, io.ReadCloser, error) {
	spec, ok := lspForLanguage(language)
	if !ok { return nil, nil, nil, fmt.Errorf("no configured language server for %s", language) }
	cmd := exec.Command(spec.Command, spec.Args...)
	cmd.Dir = root
	cmd.Env = os.Environ()
	in, err := cmd.StdinPipe()
	if err != nil { return nil, nil, nil, err }
	out, err := cmd.StdoutPipe()
	if err != nil { return nil, nil, nil, err }
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil { return nil, nil, nil, fmt.Errorf("start %s: %w", spec.Command, err) }
	return cmd, in, out, nil
}

func readLSPMessage(br *bufio.Reader) ([]byte, error) {
	length := 0
	for {
		line, err := br.ReadString('\n')
		if err != nil { return nil, err }
		line = strings.TrimSpace(line)
		if line == "" { break }
		if strings.HasPrefix(strings.ToLower(line), "content-length:") {
			length, _ = strconv.Atoi(strings.TrimSpace(strings.SplitN(line, ":", 2)[1]))
		}
	}
	if length <= 0 || length > 32<<20 { return nil, errors.New("invalid LSP message length") }
	buf := make([]byte, length)
	_, err := io.ReadFull(br, buf)
	return buf, err
}

func writeLSPMessage(w io.Writer, msg []byte) error {
	if _, err := fmt.Fprintf(w, "Content-Length: %d\r\n\r\n", len(msg)); err != nil { return err }
	_, err := io.Copy(w, bytes.NewReader(msg))
	return err
}

func bridgeLSP(ws *websocket.Conn, root, language string) error {
	cmd, in, out, err := startLanguageServer(root, language)
	if err != nil { return err }
	defer func() {
		_ = cmd.Process.Signal(os.Interrupt)
		_ = cmd.Process.Kill()
	}()
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		br := bufio.NewReader(out)
		for {
			msg, err := readLSPMessage(br)
			if err != nil { return }
			if err := ws.WriteMessage(websocket.TextMessage, msg); err != nil { return }
		}
	}()
	for {
		_, msg, err := ws.ReadMessage()
		if err != nil {
			_ = cmd.Process.Signal(os.Interrupt)
			select {
			case <-readerDone:
			case <-time.After(500 * time.Millisecond):
			}
			return err
		}
		if !json.Valid(msg) { continue }
		if err := writeLSPMessage(in, msg); err != nil { return err }
	}
}

type debugAdapterSpec struct {
	Command string
	Args []string
	LaunchMode string
	Transport string
	Setup string
}

type debugAdapterMissingError struct {
	Language string
	Command string
	Runtime string
	Details string
}

func (e *debugAdapterMissingError) Error() string {
	message := fmt.Sprintf("%s debugger requires %q, which is not installed or not on PATH", e.Language, e.Command)
	if e.Details != "" { message += ": " + e.Details }
	return message
}

func goDebuggerPath() string {
	if path, err := exec.LookPath("dlv"); err == nil { return path }
	goBin := strings.TrimSpace(os.Getenv("GOBIN"))
	if goBin == "" {
		output, err := exec.Command("go", "env", "GOPATH").Output()
		if err != nil { return "" }
		paths := strings.Split(strings.TrimSpace(string(output)), string(os.PathListSeparator))
		if len(paths) == 0 || strings.TrimSpace(paths[0]) == "" { return "" }
		goBin = filepath.Join(paths[0], "bin")
	}
	name := "dlv"
	if runtime.GOOS == "windows" { name += ".exe" }
	path := filepath.Join(goBin, name)
	if info, err := os.Stat(path); err == nil && !info.IsDir() { return path }
	return ""
}

func debugAdapterForLanguage(language string) (debugAdapterSpec, error) {
	lang := strings.ToLower(strings.TrimSpace(language))
	envName := "FUZECLI_DEBUG_ADAPTER_" + strings.ToUpper(strings.ReplaceAll(lang, "-", "_"))
	if command := strings.TrimSpace(os.Getenv(envName)); command != "" {
		return debugAdapterSpec{Command: command, Args: strings.Fields(os.Getenv(envName+"_ARGS")), LaunchMode: "generic", Transport: "stdio", Setup: "custom adapter"}, nil
	}
	profiles := map[string]debugAdapterSpec{
		"javascript": {Command: "js-debug-adapter", Args: []string{"--stdio"}, LaunchMode: "node", Transport: "stdio", Setup: "Node.js + vscode-js-debug"},
		"typescript": {Command: "js-debug-adapter", Args: []string{"--stdio"}, LaunchMode: "node", Transport: "stdio", Setup: "Node.js + vscode-js-debug"},
		"html": {Command: "js-debug-adapter", Args: []string{"--stdio"}, LaunchMode: "browser", Transport: "stdio", Setup: "Browser debugging + vscode-js-debug"},
		"python": {Command: "python", Args: []string{"-m", "debugpy.adapter"}, LaunchMode: "python", Transport: "stdio", Setup: "Python + debugpy"},
		"go": {Command: "dlv", Args: []string{"dap"}, LaunchMode: "go", Transport: "stdio", Setup: "Go + Delve"},
		"rust": {Command: "lldb-dap", LaunchMode: "native", Transport: "stdio", Setup: "Rust + LLDB"},
		"c": {Command: "lldb-dap", LaunchMode: "native", Transport: "stdio", Setup: "C + LLDB"},
		"cpp": {Command: "lldb-dap", LaunchMode: "native", Transport: "stdio", Setup: "C++ + LLDB"},
		"swift": {Command: "lldb-dap", LaunchMode: "native", Transport: "stdio", Setup: "Swift + LLDB"},
		"assembly": {Command: "lldb-dap", LaunchMode: "native", Transport: "stdio", Setup: "Assembly + LLDB/GDB"},
		"ruby": {Command: "rdbg", Args: []string{"--open", "--port", "0"}, LaunchMode: "ruby", Transport: "tcp", Setup: "Ruby + rdbg"},
		"php": {Command: "php-debug-adapter", Args: []string{"--port", "0"}, LaunchMode: "php", Transport: "tcp", Setup: "PHP + Xdebug"},
		"java": {Command: "java-debug-adapter", LaunchMode: "jvm", Transport: "stdio", Setup: "Java JVM DAP"},
		"kotlin": {Command: "kotlin-debug-adapter", LaunchMode: "jvm", Transport: "stdio", Setup: "Kotlin JVM DAP"},
		"scala": {Command: "java-debug-adapter", LaunchMode: "jvm", Transport: "stdio", Setup: "Scala JVM DAP"},
		"csharp": {Command: "netcoredbg", Args: []string{"--interpreter=vscode"}, LaunchMode: "dotnet", Transport: "stdio", Setup: ".NET + netcoredbg"},
		"dart": {Command: "dart", Args: []string{"debug_adapter"}, LaunchMode: "dart", Transport: "stdio", Setup: "Dart SDK DAP"},
		"julia": {Command: "julia", Args: []string{"--startup-file=no", "-e", "using DebugAdapter; DebugAdapter.run_debugger()"}, LaunchMode: "julia", Transport: "stdio", Setup: "Julia + DebugAdapter.jl"},
		"perl": {Command: "perl-debug-adapter", LaunchMode: "perl", Transport: "stdio", Setup: "Perl DAP adapter"},
		"r": {Command: "r-debug-adapter", LaunchMode: "r", Transport: "stdio", Setup: "R DAP adapter"},
		"cobol": {Command: "cobol-debug-adapter", LaunchMode: "cobol", Transport: "stdio", Setup: "COBOL DAP adapter"},
		"abap": {Command: "abap-debug-adapter", LaunchMode: "abap", Transport: "stdio", Setup: "ABAP debug bridge"},
		"matlab": {Command: "matlab-debug-adapter", LaunchMode: "matlab", Transport: "stdio", Setup: "MATLAB debug bridge"},
		"sql": {Command: "sql-debug-adapter", LaunchMode: "sql", Transport: "stdio", Setup: "database-specific SQL debug adapter"},
		"shell": {Command: "bash-debug-adapter", LaunchMode: "shell", Transport: "stdio", Setup: "Shell DAP adapter"},
	}
	spec, ok := profiles[lang]
	if !ok { return debugAdapterSpec{}, fmt.Errorf("no debugger profile configured for %s", language) }
	if lang == "python" {
		spec.Command = pythonExecutable()
		if _, err := exec.LookPath(spec.Command); err == nil {
			check := exec.Command(spec.Command, "-c", "import debugpy")
			if output, err := check.CombinedOutput(); err != nil {
				return debugAdapterSpec{}, &debugAdapterMissingError{Language: language, Command: "debugpy", Runtime: "python-debugger", Details: strings.TrimSpace(string(output))}
			}
		} else {
			return debugAdapterSpec{}, &debugAdapterMissingError{Language: language, Command: spec.Command, Runtime: "python"}
		}
	}
	if lang == "go" {
		if _, err := exec.LookPath("go"); err != nil {
			return debugAdapterSpec{}, &debugAdapterMissingError{Language: language, Command: "go", Runtime: "go"}
		}
		if path := goDebuggerPath(); path != "" { spec.Command = path } else {
			return debugAdapterSpec{}, &debugAdapterMissingError{Language: language, Command: "dlv", Runtime: "go-debugger"}
		}
	} else if lang != "python" {
		if _, err := exec.LookPath(spec.Command); err != nil {
			return debugAdapterSpec{}, &debugAdapterMissingError{Language: language, Command: spec.Command}
		}
	}
	return spec, nil
}

type dapPipe struct { io.Reader; io.Writer; closeFn func() error }
func (d *dapPipe) Close() error { if d.closeFn != nil { return d.closeFn() }; return nil }

func startDAP(root, language string) (io.ReadWriteCloser, *exec.Cmd, error) {
	spec, err := debugAdapterForLanguage(language)
	if err != nil { return nil, nil, err }
	cmd := exec.Command(spec.Command, spec.Args...)
	cmd.Dir = root
	cmd.Env = os.Environ()
	if spec.Transport == "stdio" {
		in, err := cmd.StdinPipe()
		if err != nil { return nil, nil, err }
		out, err := cmd.StdoutPipe()
		if err != nil { _ = in.Close(); return nil, nil, err }
		stderr := &boundedBuffer{limit: 32 << 10}
		cmd.Stderr = stderr
		if err := cmd.Start(); err != nil { _ = in.Close(); _ = out.Close(); return nil, nil, fmt.Errorf("start %s debugger: %w: %s", spec.Command, err, strings.TrimSpace(stderr.String())) }
		return &dapPipe{Reader: out, Writer: in, closeFn: func() error { _ = in.Close(); _ = out.Close(); return nil }}, cmd, nil
	}
	stderr, err := cmd.StderrPipe()
	if err != nil { return nil, nil, err }
	if err := cmd.Start(); err != nil { return nil, nil, fmt.Errorf("start %s debugger: %w", spec.Command, err) }
	ready := make(chan struct{})
	var once sync.Once
	var listenerAddr string
	go func() {
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			for i, field := range fields {
				candidate := strings.Trim(strings.TrimSpace(field), ",")
				if strings.HasPrefix(candidate, "127.0.0.1:") || strings.HasPrefix(candidate, "[::1]:") {
					if listenerAddr == "" { listenerAddr = candidate; once.Do(func(){ close(ready) }) }
					continue
				}
				if i+1 < len(fields) && (field == "127.0.0.1:" || field == "[::1]:") {
					if listenerAddr == "" { listenerAddr = strings.Trim(fields[i+1], ","); once.Do(func(){ close(ready) }) }
				}
			}
		}
		once.Do(func(){ close(ready) })
	}()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		return nil, nil, fmt.Errorf("%s debugger did not expose a TCP DAP listener within 5 seconds", language)
	}
	if listenerAddr == "" { _ = cmd.Process.Kill(); return nil, nil, fmt.Errorf("%s debugger exited without exposing a DAP listener", language) }
	conn, err := net.DialTimeout("tcp", listenerAddr, 5*time.Second)
	if err != nil { _ = cmd.Process.Kill(); return nil, nil, fmt.Errorf("connect to %s debugger: %w", language, err) }
	return conn, cmd, nil
}
func bridgeDAP(ws *websocket.Conn, root, language string) error {
	conn, cmd, err := startDAP(root, language)
	if err != nil { return err }
	defer func() {
		_ = conn.Close()
		if cmd.Process != nil { _ = cmd.Process.Kill() }
		_ = cmd.Wait()
	}()
	go func() {
		br := bufio.NewReader(conn)
		for {
			msg, err := readLSPMessage(br)
			if err != nil {
				message := fmt.Sprintf("%s debugger adapter closed its output before responding: %v.", language, err)
				if captured, ok := cmd.Stderr.(*boundedBuffer); ok {
					if detail := strings.TrimSpace(captured.String()); detail != "" { message += " Adapter output: " + detail }
				}
				message += " Check that the runtime and debugger adapter are installed and compatible."
				_ = ws.WriteJSON(map[string]any{"type": "error", "message": message})
				_ = ws.Close()
				return
			}
			if err := ws.WriteMessage(websocket.TextMessage, msg); err != nil {
				_ = ws.Close()
				return
			}
		}
	}()
	for {
		_, msg, err := ws.ReadMessage()
		if err != nil { return err }
		if json.Valid(msg) {
			if err := writeLSPMessage(conn, msg); err != nil { return err }
		}
	}
}

type workbenchRuntime struct {
	terminal *terminalManager
	upgrader websocket.Upgrader
}

func newWorkbenchRuntime() *workbenchRuntime {
	return &workbenchRuntime{
		terminal: newTerminalManager(),
		upgrader: websocket.Upgrader{
			ReadBufferSize: 8192,
			WriteBufferSize: 8192,
			CheckOrigin: func(r *http.Request) bool {
				origin := strings.TrimSpace(r.Header.Get("Origin"))
				if origin == "" {
					return strings.HasPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
				}
				return isAllowedBrowserOrigin(origin) && browserOriginMatchesHost(origin, r.Host)
			},
		},
	}
}

func (m *terminalManager) handleWS(ws *websocket.Conn, root string) {
	defer ws.Close()
	s, err := m.start(root)
	if err != nil {
		_ = ws.WriteJSON(map[string]any{"type":"error","message":err.Error()})
		return
	}
	var readers sync.WaitGroup
	defer func() {
		m.stop(s.id)
		readers.Wait()
		_ = s.cmd.Wait()
		m.mu.Lock()
		delete(m.sessions, s.id)
		m.mu.Unlock()
	}()
	var writeMu sync.Mutex
	send := func(v any) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = ws.WriteJSON(v)
	}
	send(map[string]any{"type":"ready","session":s.id,"cwd":root,"shell":runtime.GOOS})
	copyOutput := func(stream string, reader io.Reader) {
		defer readers.Done()
		buf := make([]byte, 32<<10)
		for {
			n, readErr := reader.Read(buf)
			if n > 0 {
				send(map[string]any{"type":"output","stream":stream,"data":string(buf[:n])})
			}
			if readErr != nil {
				return
			}
		}
	}
	readers.Add(2)
	go copyOutput("stdout", s.stdout)
	go copyOutput("stderr", s.stderr)
	go func() { readers.Wait(); _ = ws.Close() }()
	for {
		var msg struct {
			Type string `json:"type"`
			Data string `json:"data"`
		}
		if err := ws.ReadJSON(&msg); err != nil {
			return
		}
		switch msg.Type {
		case "input":
			if _, err := io.WriteString(s.stdin, msg.Data); err != nil {
				send(map[string]any{"type":"error","message":"terminal input failed: "+err.Error()})
				return
			}
		case "ping":
			send(map[string]any{"type":"pong"})
		}
	}
}
