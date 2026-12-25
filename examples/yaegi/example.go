package main

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/dracory/funcstore"
	funcyaegi "github.com/dracory/funcstore/runtimes/yaegi"
	_ "modernc.org/sqlite"
)

// Run demonstrates storing and invoking a Go function with Yaegi.
func Run() error {
	result, err := executeYaegiFunction()
	if err != nil {
		return err
	}

	fmt.Printf("Yaegi result: %v\n", result)
	return nil
}

func executeYaegiFunction() (map[string]any, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	store, err := funcstore.NewStore(funcstore.StoreOptions{
		DB:                 db,
		Driver:             "sqlite",
		Runtimes:           []funcstore.Runtime{funcyaegi.NewRuntime()},
		AutomigrateEnabled: true,
	})
	if err != nil {
		return nil, fmt.Errorf("create store: %w", err)
	}

	ctx := context.Background()
	err = store.FunctionCreate(ctx, funcstore.NewFunction().
		SetRuntime(funcyaegi.RuntimeName).
		SetAlias("greet").
		SetSource(`package main

func faasRun(input map[string]interface{}) interface{} {
	name, _ := input["name"].(string)
	value, _ := input["value"].(int)
	return map[string]interface{}{
		"message": "hello " + name,
		"doubled": value * 2,
		"scores": []int{1, 2, 3},
	}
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
