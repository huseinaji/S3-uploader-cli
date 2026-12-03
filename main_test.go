package main

import (
	"path/filepath"
	"testing"
)

func TestExecuteHelpDoesNotLoadEnvironment(t *testing.T) {
	for _, helpArg := range []string{"--help", "-h"} {
		t.Run(helpArg, func(t *testing.T) {
			missingEnvFile := filepath.Join(t.TempDir(), "missing.env")
			if err := execute([]string{helpArg, "--env-file", missingEnvFile}); err != nil {
				t.Fatalf("execute() error = %v, want nil", err)
			}
		})
	}
}
