// Package wasm provides an optional WebAssembly runtime for funcstore.
//
// Function sources are base64-encoded WebAssembly binaries. Guests use the
// WASI JSON stdio contract: one JSON value is supplied on stdin, and the guest
// must write exactly one JSON value to stdout.
package wasm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"unicode"

	"github.com/dracory/funcstore"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

// RuntimeName is the identifier used in funcstore function records.
const RuntimeName = "wasm"

// DefaultMemoryLimitPages limits each guest instance to 64 MiB of memory.
// One WebAssembly memory page is 64 KiB.
const DefaultMemoryLimitPages uint32 = 1024

// DefaultOutputLimitBytes limits captured stdout to 1 MiB per invocation.
const DefaultOutputLimitBytes = 1 << 20

const stderrLimitBytes = 64 << 10

type runtimeConfig struct {
	memoryLimitPages uint32
	outputLimitBytes int
}

// RuntimeOption configures the WebAssembly runtime.
type RuntimeOption func(*runtimeConfig)

// WithMemoryLimitPages sets the maximum memory each guest instance may use.
// One page is 64 KiB. The maximum supported by WebAssembly is 65536 pages.
func WithMemoryLimitPages(pages uint32) RuntimeOption {
	return func(c *runtimeConfig) {
		c.memoryLimitPages = pages
	}
}

// WithOutputLimitBytes sets the maximum stdout size captured per invocation.
// Output beyond the limit is discarded and the invocation fails.
func WithOutputLimitBytes(limit int) RuntimeOption {
	return func(c *runtimeConfig) {
		c.outputLimitBytes = limit
	}
}

// wasmRuntime implements funcstore.Runtime using wazero. Function sources are
// base64-encoded WebAssembly binaries using the WASI JSON stdio contract.
type wasmRuntime struct {
	config runtimeConfig
}

// NewRuntime creates a WebAssembly runtime backed by wazero.
func NewRuntime(options ...RuntimeOption) funcstore.Runtime {
	config := runtimeConfig{
		memoryLimitPages: DefaultMemoryLimitPages,
		outputLimitBytes: DefaultOutputLimitBytes,
	}
	for _, option := range options {
		option(&config)
	}
	return &wasmRuntime{config: config}
}

func (r *wasmRuntime) Name() string {
	return RuntimeName
}

func (r *wasmRuntime) Compile(source string) (funcstore.Program, error) {
	binary, err := decodeSource(source)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", funcstore.ErrRuntime, err)
	}

	// Validate the binary at compile time. Execution uses a fresh wazero runtime
	// per call, so programs remain concurrency-safe and do not retain host state.
	ctx := context.Background()
	rt := r.newWazeroRuntime(ctx)
	defer rt.Close(ctx)
	if _, err := rt.CompileModule(ctx, binary); err != nil {
		return nil, fmt.Errorf("%w: invalid WebAssembly binary: %v", funcstore.ErrRuntime, err)
	}

	return &wasmProgram{
		binary:           binary,
		memoryLimitPages: r.config.memoryLimitPages,
		outputLimitBytes: r.config.outputLimitBytes,
	}, nil
}

func (r *wasmRuntime) newWazeroRuntime(ctx context.Context) wazero.Runtime {
	return newWazeroRuntime(ctx, r.config.memoryLimitPages)
}

func newWazeroRuntime(ctx context.Context, memoryLimitPages uint32) wazero.Runtime {
	return wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithCloseOnContextDone(true).
		WithMemoryLimitPages(memoryLimitPages))
}

// wasmProgram stores the validated binary. Each Run creates a fresh wazero
// runtime and module instance, so concurrent invocations share no guest state.
type wasmProgram struct {
	binary           []byte
	memoryLimitPages uint32
	outputLimitBytes int

	mu      sync.Mutex
	nextID  uint64
	cancels map[uint64]context.CancelFunc
}

