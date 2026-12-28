package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCLIStatusUserGroup(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{
		"DRIVE_DATA_DIR":     dir,
		"DRIVE_CLI_PASSWORD": "password-cli-panjang",
	}
	getenv := func(k string) string { return env[k] }
	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := runCLI(args, &out, &errBuf, strings.NewReader(""), getenv)
		return code, out.String(), errBuf.String()
	}

	if code, out, _ := run("--help"); code != 0 ||
		!strings.Contains(out, "admin <command>") {
		t.Fatalf("help: %d %q", code, out)
	}
	if code, out, errOut := run("admin", "user:add", "andi", "--admin"); code != 0 {
		t.Fatalf("user:add: %d %q %q", code, out, errOut)
	}
	if code, out, _ := run("admin", "status", "--json"); code != 0 ||
		!strings.Contains(out, `"users": 1`) {
		t.Fatalf("status: %d %q", code, out)
	}
	if code, out, _ := run("admin", "user:list"); code != 0 ||
		!strings.Contains(out, "andi") || strings.Contains(out, "$2") {
		t.Fatalf("user:list: %d %q", code, out)
	}

	if code, _, errOut := run("admin", "user:disable", "andi"); code == 0 ||
		!strings.Contains(errOut, "last active admin") {
		t.Fatalf("disable last admin: %d %q", code, errOut)
	}
	if code, _, errOut := run("admin", "group:add", "Tim"); code != 0 {
		t.Fatalf("group:add: %d %q", code, errOut)
	}
	if code, out, _ := run("admin", "group:list"); code != 0 ||
		!strings.Contains(out, "Tim") {
		t.Fatalf("group:list: %d %q", code, out)
	}
	if code, out, _ := run("admin", "maintenance:info"); code != 0 ||
		!strings.Contains(out, "integrity: ok") {
		t.Fatalf("maintenance:info: %d %q", code, out)
	}
	if code, out, _ := run("admin", "setupchecks", "--json"); code != 0 ||
		!strings.Contains(out, "checks") {
		t.Fatalf("setupchecks: %d %q", code, out)
	}
}
