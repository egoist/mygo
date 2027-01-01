//go:build darwin && !ios

package ios

import "testing"

// TestEmbeddedViewsInReadingOrder verifies that VoiceOver finds a view the
// surface holds, as a native view or a web view, where the content shows it
// among its own elements (SurfaceWindow.accessibilityElements), and only
// while it shows.
func TestEmbeddedViewsInReadingOrder(t *testing.T) {
	runHostProbe(t, accessTestProbeSwift)
}

const accessTestProbeSwift = `
import UIKit
import ObjectiveC

@_cdecl("probe_record_event")
func probeRecordEvent(_ ptr: UnsafePointer<UInt8>?, _ len: Int) {}

/// The elements Go has, as internal/mobile encodes them.
private var tree: [UInt8] = []

@_cdecl("probe_answer")
func probeAnswer(_ msg: UnsafePointer<UInt8>, _ len: Int, _ replyLen: UnsafeMutablePointer<Int>) -> UnsafeMutablePointer<UInt8>? {
    replyLen.pointee = 0
    guard Array(UnsafeBufferPointer(start: msg, count: len)) == Event.accessibilityTree(id: 1) else { return nil }
    var w = WireWriter()
    w.bytes(tree)
    let p = malloc(w.buf.count)!.assumingMemoryBound(to: UInt8.self)
    p.update(from: w.buf, count: w.buf.count)
    replyLen.pointee = w.buf.count
    return p
}

private final class FakeApp: NSObject {
    @objc var connectedScenes: Set<UIScene> = []
    @objc var supportsMultipleScenes: Bool = false
}

private let fakeApp = FakeApp()

private func node(_ id: Int, _ role: Int, _ label: String, y: Double, view: Int = 0) -> [UInt8] {
    var w = WireWriter()
    w.int(id); w.int(0); w.int(role)
    w.string(label); w.string(""); w.string("")
    for _ in 0..<2 { w.float(0); w.float(y); w.float(200); w.float(view == 0 ? 50 : 0) }
    for _ in 0..<6 { w.int(0) }
    w.int(view)
    return w.buf
}

private func place(_ id: Int, y: Double) -> [UInt8] {
    var w = WireWriter()
    w.int(id)
    for _ in 0..<2 { w.float(0); w.float(y); w.float(200); w.float(50) }
    w.float(200); w.float(50)
    for _ in 0..<4 { w.float(0) }
    w.float(1)
    w.bool(false) // above
    w.bool(false) // backed
    w.int(0)
    return w.buf
}

@_cdecl("run_probe")
func runProbe() {
    let block: @convention(block) (AnyObject) -> AnyObject = { _ in fakeApp }
    method_setImplementation(class_getClassMethod(UIApplication.self, #selector(getter: UIApplication.shared))!, imp_implementationWithBlock(block))

    var failures = 0
    func check(_ name: String, _ got: String, _ want: String) {
        if got != want {
            print("FAIL: \(name): \(got), want \(want)")
            failures += 1
        }
    }

    let surface = SurfaceWindow(id: 1)
    surface.frame = CGRect(x: 0, y: 0, width: 200, height: 400)
    let control = UISwitch()
    let native = PluginViewWindow(id: 7, view: control)
    let page = HostWindow(id: 8)
    surface.hold(native)
    surface.hold(page)
    // An element with a name, a native view, a button, a web view, a button.
    tree = node(1, 1, "Before", y: 0) + node(1 << 62 | 2, 0, "", y: 50, view: 7) + node(3, 2, "Between", y: 100) +
        node(1 << 62 | 4, 0, "", y: 150, view: 8) + node(5, 2, "After", y: 200)

    func order() -> String {
        (surface.accessibilityElements ?? []).map { e in
            if let e = e as? AccessElement { return e.accessibilityLabel ?? "?" }
            return e as AnyObject === native ? "native" : e as AnyObject === page ? "page" : "?"
        }.joined(separator: " ")
    }
    check("before the content shows them", order(), "Before Between After")
    surface.placeViews(place(7, y: 50) + place(8, y: 150))
    check("both shown", order(), "Before native Between page After")
    surface.placeViews(place(8, y: 150))
    check("the native view hidden", order(), "Before Between page After")
    surface.placeViews(place(7, y: 50) + place(8, y: 150))
    check("shown again", order(), "Before native Between page After")
    surface.release(page)
    check("the web view closed", order(), "Before native Between After")
    // What is in it is VoiceOver's to go through.
    check("the switch's view", "\(control.isDescendant(of: native)) \(native.isAccessibilityElement) \(native.accessibilityElementsHidden)", "true false false")
    // The place of a view takes no touch of its own.
    if #available(iOS 18.0, *) {
        let hit = surface.accessibilityHitTest(CGPoint(x: 10, y: 120), event: nil) as? AccessElement
        check("the element under a finger", hit?.accessibilityLabel ?? "none", "Between")
    }
    exit(failures == 0 ? 0 : 1)
}
`
