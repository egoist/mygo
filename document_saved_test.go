//go:build !js

package mygo

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/wait"
)

func TestDocumentOnSavedFromStandardMenu(t *testing.T) {
	ds := testDocs(t, DocumentsOptions[string]{Autosave: AutosaveOff})
	path := writeTemp(t, "a.txt", "one")
	d, _ := ds.Open(path)
	saved := make(chan DocumentSaveEvent, 2)
	d.OnSaved(func(e DocumentSaveEvent) { saved <- e })

	d.Set("two")
	documentRole(RoleSave, d.Window())
	e := wait.For(t, "Save event", saved)
	if e.Action != SaveActionSave || e.State.Path != path || e.State.Edited {
		t.Fatalf("Save event = %+v", e)
	}

	target := filepath.Join(t.TempDir(), "b.txt")
	onMain(func() {
		fb.OnSaveDialog = func(*platform.SaveDialogOptions) string { return target }
	})
	d.Set("three")
	documentRole(RoleSaveAs, d.Window())
	e = wait.For(t, "Save As event", saved)
	if e.Action != SaveActionSaveAs || e.State.Path != target || e.State.Edited {
		t.Fatalf("Save As event = %+v", e)
	}
}

func TestDocumentOnSavedMethodsRunOnMainThread(t *testing.T) {
	ds := testDocs(t, DocumentsOptions[string]{Autosave: AutosaveOff})
	path := writeTemp(t, "a.txt", "one")
	d, _ := ds.Open(path)
	type result struct {
		event DocumentSaveEvent
		main  bool
	}
	saved := make(chan result, 2)
	d.OnSaved(func(e DocumentSaveEvent) { saved <- result{e, isMainThread()} })

	d.Set("two")
	if err := d.SaveAs(filepath.Join(t.TempDir(), "b.txt")); err != nil {
		t.Fatal(err)
	}
	r := wait.For(t, "Save As event", saved)
	if r.event.Action != SaveActionSaveAs || r.event.State.Edited || !r.main {
		t.Fatalf("Save As event = %+v", r)
	}

	d.Set("three")
	if err := d.SaveAnyway(); err != nil {
		t.Fatal(err)
	}
	r = wait.For(t, "Save Anyway event", saved)
	if r.event.Action != SaveActionSave || r.event.State.Edited || !r.main {
		t.Fatalf("Save Anyway event = %+v", r)
	}
}

