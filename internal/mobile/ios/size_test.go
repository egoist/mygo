//go:build darwin && !ios

package ios

import (
	"testing"

	"github.com/egoist/mygo/internal/nativegen"
)

// TestNaturalSize verifies the size views of native modules take by
// themselves (PluginViewWindow), where they show, and that Go hears of its
// changes.
func TestNaturalSize(t *testing.T) {
	runHostProbe(t, sizeTestProbeSwift+"\ntypealias NativeView = UIView\n"+nativegen.SwiftHosting)
}

const sizeTestProbeSwift = `
import UIKit
import SwiftUI
import MapKit
import ObjectiveC

private var resized = 0
private let kind = Event.viewResized(id: 0, width: 0, height: 0)[0]

@_cdecl("probe_record_event")
func probeRecordEvent(_ ptr: UnsafePointer<UInt8>?, _ len: Int) {
    if len > 0, ptr![0] == kind { resized += 1 }
}

private final class FakeApp: NSObject {
    @objc var connectedScenes: Set<UIScene> = []
    @objc var supportsMultipleScenes: Bool = false
    @objc var applicationState: UIApplication.State = .active
}

private let fakeApp = FakeApp()

private final class Model: ObservableObject { @Published var text = "Hi" }

private struct Words: View {
    @ObservedObject var model: Model
    var body: some View { Text(model.text) }
}

/// A module's view as large as the SwiftUI in it.
private final class Card: UIView {
    let model = Model()
    let host: UIHostingController<Words>
    init() {
        host = UIHostingController(rootView: Words(model: model))
        host.safeAreaRegions = []
        host.sizingOptions = .intrinsicContentSize
        super.init(frame: .zero)
        let v = host.view!
        v.translatesAutoresizingMaskIntoConstraints = false
        addSubview(v)
        NSLayoutConstraint.activate([v.leftAnchor.constraint(equalTo: leftAnchor), v.rightAnchor.constraint(equalTo: rightAnchor),
                                     v.topAnchor.constraint(equalTo: topAnchor), v.bottomAnchor.constraint(equalTo: bottomAnchor)])
    }
    required init?(coder: NSCoder) { fatalError() }
}

private final class Hosted: NativeHostingView<Words> {
    let model = Model()
    init() { super.init(Words(model: model)) }
}

private func place(_ id: Int, _ size: CGSize) -> [UInt8] {
    var w = WireWriter()
    w.int(id)
    for _ in 0..<2 { w.float(10); w.float(20); w.float(size.width); w.float(size.height) }
    w.float(size.width); w.float(size.height)
    for _ in 0..<4 { w.float(0) }
    w.float(1)
    w.bool(false)
    w.int(0)
    return w.buf
}

@_cdecl("run_probe") @MainActor
func runProbe() {
    let block: @convention(block) (AnyObject) -> AnyObject = { _ in fakeApp }
    method_setImplementation(class_getClassMethod(UIApplication.self, #selector(getter: UIApplication.shared))!, imp_implementationWithBlock(block))

    var failures = 0
    func check(_ ok: Bool, _ name: String) {
        if !ok {
            print("FAIL: \(name)")
            failures += 1
        }
    }
    // What is laid out as the run loop's pass ends, and after it.
    func told() -> Int {
        resized = 0
        for _ in 0..<5 { RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.01)) }
        return resized
    }
    func near(_ a: CGSize, _ w: CGFloat, _ h: CGFloat) -> Bool { abs(a.width - w) < 1 && abs(a.height - h) < 1 }

    let screen = UIWindow(frame: CGRect(x: 0, y: 0, width: 400, height: 800))
    let surface = SurfaceWindow(id: 1)
    surface.frame = screen.bounds
    screen.addSubview(surface)
    screen.isHidden = false
    var next = 10
    func hold(_ v: UIView) -> PluginViewWindow {
        next += 1
        let w = PluginViewWindow(id: next, view: v)
        surface.hold(w)
        return w
    }

    // Controls of UIKit, plain, configured and of text, and SwiftUI: each
    // tells of a longer title and of a shorter one where it is cut.
    let plain = UIButton(type: .system)
    plain.setTitle("Go", for: .normal)
    var config = UIButton.Configuration.filled()
    config.title = "Go"
    config.titleLineBreakMode = .byTruncatingTail
    let filled = UIButton(configuration: config)
    let label = UILabel()
    label.text = "Go"
    let card = Card(), hosted = Hosted()
    let cases: [(String, UIView, (String) -> Void)] = [
        ("a button", plain, { plain.setTitle($0, for: .normal) }),
        ("a configured button", filled, { filled.configuration?.title = $0 }),
        ("a label", label, { label.text = $0 }),
        ("SwiftUI", card, { card.model.text = $0 }),
        ("NativeHostingView", hosted, { hosted.model.text = $0 }),
    ]
    for (name, view, set) in cases {
        let w = hold(view)
        let n = w.natural
        check(n.width > 5 && n.width < 120 && n.height > 10 && n.height < 60, "\(name) is \(n) by itself")
        surface.placeViews(place(w.id, n))
        _ = told()
        check(near(view.frame.size, n.width, n.height), "\(name) shows at \(view.frame), want \(n)")
        check(told() == 0, "\(name) told of its size, which did not change")
        set("A longer title")
        check(told() > 0, "\(name) did not tell of a longer title")
        check(w.natural.width > n.width + 20, "\(name) is \(w.natural) with a longer title, from \(n)")
        check(abs(w.natural.height - n.height) < 1, "\(name) wraps by itself: \(w.natural), from \(n)")
        surface.placeViews(place(w.id, CGSize(width: 300, height: n.height)))
        check(near(view.frame.size, 300, n.height), "\(name) stretched shows at \(view.frame)")
        surface.placeViews(place(w.id, CGSize(width: 60, height: n.height)))
        check(view.frame.width < 61, "\(name) cut shows at \(view.frame)")
        _ = told()
        check(view.frame.height < n.height + 1, "\(name) cut shows at \(view.frame), higher than its place")
        set("A")
        check(told() > 0, "\(name) did not tell of a title that fits where it was cut")
        surface.placeViews([])
        _ = told()
        set("Changed while it was hidden")
        surface.placeViews(place(w.id, CGSize(width: 60, height: n.height)))
        check(told() > 0 || w.natural.width > 150, "\(name) did not tell of what changed while it was hidden: \(w.natural)")
        surface.release(w)
    }

    // What wraps is as high as its lines, and grows by one.
    let text = UILabel()
    text.numberOfLines = 0
    text.text = String(repeating: "word ", count: 60)
    let w = hold(text)
    let high = w.height(at: 200)
    check(w.natural.width > 1000 && high > 5 * w.natural.height, "text of \(w.natural) is \(high) high at 200")
    surface.placeViews(place(w.id, CGSize(width: 200, height: high)))
    check(abs(text.frame.width - 200) < 1 && abs(text.frame.height - high) < 1, "text shows at \(text.frame)")
    _ = told()
    text.text = String(repeating: "word ", count: 90)
    check(told() > 0 && w.height(at: 200) > high, "text did not tell of more lines")
    text.text = "word"
    check(told() > 0 && near(w.natural, 38, 20), "text of a word is \(w.natural) by itself")

    // SwiftUI that takes the room it gets has the size it takes for none,
    // whatever it was shown at, and its text all of its lines.
    let words = String(repeating: "word ", count: 60)
    for (name, c, width, height) in [
        ("a row with a spacer", AnyView(HStack { Text("a"); Spacer(); Text("b") }), 10.0..<60.0, 15.0..<30.0),
        ("a toggle", AnyView(Toggle("x", isOn: .constant(true))), 50..<120, 20..<40),
        ("a paragraph", AnyView(Text(words)), 1000..<4000, 15..<30),
    ] {
        let h = UIHostingController(rootView: c)
        h.safeAreaRegions = []
        h.sizingOptions = .intrinsicContentSize
        let w = hold(h.view)
        for when in ["by itself", "once shown wider"] {
            check(width.contains(w.natural.width) && height.contains(w.natural.height), "\(name) is \(w.natural) \(when)")
            surface.placeViews(place(w.id, CGSize(width: 200, height: w.height(at: 200))))
            w.check()
            _ = told()
        }
        check(name != "a paragraph" || w.height(at: 200) > 5 * w.natural.height, "\(name) is \(w.height(at: 200)) high at 200")
        check(name == "a paragraph" || abs(h.view.frame.width - 200) < 1, "\(name) shows at \(h.view.frame)")
    }

    // In NativeHostingView, as SwiftUI has it: what fills an axis has no
    // size along it, and text is as high as its lines, fewer too.
    let lines = Hosted()
    lines.model.text = words
    let lw = hold(lines)
    let tallest = lw.height(at: 200)
    check(tallest > 5 * lw.natural.height, "hosted text of \(lw.natural) is \(tallest) high at 200")
    surface.placeViews(place(lw.id, CGSize(width: 200, height: tallest)))
    _ = told()
    lines.model.text = String(repeating: "word ", count: 20)
    check(told() > 0 && lw.height(at: 200) < tallest / 2, "hosted text did not tell of fewer lines: \(lw.height(at: 200)) at 200, from \(tallest)")
    for (name, c, height) in [
        ("a row with a spacer", AnyView(HStack { Text("a"); Spacer(); Text("b") }), 15.0..<30.0),
        ("a slider", AnyView(Slider(value: .constant(0.5))), 15..<60),
        ("a color", AnyView(Color.red), 0..<0.1),
    ] {
        let v = NativeHostingView(c), w = hold(v)
        for when in ["by itself", "once shown"] {
            check(w.natural.width == 0 && height.contains(w.natural.height), "\(name) hosted is \(w.natural) \(when)")
            let h = w.natural.height > 0 ? w.natural.height : 70
            surface.placeViews(place(w.id, CGSize(width: 200, height: h)))
            _ = told()
            check(near(v.frame.size, 200, h), "\(name) hosted shows at \(v.frame)")
        }
    }

    // A height alone, and no size at all.
    let slider = UISlider()
    let s = hold(slider)
    check(s.natural.width == 0 && s.natural.height > 10, "a slider is \(s.natural) by itself")
    surface.placeViews(place(s.id, CGSize(width: 250, height: s.natural.height)))
    check(near(slider.frame.size, 250, s.natural.height), "a slider shows at \(slider.frame)")
    for (name, v) in [("a map", MKMapView()), ("a plain view", UIView()), ("a scroll view", UIScrollView())] {
        let w = hold(v)
        check(w.natural == .zero, "\(name) is \(w.natural) by itself")
        surface.placeViews(place(w.id, CGSize(width: 123, height: 45)))
        check(near(v.frame.size, 123, 45), "\(name) shows at \(v.frame)")
    }

    // Another window takes a view stretched in the first.
    let first = hold(plain), n = first.natural
    surface.placeViews(place(first.id, CGSize(width: 300, height: n.height)))
    let second = hold(plain)
    check(near(second.natural, n.width, n.height), "a button another window took is \(second.natural) by itself, want \(n)")
    exit(failures == 0 ? 0 : 1)
}
`
