// Command bundle-corpus is the cross-implementation fixture corpus for
// `APP-CONVENTION-FILE-BUNDLE`'s name: it emits the shared manifest, computes
// this stack's side of it, and reconciles two sides.
//
// # The three verbs, and why there are three and not two
//
//	bundle-corpus -manifest corpus.json      # the shared document — NO values
//	bundle-corpus -results go.json           # OUR side, computed independently
//	bundle-corpus -reconcile go.json rs.json # what two sides agree on
//
// **The separation is the discipline, not ergonomics.** There is deliberately
// no verb that computes and reconciles in one step, because a case is
// `agreed` only when two INDEPENDENT computations match, and a tool that
// produced both sides would be one oracle measuring itself. `-reconcile`
// takes two files and can mark nothing agreed from one.
//
// # What is settled today and what waits
//
// Run `-reconcile` against a second implementation's results and the
// RELATIONS and REFUSALS settle immediately — those are the convention's
// naming rules (a redundant `directory` does not change a name, deletion
// history does not, an executable flag does) and they do not depend on any
// blob value. The ABSOLUTE pins report `pending` until
// `EXTENSION-CONTENT` v3.9 lands, because the cutover moves every blob hash
// once and arch's instruction is that the corpus computes in that shape from
// the start so nothing it pins is computed twice.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"entity-workbench-go/entitysdk/filebundle/internal/corpus"
)

func main() {
	manifestOut := flag.String("manifest", "", "write the shared manifest (carries no values) to this path")
	resultsOut := flag.String("results", "", "compute this stack's side and write it to this path")
	impl := flag.String("impl", "entity-workbench-go", "this implementation's name, recorded in the results")
	reconcile := flag.Bool("reconcile", false, "reconcile two results files given as arguments")
	flag.Parse()

	if err := run(*manifestOut, *resultsOut, *impl, *reconcile, flag.Args()); err != nil {
		fmt.Fprintf(os.Stderr, "bundle-corpus: %v\n", err)
		os.Exit(1)
	}
}

func run(manifestOut, resultsOut, impl string, reconcile bool, args []string) error {
	switch {
	case reconcile:
		if len(args) != 2 {
			return fmt.Errorf("-reconcile needs exactly two results files, got %d — "+
				"a case is agreed only when two independent computations match, so there "+
				"is no one-file form of this verb", len(args))
		}
		return doReconcile(args[0], args[1])

	case manifestOut != "":
		m := corpus.NewManifest()
		if err := writeJSON(manifestOut, m); err != nil {
			return err
		}
		fmt.Printf("manifest → %s\n", manifestOut)
		fmt.Printf("  %d blob boundary cases · %d bundle cases · %d relations · %d refusal cases\n",
			len(m.Blobs), len(m.Bundles), len(m.Relations), len(m.Refusals))
		fmt.Printf("  blob shape: %s\n", m.BlobShape)
		fmt.Printf("  ⛔ it carries no computed value, and a gate enforces that\n")
		return nil

	case resultsOut != "":
		res, err := corpus.Compute(impl)
		if err != nil {
			return err
		}
		if err := writeJSON(resultsOut, res); err != nil {
			return err
		}
		report(res, resultsOut)
		return nil
	}

	flag.Usage()
	return fmt.Errorf("pick one of -manifest, -results or -reconcile")
}

func report(res corpus.Results, path string) {
	fmt.Printf("results (%s) → %s\n", res.Implementation, path)

	var hold, miss int
	for _, r := range res.Relations {
		if r.Holds() {
			hold++
		} else {
			miss++
			fmt.Printf("  ⛔ relation %s: computed equal=%v, convention requires %v — %s\n",
				r.ID, r.Equal, r.Want, r.Note)
		}
	}
	for _, x := range res.Refusals {
		if x.Holds() {
			hold++
		} else {
			miss++
			fmt.Printf("  ⛔ refusal %s: named %v, want %v\n", x.ID, x.Got, x.Want)
		}
	}

	var pending int
	for _, a := range append(append([]corpus.AbsoluteResult{}, res.BlobHashes...),
		res.BundleNames...) {
		if a.Status != corpus.Computed {
			pending++
		}
	}

	fmt.Printf("  %d claim(s) computed and holding on our side, %d not holding\n", hold, miss)
	if available, why := corpus.BlobsAvailable(); !available {
		fmt.Printf("  %d absolute pin(s) PENDING — %s\n", pending, why)
	}
	fmt.Printf("\n⚠ Nothing here is agreed. Hand this file to a second implementation and run\n")
	fmt.Printf("  `-reconcile %s theirs.json`; a value we computed and they confirmed is\n", path)
	fmt.Printf("  cohort consistency, not convergence.\n")
}

func doReconcile(pathA, pathB string) error {
	var a, b corpus.Results
	if err := readJSON(pathA, &a); err != nil {
		return err
	}
	if err := readJSON(pathB, &b); err != nil {
		return err
	}
	lines, ok := corpus.Reconcile(a, b)
	fmt.Printf("reconcile %s (%s) × %s (%s)\n\n", pathA, a.Implementation, pathB, b.Implementation)
	for _, l := range lines {
		fmt.Printf("  %s\n", l)
	}
	if !ok {
		return fmt.Errorf("the two sides do not fully agree; every disagreement is above with " +
			"both values")
	}
	fmt.Printf("\nall comparable claims agreed.\n")
	return nil
}

func writeJSON(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

func readJSON(path string, v any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}
