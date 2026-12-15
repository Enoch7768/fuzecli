package main

import (
	"testing"
)

func TestRunVersion(t *testing.T) {
	if err := run([]string{"version"}); err != nil {
		t.Fatalf("version command failed: %v", err)
	}
}

func TestRunHelp(t *testing.T) {
	if err := run([]string{"help"}); err != nil {
		t.Fatalf("help command failed: %v", err)
	}
}

func TestRunDebugRejectsUnknownOptions(t *testing.T) {
	if err := run([]string{"debug", "--not-a-real-option"}); err == nil {
		t.Fatal("expected unknown debug option error")
	}
}

func TestRunDebugHelp(t *testing.T) {
	if err := run([]string{"debug", "--help"}); err != nil {
		t.Fatalf("debug help failed: %v", err)
	}
}

func TestRunUnknownCommand(t *testing.T) {
	if err := run([]string{"definitely-not-a-command"}); err == nil {
		t.Fatal("expected unknown command error")
	}
}
