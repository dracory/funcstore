package main

import (
	"reflect"
	"testing"
)

func TestRun(t *testing.T) {
	if err := Run(); err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
}

func TestExecuteWasmFunction(t *testing.T) {
	result, err := executeWasmFunction()
	if err != nil {
		t.Fatalf("executeWasmFunction() error = %v, want nil", err)
	}

	want := map[string]any{
		"input": map[string]any{
			"message": "hello world",
			"value":   int64(21),
		},
	}
	if !reflect.DeepEqual(result, want) {
		t.Errorf("executeWasmFunction() = %#v, want %#v", result, want)
	}
}
