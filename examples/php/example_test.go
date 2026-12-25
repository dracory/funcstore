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

func TestExecutePHPFunction(t *testing.T) {
	result, err := executePHPFunction()
	if err != nil {
		t.Fatalf("executePHPFunction() error = %v, want nil", err)
	}

	want := map[string]any{
		"body": "Hello, world!",
		"headers": map[string]any{
			"Content-Type": "text/html; charset=utf-8",
			"X-Runtime":    "php",
		},
	}
	if !reflect.DeepEqual(result, want) {
		t.Errorf("executePHPFunction() = %#v, want %#v", result, want)
	}
}
