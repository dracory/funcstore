package funcstore

import (
	"database/sql"
	"fmt"
	"sync"

	"github.com/dop251/goja"
	_ "modernc.org/sqlite"
)

func initDB() *sql.DB {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		panic(err)
	}
	return db
}

// testGojaRuntime is a test-only JavaScript runtime used by store tests. The
// production Goja runtime lives in runtimes/goja so it remains optional.
type testGojaRuntime struct{}

func newTestGojaRuntime() Runtime {
	return &testGojaRuntime{}
}

func (r *testGojaRuntime) Name() string {
	return "js"
}

func (r *testGojaRuntime) Compile(source string) (Program, error) {
	wrapped := "(function() { " + source + "\n})()"

	prog, err := goja.Compile("FaaS", wrapped, false)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRuntime, err)
	}
	return &testGojaProgram{program: prog}, nil
}

type testGojaProgram struct {
	program *goja.Program
	mu      sync.Mutex
	vm      *goja.Runtime
}

func (p *testGojaProgram) Run(input any) (any, error) {
	vm := goja.New()

	p.mu.Lock()
	p.vm = vm
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.vm = nil
		p.mu.Unlock()
	}()

	if err := vm.Set("input", input); err != nil {
		return nil, fmt.Errorf("%w: failed to bind input: %v", ErrRuntime, err)
	}

	val, err := vm.RunProgram(p.program)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRuntime, err)
	}
	if val == nil {
		return nil, nil
	}
	return val.Export(), nil
}

func (p *testGojaProgram) Interrupt() {
	p.mu.Lock()
	vm := p.vm
	p.mu.Unlock()
	if vm != nil {
		vm.Interrupt(ErrTimeout)
	}
}
