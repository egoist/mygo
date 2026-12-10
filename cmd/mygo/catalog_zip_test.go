package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/egoist/mygo/internal/i18ngen"
)

func TestCatalogOverlay(t *testing.T) {
	dir := t.TempDir()
	raw := map[string]string{
		"en.json": "{\n  \"greeting\": \"Hello, 世界!\",\n  \"save_as\": \"Save As…\"\n}\n",
		"de.json": "{\n  \"greeting\": \"Grüße, 世界!\",\n  \"save_as\": \"Speichern unter…\"\n}\n",
	}
	writeFiles(t, dir, map[string]string{
		jsonConfig:        `{"i18n": {}}`,
		"locales/en.json": raw["en.json"],
		"locales/de.json": raw["de.json"],
		"locales/notes":   "not a catalog\n",
	})
	c, err := loadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeI18n(c); err != nil {
		t.Fatal(err)
	}
	goFile := filepath.Join(dir, "locales", i18ngen.GoFile)
	before, err := os.ReadFile(goFile)
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	overlay := map[string]string{}
	if err := catalogOverlay(c, work, overlay); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(goFile)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("the development source changed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "locales", i18ngen.CatalogZipFile)); !os.IsNotExist(err) {
		t.Fatalf("the archive was written into the project: %v", err)
	}
	tagged, err := os.ReadFile(overlay[goFile])
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"//go:build " + i18ngen.CatalogZipTag, `"archive/zip"`, `"bytes"`, "//go:embed " + i18ngen.CatalogZipFile, "zip.NewReader", "i18n.NewCatalog(files"} {
		if !bytes.Contains(tagged, []byte(want)) {
			t.Errorf("the production source lacks %q:\n%s", want, tagged)
		}
	}
	if bytes.Contains(tagged, []byte("//go:embed *.json")) {
		t.Errorf("the production source embeds JSON:\n%s", tagged)
	}
	r, err := zip.OpenReader(overlay[filepath.Join(dir, "locales", i18ngen.CatalogZipFile)])
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	wantNames := []string{"de.json", "en.json"}
	if len(r.File) != len(wantNames) {
		t.Fatalf("the archive has %d entries, want %d", len(r.File), len(wantNames))
	}
	if err := fstest.TestFS(r, wantNames...); err != nil {
		t.Fatal(err)
	}
	for i, f := range r.File {
		if f.Name != wantNames[i] || f.Method != zip.Deflate {
			t.Errorf("entry %d = %q, method %d; want %q, deflate", i, f.Name, f.Method, wantNames[i])
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		var data bytes.Buffer
		_, readErr := data.ReadFrom(rc)
		closeErr := rc.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("reading %s: %v %v", f.Name, readErr, closeErr)
		}
		if data.String() != raw[f.Name] {
			t.Errorf("%s does not preserve the original JSON:\n%s", f.Name, data.String())
		}
	}

	// A project file cannot be replaced by the temporary archive.
	writeFiles(t, dir, map[string]string{"locales/" + i18ngen.CatalogZipFile: "keep me"})
	if err := catalogOverlay(c, work, map[string]string{}); err == nil || !strings.Contains(err.Error(), "is in the way of embedding the catalogs") {
		t.Errorf("an existing archive: %v", err)
	}
	if err := catalogOverlay(&Config{}, work, map[string]string{}); err != nil {
		t.Errorf("a project without catalogs: %v", err)
	}
}