func TestDocumentOnSavedSaveAnywayAndConflictRevert(t *testing.T) {
	ds := testDocs(t, DocumentsOptions[string]{Autosave: AutosaveOff})
	path := writeTemp(t, "a.txt", "one")
	d, _ := ds.Open(path)
	saved := make(chan DocumentSaveEvent, 2)
	d.OnSaved(func(e DocumentSaveEvent) { saved <- e })

	d.Set("mine")
	future := time.Now().Add(time.Hour)
	if err := os.WriteFile(path, []byte("theirs"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}
	d.checkDisk()
	answered := answer("Save Anyway")
	go func() { _ = d.Save() }()
	e := wait.For(t, "Save Anyway event", saved)
	if e.Action != SaveActionSave || e.State.Path != path || e.State.Edited || len(answered.all()) != 1 {
		t.Fatalf("Save Anyway event = %+v, answers %q", e, answered.all())
	}

	d.Set("later")
	if err := os.WriteFile(path, []byte("external"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, time.Now().Add(2*time.Hour), time.Now().Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	d.checkDisk()
	answered = answer("Revert")
	if err := d.Save(); err != nil {
		t.Fatal(err)
	}
	if len(answered.all()) != 1 {
		t.Fatalf("Revert answers = %q", answered.all())
	}
	flushMain()
	select {
	case e := <-saved:
		t.Fatalf("Revert reported a save: %+v", e)
	default:
	}
}

func TestDocumentOnSavedReportsEditsDuringWrite(t *testing.T) {
	writing := make(chan struct{}, 1)
	release := make(chan struct{})
	ds := testDocs(t, DocumentsOptions[string]{
		Autosave: AutosaveOff,
		Write: func(w io.Writer, s string) error {
			writing <- struct{}{}
			<-release
			_, err := io.WriteString(w, s)
			return err
		},
	})
	path := writeTemp(t, "a.txt", "one")
	d, _ := ds.Open(path)
	saved := make(chan DocumentSaveEvent, 1)
	d.OnSaved(func(e DocumentSaveEvent) { saved <- e })

	d.Set("two")
	done := make(chan error, 1)
	go func() { done <- d.Save() }()
	<-writing
	d.Set("three")
	close(release)
	if err := wait.For(t, "Save", done); err != nil {
		t.Fatal(err)
	}
	e := wait.For(t, "Save event", saved)
	if e.Action != SaveActionSave || !e.State.Edited || e.State.Path != path {
		t.Fatalf("in-flight edit event = %+v", e)
	}
}

func TestDocumentOnSavedExcludesNonInteractiveSaves(t *testing.T) {
	t.Run("autosave", func(t *testing.T) {
		ds := testDocs(t, DocumentsOptions[string]{Autosave: AutosaveInPlace, AutosaveDelay: time.Millisecond})
		path := writeTemp(t, "a.txt", "one")
		d, _ := ds.Open(path)
		saved := make(chan DocumentSaveEvent, 1)
		d.OnSaved(func(e DocumentSaveEvent) { saved <- e })
		d.Set("two")
		waitFor(t, "autosave", func() bool { return !d.IsEdited() })
		flushMain()
		select {
		case e := <-saved:
			t.Fatalf("autosave reported as explicit: %+v", e)
		default:
		}
	})

	t.Run("close save", func(t *testing.T) {
		ds := testDocs(t, DocumentsOptions[string]{Autosave: AutosaveOff})
		path := writeTemp(t, "a.txt", "one")
		d, _ := ds.Open(path)
		saved := make(chan DocumentSaveEvent, 1)
		d.OnSaved(func(e DocumentSaveEvent) { saved <- e })
		d.Set("two")
		answered := answer("Save")
		done := make(chan bool, 1)
		go func() { done <- d.askToSave() }()
		if !wait.For(t, "close save", done) {
			t.Fatal("close save failed")
		}
		if len(answered.all()) != 1 {
			t.Fatalf("close answers = %q", answered.all())
		}
		flushMain()
		select {
		case e := <-saved:
			t.Fatalf("close save reported as explicit: %+v", e)
		default:
		}
	})
}

func TestDocumentOnSavedExcludesCancellationAndFailure(t *testing.T) {
	t.Run("cancel", func(t *testing.T) {
		ds := testDocs(t, DocumentsOptions[string]{Autosave: AutosaveOff})
		d, _ := ds.Open(writeTemp(t, "a.txt", "one"))
		saved := make(chan DocumentSaveEvent, 1)
		d.OnSaved(func(e DocumentSaveEvent) { saved <- e })
		d.Set("two")
		onMain(func() {
			fb.OnSaveDialog = func(*platform.SaveDialogOptions) string { return "" }
		})
		if err := d.SaveAs(""); !errors.Is(err, ErrCanceled) {
			t.Fatalf("Save As error = %v", err)
		}
		flushMain()
		select {
		case e := <-saved:
			t.Fatalf("canceled Save As reported a save: %+v", e)
		default:
		}
	})

	t.Run("failure", func(t *testing.T) {
		ds := testDocs(t, DocumentsOptions[string]{
			Autosave: AutosaveOff,
			Write: func(io.Writer, string) error {
				return errors.New("write failed")
			},
		})
		d, _ := ds.Open(writeTemp(t, "a.txt", "one"))
		saved := make(chan DocumentSaveEvent, 1)
		d.OnSaved(func(e DocumentSaveEvent) { saved <- e })
		d.Set("two")
		if err := d.Save(); err == nil {
			t.Fatal("Save succeeded")
		}
		flushMain()
		select {
		case e := <-saved:
			t.Fatalf("failed Save reported a save: %+v", e)
		default:
		}
	})
}

func flushMain() { onMainValue(func() bool { return true }) }
