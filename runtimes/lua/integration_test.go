package lua

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/dracory/funcstore"
	_ "modernc.org/sqlite"
)

func TestStoreInvokeLuaFunction(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("sql.Open() error = %v, want nil", err)
	}
	defer db.Close()

	store, err := funcstore.NewStore(funcstore.StoreOptions{
		DB:                 db,
		Driver:             "sqlite",
		Runtimes:           []funcstore.Runtime{NewRuntime()},
		AutomigrateEnabled: true,
	})
	if err != nil {
		t.Fatalf("NewStore() error = %v, want nil", err)
	}

	ctx := context.Background()
	err = store.FunctionCreate(ctx, funcstore.NewFunction().
		SetRuntime(RuntimeName).
		SetSource("return input.x * 2").
		SetAlias("double"))
	if err != nil {
		t.Fatalf("FunctionCreate() error = %v, want nil", err)
	}

	out, err := store.FunctionInvoke(ctx, "double", map[string]any{"x": 21})
	if err != nil {
		t.Fatalf("FunctionInvoke() error = %v, want nil", err)
	}
	if out != int64(42) {
		t.Errorf("FunctionInvoke() = %#v (%T), want int64(42)", out, out)
	}
}

func TestStoreInterruptsLuaFunctionOnTimeout(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("sql.Open() error = %v, want nil", err)
	}
	defer db.Close()

	store, err := funcstore.NewStore(funcstore.StoreOptions{
		DB:                 db,
		Driver:             "sqlite",
		Runtimes:           []funcstore.Runtime{NewRuntime()},
		AutomigrateEnabled: true,
	})
	if err != nil {
		t.Fatalf("NewStore() error = %v, want nil", err)
	}

	ctx := context.Background()
	err = store.FunctionCreate(ctx, funcstore.NewFunction().
		SetRuntime(RuntimeName).
		SetSource("while true do end").
		SetTimeoutMs(50).
		SetAlias("infinite"))
	if err != nil {
		t.Fatalf("FunctionCreate() error = %v, want nil", err)
	}

	_, err = store.FunctionInvoke(ctx, "infinite", nil)
	if !errors.Is(err, funcstore.ErrTimeout) {
		t.Fatalf("FunctionInvoke() error = %v, want ErrTimeout", err)
	}
}