func TestCatalogBuilds(t *testing.T) {
	if testing.Short() {
		t.Skip("builds apps")
	}
	large := largeCatalogs()
	var largeKeys []string
	for i := range 300 {
		largeKeys = append(largeKeys, fmt.Sprintf("key%03d", i))
	}
	for _, tc := range []struct {
		name        string
		catalogs    map[string]string
		languages   []string
		keys        []string
		extraTags   string
		inspector   string
		wantSmaller bool
	}{
		{
			name:      "empty",
			catalogs:  map[string]string{"en.json": `{}`},
			languages: []string{"en"},
		},
		{
			name:      "single",
			catalogs:  map[string]string{"en.json": `{"greeting":"Hello!","save_as":"Save As…"}`},
			languages: []string{"en"},
			keys:      []string{"greeting", "save_as"},
		},
		{
			name: "multiple with non-ASCII values",
			catalogs: map[string]string{
				"en.json":      "{\n  \"greeting\": \"Hello, 世界!\",\n  \"save_as\": \"Save As…\"\n}\n",
				"de.json":      "{\n  \"greeting\": \"Grüße, 世界!\",\n  \"save_as\": \"Speichern unter…\"\n}\n",
				"zh-Hant.json": "{\n  \"greeting\": \"你好，世界！\",\n  \"save_as\": \"另存新檔…\"\n}\n",
			},
			languages: []string{"en", "de", "zh-Hant"},
			keys:      []string{"greeting", "save_as"},
		},
		{
			name:        "large with existing tags",
			catalogs:    large,
			languages:   []string{"en", "de", "es", "fr", "ja", "zh-Hant"},
			keys:        largeKeys,
			extraTags:   " -tags=sqlite,fts5",
			inspector:   "1",
			wantSmaller: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			checkout, _ := filepath.Abs(filepath.Join("..", ".."))
			sum, _ := os.ReadFile(filepath.Join(checkout, "go.sum"))
			files := map[string]string{
				"go.mod":   "module demo-app\n\ngo " + goVersion() + "\n\nrequire github.com/egoist/mygo v0.0.0\n\nreplace github.com/egoist/mygo => " + filepath.ToSlash(checkout) + "\n",
				"go.sum":   string(sum),
				jsonConfig: `{"i18n": {}}`,
				"main.go":  catalogMain(tc.languages, tc.keys),
			}
			for name, data := range tc.catalogs {
				files["locales/"+name] = data
			}
			writeFiles(t, dir, files)
			c, err := loadConfig(dir)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := writeI18n(c); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GOPROXY", "off")
			t.Setenv("GOWORK", "off")
			t.Setenv("GOFLAGS", "-mod=mod -p=2")
			exe := ""
			if runtime.GOOS == "windows" {
				exe = ".exe"
			}
			dev := filepath.Join(t.TempDir(), "dev"+exe)
			if err := buildBinary(c, dev, nil, "-trimpath"); err != nil {
				t.Fatal(err)
			}
			devOut, err := exec.Command(dev).Output()
			if err != nil {
				t.Fatal(err)
			}
			devInfo, err := os.Stat(dev)
			if err != nil {
				t.Fatal(err)
			}

			work := t.TempDir()
			overlay := map[string]string{}
			if err := catalogOverlay(c, work, overlay); err != nil {
				t.Fatal(err)
			}
			overlayFile, err := writeOverlay(filepath.Join(work, "overlay.json"), overlay)
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("GOFLAGS", "-mod=mod -p=2"+tc.extraTags)
			t.Setenv("MYGO_INSPECTOR", tc.inspector)
			prod := filepath.Join(t.TempDir(), "prod"+exe)
			flags := append([]string{"-trimpath", "-overlay", overlayFile}, productionTags(false)...)
			if err := buildBinary(c, prod, nil, flags...); err != nil {
				t.Fatal(err)
			}
			prodOut, err := exec.Command(prod).Output()
			if err != nil {
				t.Fatal(err)
			}
			prodInfo, err := os.Stat(prod)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(devOut, prodOut) {
				t.Errorf("catalog output differs:\ndevelopment:\n%s\nproduction:\n%s", devOut, prodOut)
			}
			if !bytes.HasPrefix(prodOut, []byte("["+strings.Join(tc.languages, " ")+"]\n")) {
				first, _, _ := bytes.Cut(prodOut, []byte("\n"))
				t.Errorf("language order: %q", first)
			}
			src, err := os.ReadFile(filepath.Join(dir, "locales", i18ngen.GoFile))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(src, []byte("//go:embed *.json")) || !bytes.Contains(src, []byte("var files embed.FS")) || bytes.Contains(src, []byte(i18ngen.CatalogZipTag)) {
				t.Errorf("development catalogs no longer embed JSON:\n%s", src)
			}
			t.Logf("development %d bytes; production %d bytes", devInfo.Size(), prodInfo.Size())
			if tc.wantSmaller && prodInfo.Size() >= devInfo.Size() {
				t.Errorf("production is not smaller: development %d bytes, production %d bytes", devInfo.Size(), prodInfo.Size())
			}
		})
	}
}

func catalogMain(languages, keys []string) string {
	var b strings.Builder
	b.WriteString("package main\n\nimport (\n\t\"fmt\"\n\t\"demo-app/locales\"\n)\n\nfunc main() {\n\tfmt.Println(locales.Catalog.Languages())\n")
	for _, lang := range languages {
		for _, key := range keys {
			fmt.Fprintf(&b, "\tfmt.Println(locales.Catalog.Format(%q, %q, nil))\n", lang, key)
		}
	}
	b.WriteString("}\n")
	return b.String()
}

func largeCatalogs() map[string]string {
	files := map[string]string{}
	for _, lang := range []string{"en", "de", "fr", "es", "ja", "zh-Hant"} {
		messages := map[string]string{}
		for i := range 300 {
			messages[fmt.Sprintf("key%03d", i)] = fmt.Sprintf("%s message %03d — 世界 %s", lang, i, strings.Repeat("repeated translation text ", 60))
		}
		data, err := json.MarshalIndent(messages, "", "  ")
		if err != nil {
			panic(err)
		}
		files[lang+".json"] = string(data) + "\n"
	}
	return files
}
