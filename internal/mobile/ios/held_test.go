//go:build darwin && !ios

package ios

import "testing"

// TestDragFromHeldView verifies what a finger dragging from a native view
// the surface holds does (HeldPan): it scrolls the content around it,
// before the view's controls take it, but where the view pans itself, as a
// map, where no content scrolls, and where it drags sideways.
func TestDragFromHeldView(t *testing.T) {
	runHostProbe(t, heldTestProbeSwift)
}

const heldTestProbeSwift = `
import UIKit
import ObjectiveC

private var scrolls = true

@_cdecl("probe_record_event")
func probeRecordEvent(_ ptr: UnsafePointer<UInt8>?, _ len: Int) {}

@_cdecl("probe_answer")
func probeAnswer(_ msg: UnsafePointer<UInt8>, _ len: Int, _ replyLen: UnsafeMutablePointer<Int>) -> UnsafeMutablePointer<UInt8>? {
    var w = WireWriter()
    w.bool(scrolls)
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

private final class FakeTouch: UITouch {
    let on: UIView
    init(_ v: UIView) { on = v; super.init() }
    override var view: UIView? { on }
    override func location(in view: UIView?) -> CGPoint { CGPoint(x: 10, y: 10) }
}

@_cdecl("run_probe")
func runProbe() {
    let block: @convention(block) (AnyObject) -> AnyObject = { _ in fakeApp }
    method_setImplementation(class_getClassMethod(UIApplication.self, #selector(getter: UIApplication.shared))!, imp_implementationWithBlock(block))

    var failures = 0
    func check(_ name: String, _ got: Bool, _ want: Bool) {
        if got != want {
            print("FAIL: \(name): \(got), want \(want)")
            failures += 1
        }
    }

    let surface = SurfaceWindow(id: 1)
    surface.frame = CGRect(x: 0, y: 0, width: 200, height: 400)
    let pan = surface.gestureRecognizers!.compactMap { $0 as? HeldPan }.first!

    // A control, and a view that pans, each held by the surface.
    let control = UIButton()
    let press = UILongPressGestureRecognizer()
    let slide = UIPanGestureRecognizer()
    control.addGestureRecognizer(press)
    control.addGestureRecognizer(slide)
    surface.hold(PluginViewWindow(id: 7, view: control))
    let map = UIView()
    let mapPan = UIPanGestureRecognizer()
    map.addGestureRecognizer(mapPan)
    surface.hold(PluginViewWindow(id: 8, view: map))
    let plain = UIView()
    surface.hold(PluginViewWindow(id: 9, view: plain))

    let receives = { (v: UIView) in surface.gestureRecognizer(pan, shouldReceive: FakeTouch(v)) }
    check("a finger on a control", receives(control), true)
    check("a finger on it that rests is the control's", pan.yields, true)
    check("a finger on a map", receives(map), true)
    check("a finger on it that rests is the map's", pan.yields, false)
    check("a finger on a plain view", receives(plain), true)
    check("a finger on the content", receives(surface), false)
    scrolls = false
    check("a finger where nothing scrolls", receives(control), false)
    scrolls = true

    check("a control's press waits", surface.gestureRecognizer(pan, shouldBeRequiredToFailBy: press), true)
    check("a control's pan waits", surface.gestureRecognizer(pan, shouldBeRequiredToFailBy: slide), true)
    check("the content waits for a control's pan", surface.gestureRecognizer(pan, shouldRequireFailureOf: slide), false)
    check("the content waits for a map's pan", surface.gestureRecognizer(pan, shouldRequireFailureOf: mapPan), true)
    check("a map's pan waits", surface.gestureRecognizer(pan, shouldBeRequiredToFailBy: mapPan), false)

    exit(failures == 0 ? 0 : 1)
}
`
