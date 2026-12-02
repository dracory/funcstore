// Package lua provides an optional Lua runtime for funcstore.
//
// This runtime is experimental while modernc.org/lua is at v0.x.
//
// The runtime is backed by modernc.org/lua, a pure Go implementation of the
// reference Lua interpreter. Function sources are Lua chunks. The input value
// is available as the global variable `input`, and returned values become the
// invocation result.
//
// For safety, system-related standard libraries are removed before user code
// runs: os, io, package, require, debug, load, loadfile, and dofile. The
// remaining standard libraries include string, table, math, utf8, and
// coroutine. This reduces the attack surface, but Lua functions should still
// be treated carefully: there is currently no memory-limit enforcement.
package lua

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/dracory/funcstore"
	moderncnlua "modernc.org/lua"
)

// RuntimeName is the identifier used in funcstore function records.
const RuntimeName = "lua"

// luaRuntime implements funcstore.Runtime using modernc.org/lua.
type luaRuntime struct{}

// NewRuntime creates a sandboxed Lua runtime.
func NewRuntime() funcstore.Runtime {
	return &luaRuntime{}
}

func (r *luaRuntime) Name() string {
	return RuntimeName
}

func (r *luaRuntime) Compile(source string) (funcstore.Program, error) {
	vm, err := moderncnlua.NewVM()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", funcstore.ErrRuntime, err)
	}
	defer func() { _ = vm.Close() }()

	fn, err := loadUserFunction(vm, source)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", funcstore.ErrRuntime, err)
	}
	defer fn.Free()

	return &luaProgram{
		source: source,
		vms:    map[*moderncnlua.VM]struct{}{},
	}, nil
}

// luaProgram is safe for concurrent Run calls because every run receives its
// own Lua VM. The active VMs are tracked so Interrupt can stop them.
type luaProgram struct {
	source string
	mu     sync.Mutex
	vms    map[*moderncnlua.VM]struct{}
}

func (p *luaProgram) Run(input any) (any, error) {
	vm, err := moderncnlua.NewVM()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", funcstore.ErrRuntime, err)
	}

	p.trackVM(vm)
	defer func() {
		_ = vm.Close()
		p.untrackVM(vm)
	}()

	encoder, err := newResultEncoder(vm)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", funcstore.ErrRuntime, err)
	}
	defer encoder.Free()

	fn, err := loadUserFunction(vm, p.source)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", funcstore.ErrRuntime, err)
	}
	defer fn.Free()

	if err := applySandbox(vm); err != nil {
		return nil, fmt.Errorf("%w: %w", funcstore.ErrRuntime, err)
	}

	if err := vm.SetGlobal("input", input); err != nil {
		return nil, fmt.Errorf("%w: failed to bind input: %w", funcstore.ErrRuntime, err)
	}

	results, err := fn.Call()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", funcstore.ErrRuntime, err)
	}
	defer freeValues(results)

	if len(results) == 0 {
		return nil, nil
	}

	decoded := make([]any, len(results))
	for i, value := range results {
		encodedResults, err := encoder.Call(value)
		if err != nil {
			return nil, fmt.Errorf("%w: result encoding failed: %w", funcstore.ErrRuntime, err)
		}
		if len(encodedResults) != 1 {
			return nil, fmt.Errorf("%w: result encoder returned %d values", funcstore.ErrRuntime, len(encodedResults))
		}
		encoded, ok := encodedResults[0].(string)
		if !ok {
			return nil, fmt.Errorf("%w: result encoder returned %T instead of string", funcstore.ErrRuntime, encodedResults[0])
		}

		decoded[i], err = decodeJSONValue(encoded)
		if err != nil {
			return nil, fmt.Errorf("%w: result decoding failed: %w", funcstore.ErrRuntime, err)
		}
	}

	if len(decoded) == 1 {
		return decoded[0], nil
	}
	return decoded, nil
}

// Interrupt stops all currently executing Run calls. It is safe to call from
// another goroutine; funcstore uses it when a function exceeds its timeout.
func (p *luaProgram) Interrupt() {
	p.mu.Lock()
	vms := make([]*moderncnlua.VM, 0, len(p.vms))
	for vm := range p.vms {
		vms = append(vms, vm)
	}
	p.mu.Unlock()

	for _, vm := range vms {
		vm.Interrupt()
	}
}

func (p *luaProgram) trackVM(vm *moderncnlua.VM) {
	p.mu.Lock()
	p.vms[vm] = struct{}{}
	p.mu.Unlock()
}

func (p *luaProgram) untrackVM(vm *moderncnlua.VM) {
	p.mu.Lock()
	delete(p.vms, vm)
	p.mu.Unlock()
}

func freeValues(values []any) {
	for _, value := range values {
		if v, ok := value.(*moderncnlua.Value); ok {
			v.Free()
		}
	}
}

