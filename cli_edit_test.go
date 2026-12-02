package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestCLIEditColorsAndSequences(t *testing.T) {
	root := t.TempDir()
	draft, _ := draftDirectories(root)
	if err := SaveBundleAtWithReferences(draft, root, testLightingBundle(t), mustFilePaths(t)); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := runEdit(args[0], append(args[1:], "--data", root), &out)
		return out.String(), err
	}
	ok := func(args ...string) string {
		t.Helper()
		out, err := run(args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out
	}
	fails := func(want string, usage bool, args ...string) {
		t.Helper()
		_, err := run(args...)
		if err == nil || !strings.Contains(err.Error(), want) || errors.Is(err, errUsage) != usage {
			t.Fatalf("%v: err = %v, want %q (usage=%t)", args, err, want, usage)
		}
	}

	ok("color", "set", "red", "--name", "Red", "--x", "0.64", "--y", "0.33")
	ok("color", "set", "green", "--name", "Green", "--x", "0.3", "--y", "0.6")
	ok("color", "set", "blue", "--name", "Blue", "--x", "0.15", "--y", "0.06")
	ok("color", "set", "blue", "--name", "Deep blue", "--x", "0.16", "--y", "0.07") // update
	if out := ok("color", "list"); !strings.Contains(out, "blue\tDeep blue\t0.16\t0.07") || !strings.Contains(out, "red\tRed") {
		t.Fatalf("color list = %q", out)
	}
	fails("color set needs", true, "color", "set", "x", "--name", "X")
	fails("invalid color", false, "color", "set", "bad", "--name", "Bad", "--x", "0.9", "--y", "0.9")

	ok("sequence", "set", "party", "--name", "Party", "--repeat", "--step", "red:200:5:1", "--step", "blue:100:4:0.5")
	out := ok("sequence", "show", "party")
	if !strings.Contains(out, "repeat=true") || strings.Index(out, "Red") > strings.Index(out, "Deep blue") || !strings.Contains(out, "brightness=100") {
		t.Fatalf("sequence show = %q", out)
	}
	if out := ok("sequence", "list"); !strings.Contains(out, "party\tParty\trepeat=true\tsteps=2") || !strings.Contains(out, "christmas") {
		t.Fatalf("sequence list = %q", out)
	}
	fails("unknown color", true, "sequence", "set", "p", "--name", "P", "--step", "nope:100:5:1")
	fails("brightness", true, "sequence", "set", "p", "--name", "P", "--step", "red:abc:5:1")
	fails("must be color_id", true, "sequence", "set", "p", "--name", "P", "--step", "red:100")
	fails("brightness 1–255", false, "sequence", "set", "p", "--name", "P", "--step", "red:300:5:1")
	fails("needs an <id>", true, "sequence", "show")

	fails("used by sequence", false, "color", "delete", "blue")
	fails("used by schedule", false, "sequence", "delete", "christmas")
	ok("sequence", "delete", "party")
	ok("color", "delete", "blue")
	fails("not found", false, "color", "delete", "blue")
	if out := ok("color", "list"); strings.Contains(out, "blue") {
		t.Fatalf("blue not deleted: %q", out)
	}
}

func mustFilePaths(t *testing.T) map[ConfigKind][]string {
	t.Helper()
	paths, err := configuredFilePaths()
	if err != nil {
		t.Fatal(err)
	}
	return paths
}
