// Command essence-reserve-replay compares recorded EssenceReserve decisions
// with the current rules without starting MaaFramework or interacting with a game.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reservelog"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, out, diagnostics io.Writer) error {
	flags := flag.NewFlagSet("essence-reserve-replay", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	flags.Usage = func() {
		fmt.Fprintln(diagnostics, "Usage: essence-reserve-replay [options] go-service.log | export.zip | export-part01.zip ...")
		flags.PrintDefaults()
	}
	latest := flags.String("latest", "", "latest success, failed (including interrupted), or interrupted; default: last run in log order")
	id := flags.String("run", "", "select one run_id instead of --latest")
	group := flags.Int("group", 0, "show observations and decisions for this absolute 1-based group, including on resumed runs (default: run summary)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *group < 0 || (*id != "" && *latest != "") {
		return errors.New("use a positive group number and at most one of --latest and --run")
	}
	switch *latest {
	case "", reservelog.Success, reservelog.Failed, reservelog.Interrupted:
	default:
		return fmt.Errorf("unknown --latest status %q", *latest)
	}
	paths, err := orderedPaths(flags.Args())
	if err != nil {
		return err
	}
	// Choose by log order first, then stream only the selected run through
	// the rules. This bounds memory even when the file spans many sessions.
	if *id == "" {
		*id, err = selectRun(paths, *latest, diagnostics)
		if err != nil {
			return err
		}
	}
	fmt.Fprintf(out, "run_id=%s\n", *id)
	p := &replay{out: out, group: *group}
	err = readLogs(paths, func(r reservelog.Record, err error) error {
		if r.RunID != *id {
			return nil
		}
		if err != nil {
			return err
		}
		return p.accept(r)
	})
	if err != nil {
		return fmt.Errorf("verified through seq=%d: %w", p.seq, err)
	}
	return p.summary()
}

func selectRun(paths []string, latest string, diagnostics io.Writer) (string, error) {
	var selected, last string
	var firstErr error
	err := readLogs(paths, func(r reservelog.Record, err error) error {
		if err != nil && firstErr == nil {
			firstErr = err
		}
		if r.RunID == "" {
			return nil
		}
		last = r.RunID
		if latest == "" || r.Event == latest || (latest == reservelog.Failed && r.Event == reservelog.Interrupted) {
			selected = r.RunID
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if firstErr != nil {
		fmt.Fprintf(diagnostics, "warning: %v\n", firstErr)
	}
	if last == "" {
		return "", errors.New("no versioned EssenceReserve events found in go-service.log")
	}
	if selected == "" {
		return "", fmt.Errorf("no run with terminal status %q; inspect the last available prefix with --run %s", latest, last)
	}
	return selected, nil
}
