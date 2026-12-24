//go:build darwin && !ios

package darwin

import (
	"testing"
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"github.com/egoist/mygo/internal/bridge"
	"github.com/egoist/mygo/internal/platform"
)

// TestBridgeBodyNotCounted checks that the limits on request bodies leave
// the bridge's messages alone, which older WebKit brings as requests
// (BridgeFetch): the page never learns that one was refused.
func TestBridgeBodyNotCounted(t *testing.T) {
	load()
	if err := platform.SetSchemeBodyLimits(platform.SchemeBodyLimits{MaxRequestBodyBytes: 8, MaxInFlightRequestBodyBytes: 8}); err != nil {
		t.Fatal(err)
	}
	defer platform.SetSchemeBodyLimits(platform.SchemeBodyLimits{})
	var request id
	withPool(func() {
		task := send(classDef("MyGoTestSchemeTask", "NSObject", nil, []objc.MethodDef{
			method("request", func(id, objc.SEL) id { return request }),
		}), "new")
		defer release(task)
		read := func(path, body string) (*platform.SchemeRequest, int) {
			url := send(class("NSURL"), "URLWithString:", uintptr(nsString("app://localhost"+path)))
			request = send(class("NSMutableURLRequest"), "requestWithURL:", uintptr(url))
			send(request, "setHTTPMethod:", uintptr(nsString("POST")))
			b := []byte(body)
			send(request, "setHTTPBody:", uintptr(send(class("NSData"), "dataWithBytes:length:", uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))))
			return readRequest(task)
		}
		// More than the limits, and again and again.
		for range 3 {
			req, status := read(bridge.IPCPath, "a message")
			if b, _ := req.BodyBytes(); status != 0 || string(b) != "a message" {
				t.Fatalf("the bridge's message: status %d, body %q", status, b)
			}
		}
		if _, status := read("/upload", "a message"); status != 413 {
			t.Errorf("an upload over the limit: status %d, want 413", status)
		}
		req, status := read("/upload", "12345678")
		if status != 0 {
			t.Errorf("an upload within the limits, after the messages: status %d", status)
		}
		req.BodyReservation.Release()
	})
}
