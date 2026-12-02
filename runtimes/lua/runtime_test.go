package lua

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/dracory/funcstore"
)

func TestRuntimeName(t *testing.T) {
	r := NewRuntime()

	if got := r.Name(); got != RuntimeName {
		t.Errorf("Name() = %q, want %q", got, RuntimeName)
	}
}

func TestCompileAndRunScalar(t *testing.T) {
	prog, err := NewRuntime().Compile("return input.x * 2")
	if err != nil {
		t.Fatalf("Compile() error = %v, want nil", err)
	}

	out, err := prog.Run(map[string]any{"x": 21})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if out != int64(42) {
		t.Errorf("Run() = %#v (%T), want int64(42)", out, out)
	}
}

func TestRunWithStringInput(t *testing.T) {
	prog, err := NewRuntime().Compile("return input .. ' world'")
	if err != nil {
		t.Fatalf("Compile() error = %v, want nil", err)
	}

	out, err := prog.Run("hello")
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if out != "hello world" {
		t.Errorf("Run() = %#v, want %q", out, "hello world")
	}
}

func TestCompileSyntaxError(t *testing.T) {
	_, err := NewRuntime().Compile("local = invalid")
	if err == nil {
		t.Fatal("Compile() with invalid syntax: expected error, got nil")
	}
	if !errors.Is(err, funcstore.ErrRuntime) {
		t.Errorf("Compile() error = %v, want ErrRuntime", err)
	}
}

func TestCompileRejectsBinaryChunk(t *testing.T) {
	_, err := NewRuntime().Compile(string([]byte{0x1b, 'L', 'u', 'a', 0, 1, 2}))
	if err == nil {
		t.Fatal("Compile() with binary chunk: expected error, got nil")
	}
	if !errors.Is(err, funcstore.ErrRuntime) {
		t.Errorf("Compile() error = %v, want ErrRuntime", err)
	}
}

func TestRunThrowsError(t *testing.T) {
	prog, err := NewRuntime().Compile("error('boom')")
	if err != nil {
		t.Fatalf("Compile() error = %v, want nil", err)
	}

	_, err = prog.Run(nil)
	if err == nil {
		t.Fatal("Run() with error: expected error, got nil")
	}
	if !errors.Is(err, funcstore.ErrRuntime) {
		t.Errorf("Run() error = %v, want ErrRuntime", err)
	}
}

func TestRunWithNestedInput(t *testing.T) {
	prog, err := NewRuntime().Compile("return input.user.scores[2]")
	if err != nil {
		t.Fatalf("Compile() error = %v, want nil", err)
	}

	out, err := prog.Run(map[string]any{
		"user": map[string]any{
			"scores": []any{10, 20},
		},
	})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if out != int64(20) {
		t.Errorf("Run() = %#v (%T), want int64(20)", out, out)
	}
}

func TestRunStringEscaping(t *testing.T) {
	prog, err := NewRuntime().Compile(`return 'quote" backslash\\ newline\n tab\t control\1 unicode héllo'`)
	if err != nil {
		t.Fatalf("Compile() error = %v, want nil", err)
	}

	out, err := prog.Run(nil)
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}

	want := "quote\" backslash\\ newline\n tab\t control\x01 unicode héllo"
	if out != want {
		t.Errorf("Run() = %#v, want %#v", out, want)
	}
}

func TestRunTableResult(t *testing.T) {
	prog, err := NewRuntime().Compile(`return {
		name = "Alice",
		scores = {1, 2, 3},
		active = true,
		ratio = 1.5,
	}`)
	if err != nil {
		t.Fatalf("Compile() error = %v, want nil", err)
	}

	out, err := prog.Run(nil)
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}

	want := map[string]any{
		"name":   "Alice",
		"scores": []any{int64(1), int64(2), int64(3)},
		"active": true,
		"ratio":  1.5,
	}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("Run() = %#v, want %#v", out, want)
	}
}

