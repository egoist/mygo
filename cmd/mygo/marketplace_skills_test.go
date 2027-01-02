package main

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var updateMarketplace = flag.Bool("update-marketplace", false, "copy the skills into plugins/mygo")

// The plugin marketplace ships copies of skills whose sources live elsewhere. Regenerate them with
// go test ./cmd/mygo -run TestMarketplaceSkills -update-marketplace
func TestMarketplaceSkills(t *testing.T) {
	const shared = "template/shared/.agents/skills/"
	sources := map[string]string{"mygo-automation/SKILL.md": "../../plugins/automation/cmd/mygo-automation/SKILL.md"}
	for _, name := range []string{"mygo-maintenance", "mygo-native-modules"} {
		for _, file := range []string{"/SKILL.md", "/agents/openai.yaml"} {
			sources[name+file] = shared + name + file
		}
	}
	for copied, source := range sources {
		want, err := os.ReadFile(filepath.FromSlash(source))
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join("..", "..", "plugins", "mygo", "skills", filepath.FromSlash(copied))
		if *updateMarketplace {
			if err := os.WriteFile(path, want, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs from %s; rerun with -update-marketplace", path, source)
		}
	}
}
