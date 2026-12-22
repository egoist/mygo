// Command iconify bundles Iconify's icons into a Go package, so that
// iconify.Icon shows them at once and offline. It finds the icons the
// package's calls of iconify.Icon, iconify.SVG and iconify.Load name in
// string literals, outside its tests, adds those named on its command
// line, and writes them to iconify_bundle.json with iconify_bundle.go,
// which embeds it and adds it as the program starts:
//
//	//go:generate go run github.com/egoist/mygo/plugins/iconify/cmd/iconify
//	//go:generate go run github.com/egoist/mygo/plugins/iconify/cmd/iconify mdi:home mdi:cog
//
// It downloads them from Iconify's API, or reads them from a copy of
// @iconify/json with -json, where the API can't be reached.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/plugins/iconify"
)

const importPath = "github.com/egoist/mygo/plugins/iconify"

func main() {
	dir := flag.String("dir", ".", "the package `directory` to bundle icons into")
	out := flag.String("o", "iconify_bundle", "the `name` of the files written, without extension")
	local := flag.String("json", "", "a `directory` of @iconify/json, as node_modules/@iconify/json, to read icon sets from instead of the API")
	api := flag.String("api", "", "comma-separated `hosts` of Iconify's API to ask instead of Iconify's own")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: iconify [flags] [prefix:name ...]\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if err := run(*dir, *out, *local, *api, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "iconify:", err)
		os.Exit(1)
	}
}

func run(dir, out, local, api string, extra []string) error {
	pkg, names, err := scan(dir, out+".go")
	if err != nil {
		return err
	}
	names = append(names, extra...)
	slices.Sort(names)
	names = slices.Compact(names)
	if len(names) == 0 {
		return fmt.Errorf("no icons in %s: name them in calls of iconify.Icon, or on the command line", dir)
	}
	if err := bring(names, local, api); err != nil {
		return err
	}
	data, err := bundle(names)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, out+".json"), data, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, out+".go"), []byte(source(pkg, out+".json")), 0o644); err != nil {
		return err
	}
	fmt.Printf("iconify: bundled %d icons into %s\n", len(names), filepath.Join(dir, out+".json"))
	return nil
}

// scan returns the package's name and the icons its Go files name, as the
// first string literal argument of iconify.Icon and iconify.SVG, and the
// string literals iconify.Load takes. skip is the file it writes.
func scan(dir, skip string) (pkg string, names []string, err error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return "", nil, err
	}
	fset := token.NewFileSet()
	for _, path := range files {
		// Tests' icons stay out of the program.
		if filepath.Base(path) == skip || strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return "", nil, err
		}
		pkg = f.Name.Name
		local := ""
		for _, im := range f.Imports {
			if p, _ := strconv.Unquote(im.Path.Value); p == importPath {
				local = "iconify"
				if im.Name != nil {
					local = im.Name.Name
				}
			}
		}
		if local == "" {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); !ok || x.Name != local {
				return true
			}
			args := call.Args
			switch sel.Sel.Name {
			case "Icon", "SVG", "Lookup":
				args = args[:min(len(args), 1)]
			case "Load":
				if len(args) > 0 {
					args = args[1:]
				}
			default:
				return true
			}
			for _, a := range args {
				if lit, ok := a.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if s, err := strconv.Unquote(lit.Value); err == nil {
						names = append(names, s)
					}
				}
			}
			return true
		})
	}
	if pkg == "" {
		pkg = "main"
	}
	return pkg, names, nil
}

// bring adds the icons, from the API or from @iconify/json.
func bring(names []string, local, api string) error {
	iconify.SetCacheDir("")
	if api != "" {
		iconify.SetAPI(strings.Split(api, ",")...)
	}
	if local == "" {
		return iconify.Load(context.Background(), names...)
	}
	var errs []error
	read := map[string]bool{}
	for _, n := range names {
		prefix, _, _ := strings.Cut(n, ":")
		if read[prefix] {
			continue
		}
		read[prefix] = true
		data, err := os.ReadFile(filepath.Join(local, "json", prefix+".json"))
		if errors.Is(err, os.ErrNotExist) {
			data, err = os.ReadFile(filepath.Join(local, prefix+".json"))
		}
		if err == nil {
			err = iconify.AddCollection(data)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("set %s: %w", prefix, err))
		}
	}
	for _, n := range names {
		if _, ok := iconify.Lookup(n); !ok {
			errs = append(errs, fmt.Errorf("no icon %s", n))
		}
	}
	return errors.Join(errs...)
}

// bundle returns the icons as a JSON array of IconifyJSON documents, a set
// each, in order.
func bundle(names []string) ([]byte, error) {
	type set struct {
		Prefix string                      `json:"prefix"`
		Icons  map[string]iconify.IconData `json:"icons"`
	}
	var sets []*set
	for _, n := range names {
		prefix, name, _ := strings.Cut(n, ":")
		d, _ := iconify.Lookup(n)
		if len(sets) == 0 || sets[len(sets)-1].Prefix != prefix {
			sets = append(sets, &set{Prefix: prefix, Icons: map[string]iconify.IconData{}})
		}
		sets[len(sets)-1].Icons[name] = d
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // SVG reads as SVG
	enc.SetIndent("", "\t")
	err := enc.Encode(sets)
	return b.Bytes(), err
}

func source(pkg, file string) string {
	return `// Code generated by github.com/egoist/mygo/plugins/iconify/cmd/iconify; DO NOT EDIT.

package ` + pkg + `

import (
	_ "embed"

	iconify "` + importPath + `"
)

//go:embed ` + file + `
var iconifyBundle []byte

func init() {
	if err := iconify.AddCollection(iconifyBundle); err != nil {
		panic(err)
	}
}
`
}
