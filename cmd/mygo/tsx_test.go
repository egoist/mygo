package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/tsxbc"
)

func TestTSXBuildFilesOverlayAndBytecode(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := `import { Column, Text } from "mygo/ui"
export function ping(): string { return "pong-from-bytecode" }
export default function App() {
  return <Column><Text>Prebuilt OK</Text></Column>
}
`
	if err := os.WriteFile(filepath.Join(appDir, "App.tsx"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	c := &Config{
		root: root,
		TSX:  &TSX{Dir: "app", Entry: "App.tsx"},
	}
	pkg := filepath.Join(root, "pkg")
	work := t.TempDir()
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}

	overlay, err := tsxBuildFiles(c, pkg, work)
	if err != nil {
		t.Fatalf("tsxBuildFiles: %v", err)
	}
	genDst := overlay[filepath.Join(pkg, tsxGenFile)]
	bcDst := overlay[filepath.Join(pkg, tsxBytecodeBin)]
	if genDst == "" || bcDst == "" {
		t.Fatalf("missing overlay entries: %v", overlay)
	}
	genBytes, err := os.ReadFile(genDst)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(genBytes), "tsx.SetPrebuilt") {
		t.Fatalf("generated overlay missing tsx.SetPrebuilt:\n%s", genBytes)
	}
	bcBytes, err := os.ReadFile(bcDst)
	if err != nil {
		t.Fatal(err)
	}
	// Verify the emitted .moebc decodes cleanly and passes register verification!
	bun, err := tsxbc.DecodeBundle(bcBytes)
	if err != nil {
		t.Fatalf("DecodeBundle: %v", err)
	}
	if bun.Entry != "App.tsx" || bun.Modules["App.tsx"] == nil {
		t.Fatalf("unexpected decoded bundle: %+v", bun)
	}
}

func TestDevBuildTSXAndErrorRecovery(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	appFile := filepath.Join(appDir, "App.tsx")
	if err := os.WriteFile(appFile, []byte(`export const ok = 1`), 0o644); err != nil {
		t.Fatal(err)
	}

	c := &Config{root: root, TSX: &TSX{Dir: "app", Entry: "App.tsx"}}
	outPath := devTSXBytecodePath(root)
	if err := devBuildTSX(c, outPath); err != nil {
		t.Fatalf("devBuildTSX initial: %v", err)
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("missing .moebc output: %v", err)
	}
	if _, err := os.Stat(outPath + ".err"); !os.IsNotExist(err) {
		t.Fatalf("expected no .err file on success")
	}

	// Broken TSX writes .err companion file
	if err := os.WriteFile(appFile, []byte(`export default () => <Column></Broken>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := devBuildTSX(c, outPath); err == nil {
		t.Fatal("expected error for broken TSX")
	}
	if errData, err := os.ReadFile(outPath + ".err"); err != nil || len(errData) == 0 {
		t.Fatalf("expected non-empty .err file; err=%v", err)
	}

	// Fixing TSX removes .err and updates .moebc
	if err := os.WriteFile(appFile, []byte(`export const ok = 2`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := devBuildTSX(c, outPath); err != nil {
		t.Fatalf("devBuildTSX recovery: %v", err)
	}
	if _, err := os.Stat(outPath + ".err"); !os.IsNotExist(err) {
		t.Fatalf("expected .err to be removed after recovery")
	}
}

func TestProductionTagsWithTSXPrebuilt(t *testing.T) {
	tags := strings.Join(productionTags(false, tsxPrebuiltTag), " ")
	if !strings.Contains(tags, tsxPrebuiltTag) {
		t.Fatalf("productionTags missing %s: %q", tsxPrebuiltTag, tags)
	}
	// A debug build still loads the prebuilt bytecode, without the
	// production tags.
	if got := strings.Join(productionTags(true, tsxPrebuiltTag), " "); got != "-tags "+tsxPrebuiltTag {
		t.Fatalf("debug build tags = %q, want only %s", got, tsxPrebuiltTag)
	}
}
