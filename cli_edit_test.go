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
	ok("schedule", "delete", "exterior")
	fails("not found", false, "schedule", "delete", "exterior")
	fails("needs an <id>", true, "schedule", "delete")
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

func TestCLIEditSchedules(t *testing.T) {
	root := t.TempDir()
	draft, _ := draftDirectories(root)
	if err := SaveBundleAtWithReferences(draft, root, testLightingBundle(t), mustFilePaths(t)); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := runEdit("schedule", append(args, "--data", root), &out)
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
	load := func() Bundle {
		t.Helper()
		b, err := LoadDraftBundle(draft, root, mustFilePaths(t))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	// The id is derived from the name; "St. Patrick's Day" must not yield "st__patrick_s_day".
	ok("set", "--name", "St. Patrick's Day", "--sequence", "christmas", "--target", "light.living_room_wled", "--start", "3-17", "--end", "3-17", "--all-day", "--priority", "5")
	a := lightingAssignments(load())["st_patrick_s_day"]
	if a.Name != "St. Patrick's Day" || !a.AllDay || a.Priority != 5 || a.Start != "03-17" || a.Finish != "off" || !a.Enabled {
		t.Fatalf("saved schedule = %#v", a)
	}
	if out := ok("list"); !strings.Contains(out, "st_patrick_s_day\tSt. Patrick's Day\tsequence:christmas\t03-17..03-17\tall day\tenabled=true") || !strings.Contains(out, "exterior\t") {
		t.Fatalf("list = %q", out)
	}
	if out := ok("show", "st_patrick_s_day"); !strings.Contains(out, "targets\tlight.living_room_wled") || !strings.Contains(out, "priority\t5") {
		t.Fatalf("show = %q", out)
	}

	// Updating keeps unspecified fields; --disabled toggles; --id is the same as the positional id.
	ok("set", "--id", "st_patrick_s_day", "--disabled", "--on", "18:00", "--all-day=false", "--off", "23:00")
	a = lightingAssignments(load())["st_patrick_s_day"]
	if a.Enabled || a.AllDay || a.On != "18:00" || a.Sequence != "christmas" || len(a.Targets) != 1 {
		t.Fatalf("updated schedule = %#v", a)
	}
	ok("set", "--name", "Party", "--sequence", "christmas", "--target", "light.living_room_wled", "--start", "2027-1-1", "--end", "2027-1-2", "--id", "new_year")

	fails("already exists", false, "set", "--name", "Exterior", "--start", "12-01", "--end", "12-31")
	fails("a new schedule needs", true, "set", "fresh")
	fails("conflicts with --id", true, "set", "a", "--id", "b")
	fails("--enabled and --disabled conflict", true, "set", "exterior", "--enabled", "--disabled")
	fails("needs an <id>", true, "show")
	fails("must use lowercase", false, "set", "Bad__id", "--name", "Bad", "--sequence", "christmas", "--target", "light.x", "--start", "5-1", "--end", "5-2")
	fails("priority must be", false, "set", "exterior", "--priority", "101")
	fails("is missing", false, "set", "exterior", "--sequence", "nope")
	fails("not found", false, "show", "nope")

	ok("delete", "st_patrick_s_day")
	b := load()
	for _, ref := range []ConfigRef{{Scripts, assignmentPrefix + "st_patrick_s_day"}, {Helpers, assignmentPrefix + "st_patrick_s_day"}} {
		if _, found := bundleEntries(b)[ref]; found {
			t.Fatalf("%v not deleted", ref)
		}
	}
	if err := ValidateBundle(b); err != nil || len(lightingAssignments(b)) != 3 {
		t.Fatalf("after delete: %v, %d schedules", err, len(lightingAssignments(b)))
	}
	fails("not found", false, "delete", "st_patrick_s_day")
	for _, id := range []string{"exterior", "living_room", "new_year"} {
		ok("delete", id)
	}
	if b := load(); len(lightingAssignments(b)) != 0 || bundleEntries(b)[ConfigRef{Automations, lightingControllerID}] != nil {
		t.Fatalf("controller kept after the last schedule was deleted")
	}
}

func TestIDsAreValidHASlugs(t *testing.T) {
	for name, want := range map[string]string{"St. Patrick's Day": "st_patrick_s_day", "  --Red!! ": "red", "A  B": "a_b", "3 Blue": "3_blue"} {
		if got := colorID(name); got != want {
			t.Errorf("colorID(%q) = %q, want %q", name, got, want)
		}
	}
	for _, id := range []string{"st__patrick", "_x", "x_", "9x", "X", ""} {
		if entityName.MatchString(id) {
			t.Errorf("entityName accepts %q", id)
		}
		if _, err := upsertColor(Bundle{}, id, ColorDefinition{Name: "N", X: .3, Y: .3}); err == nil && id != "9x" {
			t.Errorf("upsertColor accepts %q", id)
		}
		if id == "9x" {
			continue
		}
		seq := testColorSequence()
		seq.ID = id
		if err := seq.Validate(); err == nil {
			t.Errorf("sequence accepts id %q", id)
		}
		a := testLightingAssignment()
		a.ID = id
		if err := a.Validate(); err == nil {
			t.Errorf("schedule accepts id %q", id)
		}
	}
}
