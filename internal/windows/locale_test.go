//go:build windows && (amd64 || arm64)

package windows

import (
	"slices"
	"testing"
	"unsafe"
)

var procGetProcessPreferredUILanguages = kernel32.NewProc("GetProcessPreferredUILanguages")

func TestPreferredLanguages(t *testing.T) {
	langs := (appController{}).PreferredLanguages()
	if len(langs) == 0 || langs[0] == "" {
		t.Fatalf("PreferredLanguages() = %q, want at least one tag", langs)
	}
}

// TestSetLanguagesDeferred checks that SetLanguages records the languages
// without calling SetProcessPreferredUILanguages yet, and that
// applyProcessLanguages applies them once when a dialog opens and again
// only after SetLanguages changes them.
func TestSetLanguagesDeferred(t *testing.T) {
	orig := multiString(procGetProcessPreferredUILanguages)
	t.Cleanup(func() {
		var list []uint16
		for _, tag := range orig {
			list = append(list, utf16z(tag)...)
		}
		list = append(list, 0)
		var n uint32
		procSetProcessPreferredUILanguages.Call(muiLanguageName, uintptr(unsafe.Pointer(&list[0])), uintptr(unsafe.Pointer(&n)))
	})

	b := &Backend{}
	ctl := appController{b: b}

	// Clearing first gives a known baseline to verify deferral against.
	b.languagesPending = true
	b.applyProcessLanguages()
	if got := multiString(procGetProcessPreferredUILanguages); len(got) != 0 {
		t.Fatalf("baseline process languages = %q, want empty", got)
	}

	ctl.SetLanguages([]string{"en-US", "de-DE"}, false)
	if !b.languagesPending {
		t.Fatal("SetLanguages did not mark process languages pending")
	}
	if got := multiString(procGetProcessPreferredUILanguages); len(got) != 0 {
		t.Fatalf("SetLanguages eagerly set process languages to %q", got)
	}

	b.applyProcessLanguages()
	if b.languagesPending {
		t.Fatal("applyProcessLanguages left languagesPending set")
	}
	if got := multiString(procGetProcessPreferredUILanguages); !slices.Equal(got, []string{"en-US", "de-DE"}) {
		t.Fatalf("process languages after apply = %q, want [en-US de-DE]", got)
	}

	// Same tags do not re-arm SetProcessPreferredUILanguages.
	ctl.SetLanguages([]string{"en-US", "de-DE"}, false)
	if b.languagesPending {
		t.Fatal("unchanged SetLanguages marked process languages pending")
	}

	// New tags re-arm it for the next dialog.
	ctl.SetLanguages([]string{"ja-JP"}, false)
	if !b.languagesPending {
		t.Fatal("changed SetLanguages did not mark process languages pending")
	}
	b.applyProcessLanguages()
	if got := multiString(procGetProcessPreferredUILanguages); !slices.Equal(got, []string{"ja-JP"}) {
		t.Fatalf("process languages after update = %q, want [ja-JP]", got)
	}
}
