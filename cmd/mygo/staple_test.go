package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"testing"
	"time"
)

func TestStapleRetrying(t *testing.T) {
	network := errors.New("xcrun stapler staple A.app: exit status 68\nError Domain=NSURLErrorDomain Code=-1005 \"The network connection was lost.\"\nCloudKit's response is inconsistent with expections: (null)")
	last := errors.New(network.Error() + "\nlast attempt's complete output")
	ticket := errors.New("xcrun stapler staple A.app: exit status 65\nCould not find ticket for this application")
	tests := []struct {
		name   string
		errors []error
		waits  []time.Duration
	}{
		{"first success", []error{nil}, nil},
		{"network then success", []error{network, nil}, []time.Duration{2 * time.Second}},
		{"five network failures", []error{network, network, network, network, last}, []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}},
		{"network then ticket failure", []error{network, ticket}, []time.Duration{2 * time.Second}},
		{"ticket failure", []error{ticket}, nil},
	}
	for _, output := range []string{
		"exit status 68",
		"CloudKit's response is inconsistent with expections: (null)",
		"Error Domain=NSURLErrorDomain Code=-10050",
		"Error Domain=NSURLErrorDomain Code=-1005.0",
		"Error Domain=NSURLErrorDomain Code=-1005e1",
		"Error Domain=NSURLErrorDomain Code=-1005_0",
		"Error Domain=NSURLErrorDomain Code=-1005+0",
		"Error Domain=NSURLErrorDomain Code=-1005-0",
		"Error Domain=OtherDomain Code=-1005",
		"Error Domain=NSURLErrorDomain Code=-1001",
		"Error Domain=NSURLErrorDomain Code=-1001\nError Domain=OtherDomain Code=-1005",
		"Error Domain=NSURLErrorDomain\nCode=-1005",
		"Error Domain=NSURLErrorDomain Code=-1001; Code=-1005",
		"signature validation failed",
		"exec: xcrun: executable file not found in $PATH",
	} {
		tests = append(tests, struct {
			name   string
			errors []error
			waits  []time.Duration
		}{output, []error{errors.New(output)}, nil})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, path := range []string{"A.app", "A.dmg"} {
				t.Run(path, func(t *testing.T) {
					calls := 0
					var waits []time.Duration
					got := stapleRetryingWith(path, func(name string, args ...string) error {
						if name != "xcrun" || !slices.Equal(args, []string{"stapler", "staple", path}) {
							t.Fatalf("unexpected command: %s %q", name, args)
						}
						if calls >= len(tt.errors) {
							t.Fatal("unexpected extra attempt")
						}
						err := tt.errors[calls]
						calls++
						return err
					}, func(wait time.Duration) { waits = append(waits, wait) })
					want := tt.errors[len(tt.errors)-1]
					if got != want {
						t.Errorf("error = %v, want original last error %v", got, want)
					}
					if calls != len(tt.errors) || !slices.Equal(waits, tt.waits) {
						t.Errorf("calls = %d, waits = %v; want %d, %v", calls, waits, len(tt.errors), tt.waits)
					}
				})
			}
		})
	}
}

func TestStapleNetworkLostRecord(t *testing.T) {
	for _, suffix := range []string{"", " \"The network connection was lost.\"", "\r\n", ",", "}"} {
		if !stapleNetworkLost.MatchString("Error Domain=NSURLErrorDomain Code=-1005" + suffix) {
			t.Errorf("valid code boundary rejected: %q", suffix)
		}
	}
}

// Inspect wiring without invoking notarization or packaging tools.
func TestStapleCallSites(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "dmg.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var sites []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			name, ok := call.Fun.(*ast.Ident)
			if !ok {
				return true
			}
			if name.Name == "stapleRetrying" {
				if len(call.Args) != 1 {
					t.Fatal("stapleRetrying requires exactly one path")
				}
				path, ok := call.Args[0].(*ast.Ident)
				if !ok {
					t.Fatal("stapleRetrying path is not the original variable")
				}
				sites = append(sites, fmt.Sprintf("%s:%s", fn.Name.Name, path.Name))
			}
			if name.Name == "command" {
				for _, arg := range call.Args {
					if literal, ok := arg.(*ast.BasicLit); ok && literal.Kind == token.STRING {
						value, _ := strconv.Unquote(literal.Value)
						if value == "stapler" {
							t.Fatal("stapler bypasses the shared retry helper")
						}
					}
				}
			}
			return true
		})
	}
	if !slices.Equal(sites, []string{"notarize:dmg", "notarizeApp:app"}) {
		t.Errorf("staple call sites = %q", sites)
	}
}
