package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"

	"github.com/egoist/mygo/internal/uivet"
)

// runVet runs Go vet on an app, then checks its native UI (internal/uivet).
func runVet(args []string) error {
	return vet(args, os.Stdout, os.Stderr)
}

func vet(args []string, stdout, stderr io.Writer) error {
	flags := newFlags("vet", "[flags] [dir]", "Runs Go vet and checks the app's native UI for mistakes of its model.")
	asJSON := flags.Bool("json", false, "write a JSON report with diagnostics from both checks")
	perf := flags.Bool("perf", false, "report native UI performance findings (PERF01-PERF05) as warnings")
	strict := flags.Bool("strict", false, "fail on native UI performance findings as well as errors (implies -perf)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 1 {
		return fmt.Errorf("vet accepts one app directory")
	}
	dir := "."
	if flags.NArg() == 1 {
		dir = flags.Arg(0)
	}
	opts := uivet.Options{Perf: *perf || *strict}
	if *asJSON {
		return vetJSON(dir, opts, *strict, stdout, stderr)
	}
	cmd := exec.Command("go", "vet", "./...")
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go vet: %w", err)
	}
	var uiErrors, uiFindings int
	if err := uivet.CheckWithOptions(dir, []string{"./..."}, stderr, opts, func(_ string, d uivet.Diagnostic) {
		fmt.Fprintln(stderr, d.String())
		switch d.Kind {
		case uivet.KindError:
			uiErrors++
		case uivet.KindFinding:
			uiFindings++
		}
	}); err != nil {
		return err
	}
	if uiErrors > 0 && *strict && uiFindings > 0 {
		return fmt.Errorf("%d native UI issue(s) and %d performance finding(s)", uiErrors, uiFindings)
	}
	if uiErrors > 0 {
		return fmt.Errorf("%d native UI issue(s)", uiErrors)
	}
	if *strict && uiFindings > 0 {
		return fmt.Errorf("%d native UI performance finding(s)", uiFindings)
	}
	return nil
}

// goVetReport keeps Go's analyzer payloads intact, including suggested
// fixes and related positions. One invocation can print several package
// reports to stdout.
type goVetReport map[string]map[string]json.RawMessage

type vetReport struct {
	SchemaVersion int             `json:"schemaVersion"`
	Go            []goVetReport   `json:"go"`
	NativeUI      []vetDiagnostic `json:"nativeUI"`
}

type vetDiagnostic struct {
	Package string `json:"package"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Message string `json:"message"`
	Code    string `json:"code,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Hint    string `json:"hint,omitempty"`
}

func vetJSON(dir string, opts uivet.Options, strict bool, stdout, stderr io.Writer) error {
	cmd := exec.Command("go", "vet", "-json", "./...")
	cmd.Dir = dir
	cmd.Stderr = stderr
	data, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("go vet: %w", err)
	}
	report := vetReport{SchemaVersion: 1, Go: []goVetReport{}, NativeUI: []vetDiagnostic{}}
	decoder := json.NewDecoder(bytes.NewReader(data))
	for {
		var pkg goVetReport
		if err := decoder.Decode(&pkg); err == io.EOF {
			break
		} else if err != nil {
			return fmt.Errorf("read go vet JSON: %w", err)
		}
		if len(pkg) != 0 {
			report.Go = append(report.Go, pkg)
		}
	}
	var uiErrors, uiFindings int
	if err := uivet.CheckWithOptions(dir, []string{"./..."}, stderr, opts, func(path string, d uivet.Diagnostic) {
		kind := ""
		if opts.Perf {
			kind = d.Kind.String()
		}
		report.NativeUI = append(report.NativeUI, vetDiagnostic{
			Package: path,
			File:    d.Position.Filename,
			Line:    d.Position.Line,
			Column:  d.Position.Column,
			Message: d.Message,
			Code:    d.Code,
			Kind:    kind,
			Hint:    d.Hint,
		})
		switch d.Kind {
		case uivet.KindError:
			uiErrors++
		case uivet.KindFinding:
			uiFindings++
		}
	}); err != nil {
		return err
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		return fmt.Errorf("write vet report: %w", err)
	}
	// go vet -json can succeed even when it emits diagnostics.
	if len(report.Go) != 0 || uiErrors > 0 || (strict && uiFindings > 0) {
		return fmt.Errorf("vet reported diagnostics")
	}
	return nil
}