// loadUserFunction compiles source without executing it. Lua's load function
// accepts the source as data, unlike source concatenation, so user code cannot
// escape a wrapper function and execute during compilation.
func loadUserFunction(vm *moderncnlua.VM, source string) (*moderncnlua.Value, error) {
	if strings.HasPrefix(source, "\x1bLua") {
		return nil, errors.New("binary Lua chunks are not supported")
	}

	results, err := vm.Call("load", source)
	if err != nil {
		return nil, err
	}
	if len(results) == 0 || results[0] == nil {
		message := "invalid Lua source"
		if len(results) > 1 {
			if s, ok := results[1].(string); ok {
				message = s
			}
		}
		return nil, errors.New(message)
	}

	fn, ok := results[0].(*moderncnlua.Value)
	if !ok {
		return nil, fmt.Errorf("load returned %T instead of a function", results[0])
	}
	return fn, nil
}

func applySandbox(vm *moderncnlua.VM) error {
	for _, name := range []string{
		"os",
		"io",
		"package",
		"require",
		"debug",
		"load",
		"loadstring",
		"loadfile",
		"dofile",
	} {
		if err := vm.SetGlobal(name, nil); err != nil {
			return fmt.Errorf("sandbox global %q: %w", name, err)
		}
	}
	return nil
}

// newResultEncoder installs a private JSON encoder in the VM. The encoder is
// kept as a registry-backed value rather than a global, so user code cannot
// replace it. Lua tables have no distinction between empty arrays and empty
// objects; empty tables are encoded as arrays.
func newResultEncoder(vm *moderncnlua.VM) (*moderncnlua.Value, error) {
	results, err := vm.Eval(resultEncoderSource)
	if err != nil {
		return nil, err
	}
	if len(results) != 1 {
		return nil, fmt.Errorf("result encoder produced %d values", len(results))
	}
	encoder, ok := results[0].(*moderncnlua.Value)
	if !ok {
		return nil, fmt.Errorf("result encoder produced %T instead of a function", results[0])
	}
	return encoder, nil
}

func decodeJSONValue(encoded string) (any, error) {
	decoder := json.NewDecoder(strings.NewReader(encoded))
	decoder.UseNumber()

	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	return normalizeJSONNumbers(value), nil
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

const resultEncoderSource = `
local type = type
local tostring = tostring
local next = next
local error = error
local string_byte = string.byte
local string_format = string.format
local string_gsub = string.gsub
local table_concat = table.concat
local math_huge = math.huge
local math_type = math.type

local function encode_string(value)
	return '"' .. string_gsub(value, '[\\"%c]', function(c)
		if c == '\"' then
			return '\\"'
		elseif c == '\\' then
			return '\\\\'
		elseif c == '\b' then
			return '\\b'
		elseif c == '\f' then
			return '\\f'
		elseif c == '\n' then
			return '\\n'
		elseif c == '\r' then
			return '\\r'
		elseif c == '\t' then
			return '\\t'
		end
		return string_format('\\u%04x', string_byte(c))
	end) .. '"'
end

local function encode_number(value)
	if value ~= value or value == math_huge or value == -math_huge then
		error('cannot encode non-finite number', 0)
	end
	if math_type and math_type(value) == 'integer' then
		return string_format('%d', value)
	end
	return string_format('%.17g', value)
end

local function encode_value(value, seen)
	local value_type = type(value)
	if value_type == 'nil' then
		return 'null'
	elseif value_type == 'boolean' then
		return tostring(value)
	elseif value_type == 'number' then
		return encode_number(value)
	elseif value_type == 'string' then
		return encode_string(value)
	elseif value_type ~= 'table' then
		error('cannot encode ' .. value_type .. ' result', 0)
	end

	if seen[value] then
		error('cannot encode cyclic table', 0)
	end
	seen[value] = true

	local key_count = 0
	local max_index = 0
	local array_keys = true
	for key, _ in next, value do
		key_count = key_count + 1
		if type(key) == 'number' and key >= 1 and key % 1 == 0 then
			if key > max_index then
				max_index = key
			end
		else
			array_keys = false
		end
	end

	if key_count == 0 or (array_keys and max_index == key_count) then
		local parts = {}
		for index = 1, key_count do
			parts[index] = encode_value(value[index], seen)
		end
		seen[value] = nil
		return '[' .. table_concat(parts, ',') .. ']'
	end

	local parts = {}
	for key, item in next, value do
		if type(key) ~= 'string' then
			error('cannot encode table with non-string keys as an object', 0)
		end
		parts[#parts + 1] = encode_string(key) .. ':' .. encode_value(item, seen)
	end
	seen[value] = nil
	return '{' .. table_concat(parts, ',') .. '}'
end

return function(value)
	return encode_value(value, {})
end
`
