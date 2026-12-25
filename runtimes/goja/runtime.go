// Package goja provides an optional JavaScript runtime for funcstore.
package goja

import (
	"fmt"
	"sync"

	engine "github.com/dop251/goja"
	"github.com/dracory/funcstore"
)

// RuntimeName is the identifier used in funcstore function records.
const RuntimeName = "js"

// gojaRuntime implements Runtime using the Goja JavaScript engine (pure Go, ES5.1+).
type gojaRuntime struct{}

// NewRuntime creates a JavaScript runtime backed by Goja.
func NewRuntime() funcstore.Runtime {
	return &gojaRuntime{}
}

func (r *gojaRuntime) Name() string {
	return RuntimeName
}

func (r *gojaRuntime) Compile(source string) (funcstore.Program, error) {
	// Wrap the source in a function body so that return statements are valid.
	// This lets users write "return input * 2" instead of requiring a function wrapper.
	// The closing brace goes on its own line so a trailing "//" comment in the
	// user source cannot comment it out.
	wrapped := "(function() { " + source + "\n})()"

	prog, err := engine.Compile("FaaS", wrapped, false)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", funcstore.ErrRuntime, err)
	}
	return &gojaProgram{program: prog}, nil
}

// gojaProgram implements Program. Each Run creates a fresh VM (no shared state)
// but reuses the pre-compiled bytecode. The VM is tracked while running so
// that Interrupt can stop a runaway script from another goroutine.
type gojaProgram struct {
	program *engine.Program
	mu      sync.Mutex
	vm      *engine.Runtime
}

func (p *gojaProgram) Run(input any) (any, error) {
	vm := engine.New()

	p.mu.Lock()
	p.vm = vm
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.vm = nil
		p.mu.Unlock()
	}()

	// Bind the input as a global variable accessible to the script.
	if err := vm.Set("input", input); err != nil {
		return nil, fmt.Errorf("%w: failed to bind input: %v", funcstore.ErrRuntime, err)
	}

	val, err := vm.RunProgram(p.program)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", funcstore.ErrRuntime, err)
	}

	return exportValue(val), nil
}

// Interrupt stops the currently executing Run, if any. It is safe to call
// from another goroutine; this is how the store enforces timeouts.
func (p *gojaProgram) Interrupt() {
	p.mu.Lock()
	vm := p.vm
	p.mu.Unlock()
	if vm != nil {
		vm.Interrupt(funcstore.ErrTimeout)
	}
}

// exportValue converts a goja.Value to a plain Go value.
func exportValue(v engine.Value) any {
	if v == nil {
		return nil
	}
	return v.Export()
}
