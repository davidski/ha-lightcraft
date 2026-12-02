package main

import "testing"

import tea "github.com/charmbracelet/bubbletea"

func TestColorEditLeavesCatalogView(t *testing.T) {
	bundle := Bundle{Files: map[ConfigKind]Config{Colors: {Kind: Colors, Data: map[string]any{
		"orange": map[string]any{"name": "Orange", "x": .6, "y": .3},
	}}}}
	model := statusModel{bundle: bundle, colorView: true}
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	result := updated.(statusModel)
	if result.colorView || result.prompt != "color" || result.pending != "orange" {
		t.Fatalf("edit did not enter color form: view=%v prompt=%q pending=%q", result.colorView, result.prompt, result.pending)
	}
}

func TestColorCatalogIsDraftOnly(t *testing.T) {
	bundle := Bundle{Files: map[ConfigKind]Config{Colors: {Kind: Colors, Data: map[string]any{
		"orange": map[string]any{"name": "Orange", "x": .6, "y": .3},
	}}}}
	if _, ok := materializeNativeBundle(bundle).Files[Colors]; ok {
		t.Fatal("color catalog leaked into native bundle")
	}
}

func TestSequencesUsingColor(t *testing.T) {
	bundle := Bundle{Files: map[ConfigKind]Config{Colors: {Kind: Colors, Data: map[string]any{
		"red":  map[string]any{"name": "Red", "x": .64, "y": .33},
		"blue": map[string]any{"name": "Blue", "x": .15, "y": .06},
	}}}}
	step := func(name string) []ColorStep {
		return []ColorStep{{Name: name, XY: []float64{.64, .33}, Brightness: 100, Hold: 1}}
	}
	var err error
	for _, s := range []ColorSequence{{ID: "b_loop", Name: "B", Steps: step(" RED ")}, {ID: "a_loop", Name: "A", Steps: append(step("Red"), step("red")...)}, {ID: "c_renamed", Name: "C", Steps: step("Old crimson")}} {
		if bundle, err = saveColorSequence(bundle, s); err != nil {
			t.Fatal(err)
		}
	}
	var ids []string
	for _, s := range sequencesUsingColor(bundle, "red") {
		ids = append(ids, s.ID)
	}
	if len(ids) != 3 || ids[0] != "a_loop" || ids[1] != "b_loop" || ids[2] != "c_renamed" {
		t.Fatalf("red used by %v, want [a_loop b_loop c_renamed] once each, sorted (c_renamed via XY)", ids)
	}
	if used := sequencesUsingColor(bundle, "blue"); len(used) != 0 {
		t.Fatalf("blue used by %v", used)
	}
}
