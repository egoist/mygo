//go:build darwin && !ios

package ios

import "testing"

// TestPlaceHeldViews verifies how a view the surface holds shows: laid out
// at the size the content gives it, scaled and rounded as the content shows
// it, and its view controllers those of the screen the surface is in.
func TestPlaceHeldViews(t *testing.T) {
	runHostProbe(t, placeTestProbeSwift)
}

const placeTestProbeSwift = `
import UIKit
import SwiftUI
import ObjectiveC

@_cdecl("probe_record_event")
func probeRecordEvent(_ ptr: UnsafePointer<UInt8>?, _ len: Int) {}

private final class FakeApp: NSObject {
    @objc var connectedScenes: Set<UIScene> = []
    @objc var supportsMultipleScenes: Bool = false
}

private let fakeApp = FakeApp()

private func place(_ id: Int, _ frame: CGRect, size: CGSize, radii: [Double] = [0, 0, 0, 0], opacity: Double = 1, above: Bool = false) -> [UInt8] {
    var w = WireWriter()
    w.int(id)
    for _ in 0..<2 { w.float(frame.minX); w.float(frame.minY); w.float(frame.width); w.float(frame.height) }
    w.float(size.width); w.float(size.height)
    radii.forEach { w.float($0) }
    w.float(opacity)
    w.bool(above)
    w.bool(false) // backed
    w.int(0)
    return w.buf
}

/// A module's view showing SwiftUI.
private final class Card: UIView {
    let host = UIHostingController(rootView: Text("Hi"))
    init() {
        super.init(frame: .zero)
        addSubview(host.view)
    }
    required init?(coder: NSCoder) { fatalError() }
}

@_cdecl("run_probe")
func runProbe() {
    let block: @convention(block) (AnyObject) -> AnyObject = { _ in fakeApp }
    method_setImplementation(class_getClassMethod(UIApplication.self, #selector(getter: UIApplication.shared))!, imp_implementationWithBlock(block))

    var failures = 0
    func check<T: Equatable>(_ name: String, _ got: T, _ want: T) {
        if got != want {
            print("FAIL: \(name): \(got), want \(want)")
            failures += 1
        }
    }

    let surface = SurfaceWindow(id: 1)
    surface.frame = CGRect(x: 0, y: 0, width: 400, height: 400)
    let view = UIView()
    let native = PluginViewWindow(id: 7, view: view)
    surface.hold(native)

    // As it lies, on the pixels of its frame.
    surface.placeViews(place(7, CGRect(x: 10, y: 20, width: 200, height: 100), size: CGSize(width: 200.2, height: 99.9)))
    check("laid out", view.bounds.size, CGSize(width: 200, height: 100))
    check("unscaled", native.transform, .identity)
    check("shown at", view.convert(view.bounds, to: surface), CGRect(x: 10, y: 20, width: 200, height: 100))

    // In a panel scaled by half: a picture of it.
    surface.placeViews(place(7, CGRect(x: 10, y: 20, width: 100, height: 50), size: CGSize(width: 200, height: 100), radii: [16, 16, 16, 16], opacity: 0.5))
    check("laid out, scaled", view.bounds.size, CGSize(width: 200, height: 100))
    check("shown at, scaled", view.convert(view.bounds, to: surface), CGRect(x: 10, y: 20, width: 100, height: 50))
    check("rounded", native.layer.cornerRadius, 16)
    check("cut", native.clipsToBounds, true)
    check("opacity", native.superview!.alpha, 0.5)
    check("a finger in it", surface.hitTest(CGPoint(x: 60, y: 45), with: nil), view)
    check("a finger in its corner", surface.hitTest(CGPoint(x: 11, y: 21), with: nil), surface)

    // Corners of their own, and none again.
    surface.placeViews(place(7, CGRect(x: 0, y: 0, width: 200, height: 100), size: CGSize(width: 200, height: 100), radii: [16, 16, 0, 0]))
    check("two corners", native.layer.maskedCorners, [.layerMinXMinYCorner, .layerMaxXMinYCorner])
    surface.placeViews(place(7, CGRect(x: 0, y: 0, width: 200, height: 100), size: CGSize(width: 200, height: 100), radii: [30, 10, 0, 0]))
    let mask = (native.layer.mask as? CAShapeLayer)?.path
    check("masked", [CGPoint(x: 5, y: 5), CGPoint(x: 197, y: 3), CGPoint(x: 194, y: 6), CGPoint(x: 1, y: 99)].map { mask?.contains($0) ?? true }, [false, true, true, true])
    surface.placeViews(place(7, CGRect(x: 0, y: 0, width: 200, height: 100), size: CGSize(width: 200, height: 100)))
    // Above the surface, where it draws out of its box, and takes fingers
    // in it alone.
    var above = place(7, CGRect(x: 50, y: 60, width: 200, height: 100), size: CGSize(width: 200, height: 100), above: true)
    above.replaceSubrange(33..<65, with: { var w = WireWriter(); for v in [0.0, 0, 400, 400] { w.float(v) }; return w.buf }())
    surface.placeViews(above)
    check("above", native.superview!.superview!.layer.zPosition, 1)
    check("shown at, above", view.convert(view.bounds, to: surface), CGRect(x: 50, y: 60, width: 200, height: 100))
    check("cut by what it is in", native.superview!.frame, CGRect(x: 0, y: 0, width: 400, height: 400))
    check("a finger in it, above", surface.hitTest(CGPoint(x: 60, y: 70), with: nil), view)
    check("a finger next to it", surface.hitTest(CGPoint(x: 40, y: 70), with: nil), surface)
    surface.placeViews(place(7, CGRect(x: 0, y: 0, width: 200, height: 100), size: CGSize(width: 200, height: 100)))
    check("under again", native.superview!.superview!.layer.zPosition, -1)
    check("square", native.layer.mask == nil && native.layer.cornerRadius == 0 && !native.clipsToBounds, true)
    check("unscaled again", native.transform, .identity)

    // View controllers: the screen's, whichever shows the surface.
    let first = UIViewController(), second = UIViewController()
    let card = Card()
    let held = PluginViewWindow(id: 8, view: card)
    first.view.addSubview(surface)
    surface.hold(held)
    check("the screen's", card.host.parent, first)
    second.view.addSubview(surface)
    check("the next screen's", card.host.parent, second)
    check("gone from the first", first.children, [])
    // One the view holds since, as it comes back on screen.
    let late = UIHostingController(rootView: Text("Late"))
    card.addSubview(late.view)
    surface.placeViews(place(8, CGRect(x: 0, y: 0, width: 200, height: 100), size: CGSize(width: 200, height: 100)))
    check("added since", late.parent, second)
    surface.release(held)
    check("released", card.host.parent, nil)
    check("released since", late.parent, nil)
    exit(failures == 0 ? 0 : 1)
}
`
