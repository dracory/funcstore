package main

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"fmt"

	"github.com/dracory/funcstore"
	funcwasm "github.com/dracory/funcstore/runtimes/wasm"
	_ "modernc.org/sqlite"
)

// wrapInputWasm is a small WASI module compiled from testdata/wrap_input.wat.
// It reads one JSON value from stdin and writes {"input":<value>} to stdout.
//
//go:embed testdata/wrap_input.wasm
var wrapInputWasm []byte

// Run demonstrates storing and invoking a WebAssembly function.
func Run() error {
	result, err := executeWasmFunction()
	if err != nil {
		return err
	}

	fmt.Printf("Wasm result: %v\n", result)
	return nil
}

func executeWasmFunction() (map[string]any, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	store, err := funcstore.NewStore(funcstore.StoreOptions{
		DB:                 db,
		Driver:             "sqlite",
		Runtimes:           []funcstore.Runtime{funcwasm.NewRuntime()},
		AutomigrateEnabled: true,
	})
	if err != nil {
		return nil, fmt.Errorf("create store: %w", err)
	}

	ctx := context.Background()
	err = store.FunctionCreate(ctx, funcstore.NewFunction().
		SetRuntime(funcwasm.RuntimeName).
		SetAlias("wrap-input").
		SetSource(base64.StdEncoding.EncodeToString(wrapInputWasm)))
	if err != nil {
		return nil, fmt.Errorf("create function: %w", err)
	}

	output, err := store.FunctionInvoke(ctx, "wrap-input", map[string]any{
		"message": "hello world",
		"value":   21,
	})
	if err != nil {
		return nil, fmt.Errorf("invoke function: %w", err)
	}

	result, ok := output.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("unexpected result type %T", output)
	}
	return result, nil
}
