//go:build darwin

package metal

// SetHandoff gives the renderer handoff, for a platform whose views move on
// another thread than the one that draws, as UIKit's do on iOS: a frame
// whose holes moved is not presented by the thread drawing it, but by
// handoff, which runs present on the views' thread, in the Core Animation
// transaction that moves the views the holes show, and commits it, so that
// both show together. handoff returns at once; the next frame waits for
// present, so that frames show in the order they were drawn.
func (r *Renderer) SetHandoff(handoff func(present func())) { r.handoff = handoff }

// handOver runs present, which shows a frame the GPU has scheduled, in the
// transaction that moves the views it shows, on their thread (SetHandoff).
func (r *Renderer) handOver(present func()) {
	if r.handoff == nil {
		present()
		return
	}
	done := make(chan struct{})
	r.handed = done
	r.handoff(func() {
		pool(func() {
			present()
			// Committed now, not as the run loop's pass ends: a frame that
			// presents on its own next would show before this one.
			flushTransactions()
		})
		close(done)
	})
}

// presents returns what presents drawable, which it keeps until then.
func presents(drawable id) func() {
	send(drawable, "retain")
	return func() {
		send(drawable, "present")
		send(drawable, "release")
	}
}

// waitHanded waits for the last frame handed over to be presented.
func (r *Renderer) waitHanded() {
	if r.handed != nil {
		<-r.handed
		r.handed = nil
	}
}