func TestRunResultEncoderIsolatedFromLibraryMutation(t *testing.T) {
	prog, err := NewRuntime().Compile(`
		string.gsub = function() error('mutated') end
		table.concat = function() error('mutated') end
		pairs = function() error('mutated') end
		return {value = 42}
	`)
	if err != nil {
		t.Fatalf("Compile() error = %v, want nil", err)
	}

	out, err := prog.Run(nil)
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}

	want := map[string]any{"value": int64(42)}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("Run() = %#v, want %#v", out, want)
	}
}

func TestRunMultipleResults(t *testing.T) {
	prog, err := NewRuntime().Compile(`return 1, "two", true`)
	if err != nil {
		t.Fatalf("Compile() error = %v, want nil", err)
	}

	out, err := prog.Run(nil)
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}

	want := []any{int64(1), "two", true}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("Run() = %#v, want %#v", out, want)
	}
}

func TestRunNoResult(t *testing.T) {
	prog, err := NewRuntime().Compile(`local x = 1`)
	if err != nil {
		t.Fatalf("Compile() error = %v, want nil", err)
	}

	out, err := prog.Run(nil)
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if out != nil {
		t.Errorf("Run() = %#v, want nil", out)
	}
}

func TestRunSandboxRemovesSystemLibraries(t *testing.T) {
	prog, err := NewRuntime().Compile(`return os == nil
		and io == nil
		and package == nil
		and require == nil
		and debug == nil
		and load == nil
		and loadfile == nil
		and dofile == nil`)
	if err != nil {
		t.Fatalf("Compile() error = %v, want nil", err)
	}

	out, err := prog.Run(nil)
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if out != true {
		t.Errorf("Run() = %#v, want true", out)
	}
}

func TestRunFreshVMPerRun(t *testing.T) {
	prog, err := NewRuntime().Compile(`
		counter = (counter or 0) + 1
		return counter
	`)
	if err != nil {
		t.Fatalf("Compile() error = %v, want nil", err)
	}

	for run := 1; run <= 2; run++ {
		out, err := prog.Run(nil)
		if err != nil {
			t.Fatalf("Run() #%d error = %v, want nil", run, err)
		}
		if out != int64(1) {
			t.Errorf("Run() #%d = %#v, want int64(1)", run, out)
		}
	}
}

func TestRunConcurrent(t *testing.T) {
	prog, err := NewRuntime().Compile("return input * 2")
	if err != nil {
		t.Fatalf("Compile() error = %v, want nil", err)
	}

	const count = 8
	var wg sync.WaitGroup
	errs := make(chan error, count)

	for i := 1; i <= count; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, err := prog.Run(i)
			if err != nil {
				errs <- err
				return
			}
			if out != int64(i*2) {
				errs <- errors.New("unexpected concurrent result")
			}
		}()
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Error(err)
	}
}

func TestRunCyclicTableReturnsError(t *testing.T) {
	prog, err := NewRuntime().Compile(`
		local value = {}
		value.self = value
		return value
	`)
	if err != nil {
		t.Fatalf("Compile() error = %v, want nil", err)
	}

	_, err = prog.Run(nil)
	if err == nil {
		t.Fatal("Run() with cyclic table: expected error, got nil")
	}
	if !errors.Is(err, funcstore.ErrRuntime) {
		t.Errorf("Run() error = %v, want ErrRuntime", err)
	}
}

func TestInterrupt(t *testing.T) {
	prog, err := NewRuntime().Compile("while true do end")
	if err != nil {
		t.Fatalf("Compile() error = %v, want nil", err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := prog.Run(nil)
		done <- err
	}()

	time.Sleep(100 * time.Millisecond)
	interruptible, ok := prog.(interface{ Interrupt() })
	if !ok {
		t.Fatal("program does not implement Interrupt()")
	}
	interruptible.Interrupt()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Run() after Interrupt() error = nil, want error")
		}
		if !errors.Is(err, funcstore.ErrRuntime) {
			t.Errorf("Run() error = %v, want ErrRuntime", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run() did not stop after Interrupt()")
	}
}
