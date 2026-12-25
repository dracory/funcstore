package wasm

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/dracory/funcstore"
)

func fixtureSource(t *testing.T, name string) string {
	t.Helper()

	binary, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return base64.StdEncoding.EncodeToString(binary)
}

func compileFixture(t *testing.T, name string) funcstore.Program {
	t.Helper()

	prog, err := NewRuntime().Compile(fixtureSource(t, name))
	if err != nil {
		t.Fatalf("Compile(%s) error = %v, want nil", name, err)
	}
	return prog
}

func TestRuntimeName(t *testing.T) {
	r := NewRuntime()

	if got := r.Name(); got != RuntimeName {
		t.Errorf("Name() = %q, want %q", got, RuntimeName)
	}
}

func TestRuntimeCompileAndRun(t *testing.T) {
	prog := compileFixture(t, "wrap_input.wasm")

	out, err := prog.Run(map[string]any{
		"name":   "world",
		"value":  21,
		"scores": []any{1, 2, 3},
	})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}

	want := map[string]any{
		"input": map[string]any{
			"name":   "world",
			"value":  int64(21),
			"scores": []any{int64(1), int64(2), int64(3)},
		},
	}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("Run() = %#v, want %#v", out, want)
	}
}

func TestRuntimeNilInput(t *testing.T) {
	prog := compileFixture(t, "wrap_input.wasm")

	out, err := prog.Run(nil)
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}

	want := map[string]any{"input": nil}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("Run() = %#v, want %#v", out, want)
	}
}

func TestRuntimeCompileRejectsInvalidBase64(t *testing.T) {
	_, err := NewRuntime().Compile("not valid base64!")
	if err == nil {
		t.Fatal("Compile() with invalid base64: expected error, got nil")
	}
	if !errors.Is(err, funcstore.ErrRuntime) {
		t.Errorf("Compile() error = %v, want funcstore.ErrRuntime", err)
	}
}

func TestRuntimeCompileRejectsInvalidWasm(t *testing.T) {
	_, err := NewRuntime().Compile(base64.StdEncoding.EncodeToString([]byte("not wasm")))
	if err == nil {
		t.Fatal("Compile() with invalid wasm: expected error, got nil")
	}
	if !errors.Is(err, funcstore.ErrRuntime) {
		t.Errorf("Compile() error = %v, want funcstore.ErrRuntime", err)
	}
}

func TestRuntimeRejectsInvalidJSONOutput(t *testing.T) {
	prog := compileFixture(t, "invalid_json.wasm")

	_, err := prog.Run(nil)
	if err == nil {
		t.Fatal("Run() with invalid JSON output: expected error, got nil")
	}
	if !errors.Is(err, funcstore.ErrRuntime) {
		t.Errorf("Run() error = %v, want funcstore.ErrRuntime", err)
	}
}

func TestRuntimeRejectsNonZeroExit(t *testing.T) {
	prog := compileFixture(t, "exit_error.wasm")

	_, err := prog.Run(nil)
	if err == nil {
		t.Fatal("Run() with non-zero exit: expected error, got nil")
	}
	if !errors.Is(err, funcstore.ErrRuntime) {
		t.Errorf("Run() error = %v, want funcstore.ErrRuntime", err)
	}
}

func TestRuntimeInterrupt(t *testing.T) {
	prog := compileFixture(t, "infinite_loop.wasm")

	ip, ok := prog.(interface{ Interrupt() })
	if !ok {
		t.Fatal("wasm program does not implement Interrupt()")
	}

	time.AfterFunc(100*time.Millisecond, ip.Interrupt)
	start := time.Now()
	_, err := prog.Run(nil)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("Run() of infinite loop after Interrupt: expected error, got nil")
	}
	if !errors.Is(err, funcstore.ErrRuntime) {
		t.Errorf("Run() error = %v, want funcstore.ErrRuntime", err)
	}
	if elapsed > 2*time.Second {
		t.Errorf("Run() took %v after Interrupt, want prompt termination", elapsed)
	}
}

func TestLimitedBuffer(t *testing.T) {
	buf := newLimitedBuffer(5)

	if n, err := buf.Write([]byte("hello world")); n != 11 || err != nil {
		t.Fatalf("Write() = (%d, %v), want (11, nil)", n, err)
	}
	if got := buf.String(); got != "hello" {
		t.Errorf("captured output = %q, want %q", got, "hello")
	}
	if !buf.exceeded {
		t.Error("exceeded = false, want true")
	}
}

func TestRuntimeConcurrentRuns(t *testing.T) {
	prog := compileFixture(t, "wrap_input.wasm")

	const runs = 8
	var wg sync.WaitGroup
	errs := make(chan error, runs)
	for i := range runs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, err := prog.Run(map[string]any{"value": i})
			if err != nil {
				errs <- err
				return
			}
			want := map[string]any{"input": map[string]any{"value": int64(i)}}
			if !reflect.DeepEqual(out, want) {
				t.Errorf("concurrent Run() = %#v, want %#v", out, want)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent Run() error = %v, want nil", err)
	}
}
