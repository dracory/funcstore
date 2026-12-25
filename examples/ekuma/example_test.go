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

func TestExecuteEkumaFunction(t *testing.T) {
	result, err := executeEkumaFunction()
	if err != nil {
		t.Fatalf("executeEkumaFunction() error = %v, want nil", err)
	}

	want := map[string]any{
		"message": "hello world",
		"doubled": int64(42),
		"scores":  []any{int64(1), int64(2), int64(3)},
	}
	if !reflect.DeepEqual(result, want) {
		t.Errorf("executeEkumaFunction() = %#v, want %#v", result, want)
	}
}