func (p *wasmProgram) Run(input any) (any, error) {
	inputJSON, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("%w: failed to encode input as JSON: %v", funcstore.ErrRuntime, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	p.mu.Lock()
	if p.cancels == nil {
		p.cancels = make(map[uint64]context.CancelFunc)
	}
	p.nextID++
	cancelID := p.nextID
	p.cancels[cancelID] = cancel
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.cancels, cancelID)
		p.mu.Unlock()
	}()

	rt := newWazeroRuntime(ctx, p.memoryLimitPages)
	defer rt.Close(ctx)

	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		return nil, fmt.Errorf("%w: failed to instantiate WASI: %v", funcstore.ErrRuntime, err)
	}

	compiled, err := rt.CompileModule(ctx, p.binary)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid WebAssembly binary: %v", funcstore.ErrRuntime, err)
	}

	stdout := newLimitedBuffer(p.outputLimitBytes)
	stderr := newLimitedBuffer(stderrLimitBytes)
	config := wazero.NewModuleConfig().
		WithStdin(bytes.NewReader(inputJSON)).
		WithStdout(stdout).
		WithStderr(stderr).
		WithName("")

	_, err = rt.InstantiateModule(ctx, compiled, config)
	if err != nil {
		return nil, fmt.Errorf("%w: WebAssembly execution failed: %v%s", funcstore.ErrRuntime, err, stderrSuffix(stderr.String()))
	}
	if stdout.exceeded {
		return nil, fmt.Errorf("%w: stdout exceeded %d bytes", funcstore.ErrRuntime, p.outputLimitBytes)
	}

	result, err := decodeStdoutJSON(stdout.Bytes())
	if err != nil {
		return nil, fmt.Errorf("%w: invalid JSON on stdout: %v%s", funcstore.ErrRuntime, err, stderrSuffix(stderr.String()))
	}
	return result, nil
}

// Interrupt stops all currently executing Run calls. It is safe to call from
// another goroutine; this is how the store enforces timeouts.
func (p *wasmProgram) Interrupt() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, cancel := range p.cancels {
		cancel()
	}
}

// limitedBuffer captures output without allowing a guest to grow host memory
// without bound. Excess output is discarded while reporting success to the
// guest; the host checks exceeded after execution and fails stdout overflows.
type limitedBuffer struct {
	buf      bytes.Buffer
	limit    int
	exceeded bool
}

func newLimitedBuffer(limit int) *limitedBuffer {
	if limit < 0 {
		limit = 0
	}
	return &limitedBuffer{limit: limit}
}

func (w *limitedBuffer) Write(p []byte) (int, error) {
	remaining := w.limit - w.buf.Len()
	if remaining > 0 {
		n := min(len(p), remaining)
		_, _ = w.buf.Write(p[:n])
	}
	if len(p) > remaining {
		w.exceeded = true
	}
	return len(p), nil
}

func (w *limitedBuffer) Bytes() []byte {
	return w.buf.Bytes()
}

func (w *limitedBuffer) String() string {
	return w.buf.String()
}

func decodeSource(source string) ([]byte, error) {
	compact := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, source)
	if compact == "" {
		return nil, errors.New("empty base64 WebAssembly source")
	}

	binary, err := base64.StdEncoding.DecodeString(compact)
	if err != nil {
		return nil, fmt.Errorf("decode base64 WebAssembly source: %w", err)
	}
	return binary, nil
}

func decodeStdoutJSON(data []byte) (any, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, errors.New("guest wrote no output")
	}

	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()

	var result any
	if err := decoder.Decode(&result); err != nil {
		return nil, err
	}
	if err := ensureEOF(decoder); err != nil {
		return nil, err
	}
	return normalizeJSONNumbers(result), nil
}

func ensureEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("guest wrote multiple JSON values")
		}
		return err
	}
	return nil
}

func normalizeJSONNumbers(value any) any {
	switch v := value.(type) {
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i
		}
		f, _ := v.Float64()
		return f
	case map[string]any:
		for key, item := range v {
			v[key] = normalizeJSONNumbers(item)
		}
	case []any:
		for i, item := range v {
			v[i] = normalizeJSONNumbers(item)
		}
	}
	return value
}

func stderrSuffix(stderr string) string {
	stderr = strings.TrimSpace(stderr)
	if stderr == "" {
		return ""
	}
	const maxLength = 512
	if len(stderr) > maxLength {
		stderr = stderr[:maxLength] + "..."
	}
	return "; stderr: " + stderr
}
