package main

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/dracory/funcstore"
	funcphp "github.com/dracory/funcstore/runtimes/php"
	_ "modernc.org/sqlite"
)

// Run demonstrates storing and invoking a PHP function.
func Run() error {
	result, err := executePHPFunction()
	if err != nil {
		return err
	}

	fmt.Printf("PHP result: %v\n", result)
	return nil
}

func executePHPFunction() (map[string]any, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	store, err := funcstore.NewStore(funcstore.StoreOptions{
		DB:                 db,
		Driver:             "sqlite",
		Runtimes:           []funcstore.Runtime{funcphp.NewRuntime()},
		AutomigrateEnabled: true,
	})
	if err != nil {
		return nil, fmt.Errorf("create store: %w", err)
	}

	ctx := context.Background()
	err = store.FunctionCreate(ctx, funcstore.NewFunction().
		SetRuntime(funcphp.RuntimeName).
		SetAlias("hello").
		SetSource(`<?php
			header("X-Runtime: php");
			echo "Hello, " . $_GET["name"] . "!";
		`))
	if err != nil {
		return nil, fmt.Errorf("create function: %w", err)
	}

	output, err := store.FunctionInvoke(ctx, "hello", map[string]any{
		"query": map[string]string{"name": "world"},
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
