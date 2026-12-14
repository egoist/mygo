package mygo

import "testing"

// CloseEvent.Quitting tells a close the app's quit caused from one the user or
// Window.Close caused, so a resident app hides its window in one listener.
func TestCloseEventQuitting(t *testing.T) {
	var got []bool
	w, _ := testWindow(t, WindowOptions{})
	w.OnClose(func(e *CloseEvent) {
		got = append(got, e.Quitting)
		e.PreventDefault()
	})

	onMainValue(w.close)
	if len(got) != 1 || got[0] {
		t.Fatalf("a close on its own reported Quitting %v, want false", got)
	}

	onMain(func() { App.quitting = true })
	t.Cleanup(func() { onMain(func() { App.quitting = false }) })
	onMainValue(w.close)
	if len(got) != 2 || !got[1] {
		t.Fatalf("a close during the quit reported Quitting %v, want true", got)
	}
}
