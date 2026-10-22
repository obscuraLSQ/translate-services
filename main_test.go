package main

import "testing"

func TestServiceLogName(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "baidu", input: "baidu", want: "baidu-server"},
		{name: "normalizes case and spaces", input: "  DeepLX ", want: "deeplx-server"},
		{name: "empty", input: "", want: "translation-server"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := serviceLogName(tt.input); got != tt.want {
				t.Fatalf("serviceLogName(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
