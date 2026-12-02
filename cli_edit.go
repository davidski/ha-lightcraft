package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// errUsage marks command-line mistakes, which exit 2 instead of 1.
var errUsage = errors.New("usage")

func usageErrorf(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{errUsage}, args...)...)
}

// runEdit implements `color` and `sequence` subcommands. They edit the draft
// through the same validate-then-save path as the web editor.
func runEdit(group string, args []string, out io.Writer) error {
	if len(args) == 0 {
		return usageErrorf("%s needs a subcommand: list, %s", group, map[string]string{"color": "set, delete", "sequence": "show, set, delete"}[group])
	}
	action, args := args[0], args[1:]
	var id string
	if action != "list" {
		if len(args) == 0 || strings.HasPrefix(args[0], "-") {
			return usageErrorf("%s %s needs an <id>", group, action)
		}
		id, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet(group+" "+action, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	data := fs.String("data", "data", "root directory containing Lightcraft data")
	name := fs.String("name", "", "display name")
	x, y := fs.Float64("x", 0, "CIE x"), fs.Float64("y", 0, "CIE y")
	repeat := fs.Bool("repeat", false, "loop the sequence")
	var steps stepFlags
	fs.Var(&steps, "step", "color_id:brightness(1-255):hold_s:transition_s")
	if err := fs.Parse(args); err != nil {
		return usageErrorf("%v", err)
	}
	if fs.NArg() > 0 {
		return usageErrorf("unexpected argument %q", fs.Arg(0))
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	filePaths, err := configuredFilePaths()
	if err != nil {
		return err
	}
	draftDir, _ := draftDirectories(*data)
	bundle, err := LoadDraftBundle(draftDir, *data, filePaths)
	if err != nil {
		return err
	}
	printf := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format, a...) }
	var next Bundle
	switch group + " " + action {
	case "color list":
		defs := colorDefinitions(bundle)
		for _, cid := range colorIDs(bundle) {
			printf("%s\t%s\t%g\t%g\n", cid, defs[cid].Name, defs[cid].X, defs[cid].Y)
		}
		return nil
	case "color set":
		if !set["name"] || !set["x"] || !set["y"] {
			return usageErrorf("color set needs --name, --x and --y")
		}
		next, err = upsertColor(bundle, id, ColorDefinition{Name: strings.TrimSpace(*name), X: *x, Y: *y})
	case "color delete":
		// Sequence steps copy a color's name and XY, so match on name.
		if color, ok := colorDefinitions(bundle)[id]; ok {
			for _, s := range colorSequences(bundle) {
				for _, step := range s.Steps {
					if strings.EqualFold(step.Name, color.Name) {
						return fmt.Errorf("color %q is used by sequence %q", id, s.ID)
					}
				}
			}
		}
		next, err = deleteColor(bundle, id)
	case "sequence list":
		seqs := colorSequences(bundle)
		ids := make([]string, 0, len(seqs))
		for sid := range seqs {
			ids = append(ids, sid)
		}
		for _, sid := range sortedStrings(ids) {
			s := seqs[sid]
			printf("%s\t%s\trepeat=%t\tsteps=%d\n", sid, s.Name, s.Repeat, len(s.Steps))
		}
		return nil
	case "sequence show":
		s, ok := colorSequences(bundle)[id]
		if !ok {
			return fmt.Errorf("sequence %q not found", id)
		}
		printf("%s\t%s\trepeat=%t\n", s.ID, s.Name, s.Repeat)
		for i, step := range s.Steps {
			printf("%d\t%s\t%g,%g\tbrightness=%d\thold=%gs\ttransition=%gs\n", i+1, step.Name, step.XY[0], step.XY[1], step.Brightness, step.Hold, step.Transition)
		}
		return nil
	case "sequence set":
		if !set["name"] || len(steps) == 0 {
			return usageErrorf("sequence set needs --name and at least one --step")
		}
		seq := ColorSequence{ID: id, Name: strings.TrimSpace(*name), Repeat: *repeat}
		defs := colorDefinitions(bundle)
		for i, raw := range steps {
			step, perr := parseStep(raw, defs)
			if perr != nil {
				return usageErrorf("--step %d: %v", i+1, perr)
			}
			seq.Steps = append(seq.Steps, step)
		}
		next, err = saveColorSequence(bundle, seq)
	case "sequence delete":
		if _, ok := colorSequences(bundle)[id]; !ok {
			return fmt.Errorf("sequence %q not found", id)
		}
		next, err = deleteColorSequence(bundle, id)
	default:
		return usageErrorf("unknown command %q %q", group, action)
	}
	if err != nil {
		return err
	}
	if err := ValidateBundle(next); err != nil {
		return err
	}
	if err := validateLighting(next); err != nil {
		return err
	}
	if err := SaveBundleAtWithReferences(draftDir, *data, next, filePaths); err != nil {
		return err
	}
	printf("Draft updated (%s %s %s). Publish separately.\n", group, action, id)
	return nil
}

type stepFlags []string

func (s *stepFlags) String() string     { return strings.Join(*s, ",") }
func (s *stepFlags) Set(v string) error { *s = append(*s, v); return nil }

// parseStep reads "color_id:brightness:hold:transition"; name and XY come from the catalog.
func parseStep(raw string, defs map[string]ColorDefinition) (ColorStep, error) {
	parts := strings.Split(raw, ":")
	if len(parts) != 4 {
		return ColorStep{}, fmt.Errorf("%q must be color_id:brightness:hold:transition", raw)
	}
	color, ok := defs[parts[0]]
	if !ok {
		return ColorStep{}, fmt.Errorf("unknown color %q", parts[0])
	}
	brightness, err := strconv.Atoi(parts[1])
	if err != nil {
		return ColorStep{}, fmt.Errorf("brightness %q must be an integer 1-255", parts[1])
	}
	hold, err := strconv.ParseFloat(parts[2], 64)
	if err != nil {
		return ColorStep{}, fmt.Errorf("hold %q must be a number", parts[2])
	}
	transition, err := strconv.ParseFloat(parts[3], 64)
	if err != nil {
		return ColorStep{}, fmt.Errorf("transition %q must be a number", parts[3])
	}
	return ColorStep{Name: color.Name, XY: []float64{color.X, color.Y}, Brightness: brightness, Hold: hold, Transition: transition}, nil
}

func runEditMain(group string, args []string) {
	err := runEdit(group, args, os.Stdout)
	if err == nil {
		return
	}
	fmt.Fprintln(os.Stderr, strings.TrimPrefix(err.Error(), "usage: "))
	if errors.Is(err, errUsage) {
		os.Exit(2)
	}
	os.Exit(1)
}
