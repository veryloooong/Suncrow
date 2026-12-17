package main

import (
	"testing"

	"github.com/LCUstiEcho/suncrow/sandbox"
)

func TestBuildBackendValidatesTaskSubnetConfig(t *testing.T) {
	t.Setenv(sandbox.EnvRunnerBackend, sandbox.BackendDocker)

	t.Setenv(sandbox.EnvTaskSubnetPool, "10.200.0.0/24")
	t.Setenv(sandbox.EnvTaskSubnetBits, "30")
	if _, err := buildBackend(); err == nil {
		t.Fatal("buildBackend accepted /30 task subnets")
	}

	t.Setenv(sandbox.EnvTaskSubnetBits, "not-a-number")
	if _, err := buildBackend(); err == nil {
		t.Fatal("buildBackend accepted a non-numeric subnet size")
	}

	t.Setenv(sandbox.EnvTaskSubnetBits, "0")
	if _, err := buildBackend(); err == nil {
		t.Fatal("buildBackend accepted a zero subnet size")
	}

	t.Setenv(sandbox.EnvTaskSubnetBits, "29")
	if _, err := buildBackend(); err != nil {
		t.Fatalf("buildBackend rejected valid task subnet config: %v", err)
	}

	t.Setenv(sandbox.EnvTaskSubnetPool, "off")
	t.Setenv(sandbox.EnvTaskSubnetBits, "not-a-number")
	if _, err := buildBackend(); err != nil {
		t.Fatalf("buildBackend rejected pool=off with unused bits: %v", err)
	}
}
