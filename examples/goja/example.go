package main

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/dracory/funcstore"
	funcgoja "github.com/dracory/funcstore/runtimes/goja"
	_ "modernc.org/sqlite"
)

// Run demonstrates storing and invoking a JavaScript function with Goja.
func Run() error {
	result, err := executeGojaFunction()
	if err != nil {
		return err
	}

	fmt.Printf("Goja result: %v\n", result)
	return nil
}

func executeGojaFunction() (map[string]any, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	store, err := funcstore.NewStore(funcstore.StoreOptions{
		DB:                 db,
		Driver:             "sqlite",
		Runtimes:           []funcstore.Runtime{funcgoja.NewRuntime()},
		AutomigrateEnabled: true,
	})
	if err != nil {
		return nil, fmt.Errorf("create store: %w", err)
	}

	ctx := context.Background()
	err = store.FunctionCreate(ctx, funcstore.NewFunction().
		SetRuntime(funcgoja.RuntimeName).
		SetAlias("greet").
		SetSource(`
			return {
				message: "hello " + input.name,
				doubled: input.value * 2,
				scores: [1, 2, 3],
			}
		`))
	if err != nil {
		return nil, fmt.Errorf("create function: %w", err)
	}

	output, err := store.FunctionInvoke(ctx, "greet", map[string]any{
		"name":  "world",
		"value": 21,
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
