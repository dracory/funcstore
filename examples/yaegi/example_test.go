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

func TestExecuteYaegiFunction(t *testing.T) {
	result, err := executeYaegiFunction()
	if err != nil {
		t.Fatalf("executeYaegiFunction() error = %v, want nil", err)
	}

	want := map[string]any{
		"message": "hello world",
		"doubled": 42,
		"scores":  []int{1, 2, 3},
	}
	if !reflect.DeepEqual(result, want) {
		t.Errorf("executeYaegiFunction() = %#v, want %#v", result, want)
	}
}
