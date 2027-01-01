// Plugins' native code. A plugin brings Swift that implements MyGoPlugin
// (mygo-plugin.json names the class), which mygo build compiles into the app
// and registers by the plugin's id; Go calls it with mygo.Native(id).Call. It
// runs on the main thread.

import UIKit
import UserNotifications

/// The result of a plugin's method: its answer, which JSON can encode, or an
/// error.
public typealias PluginReply = (Result<Any?, PluginFailure>) -> Void

/// An error of a plugin's native code, with a code Go can tell apart.
public struct PluginFailure: Error {
    public let code: String
    public let message: String
    public init(_ code: String, _ message: String = "") {
        self.code = code
        self.message = message
    }
}

/// A plugin's native code.
public protocol MyGoPlugin: AnyObject {
    /// Runs a method with its arguments, from JSON, on the main thread. It
    /// may answer later: call reply exactly once, from any thread.
    func call(_ method: String, _ args: [String: Any], _ reply: @escaping PluginReply)
    /// Hears what the app's delegate hears that no plugin can get otherwise.
    func applicationEvent(_ event: ApplicationEvent)
}

public extension MyGoPlugin {
    func applicationEvent(_ event: ApplicationEvent) {}
}

/// What reaches the app's delegate for plugins.
public enum ApplicationEvent {
    case pushToken(Data)
    case pushError(Error)
    case pushMessage([AnyHashable: Any])
    /// The user tapped a push's notification.
    case pushOpened([AnyHashable: Any])
}

/// What plugins have of the host.
public enum PluginHost {
    /// Decides whether a notification that arrives while the app is in front
    /// shows, answering on any thread. Unset, notifications show as usual.
    public static var presentation: ((UNNotification, @escaping (Bool) -> Void) -> Void)?

    private static var plugins: [String: MyGoPlugin] = [:]

    private static var viewMakers: [String: (Int, [String: Any]) -> UIView] = [:]

    public static func register(_ id: String, _ plugin: MyGoPlugin) { plugins[id] = plugin }

    /// Registers a type of view that mygo.NewPluginView makes: make gets the
    /// number that calls about the view name it, and the arguments.
    public static func registerView(_ type: String, _ make: @escaping (_ id: Int, _ args: [String: Any]) -> UIView) {
        viewMakers[type] = make
    }

    static func makeView(_ type: String, id: Int, args: String) -> UIView? {
        // A native module's view, which ui.NativeView shows: its handle, an
        // object its Swift retained for Go.
        if type == "mygo.native" {
            guard let h = UInt(args), let p = UnsafeRawPointer(bitPattern: h) else { return nil }
            return Unmanaged<AnyObject>.fromOpaque(p).takeUnretainedValue() as? UIView
        }
        var a: [String: Any] = [:]
        if let d = args.data(using: .utf8), let o = try? JSONSerialization.jsonObject(with: d) as? [String: Any] { a = o }
        return viewMakers[type]?(id, a)
    }

    /// The view controller to present over.
    public static var presenter: UIViewController { Host.shared.presenter }
    /// Presents a view controller, once the one on screen stops going away.
    public static func present(_ vc: UIViewController) { Host.shared.present(vc) }
    /// The window showing the app.
    public static var window: UIWindow? { Host.shared.window }

    /// Sends an event to Go (mygo.Native(id).On), from any thread.
    public static func emit(_ plugin: String, _ name: String, _ data: Any? = nil) {
        Go.send(Event.pluginEvent(plugin: plugin, name: name, data: encode(data)))
    }

    /// Tells plugins what reached the app's delegate. Public for what a plugin
    /// adds to the delegate itself, in an extension of AppDelegate.
    public static func applicationEvent(_ e: ApplicationEvent) {
        for p in plugins.values { p.applicationEvent(e) }
    }

    static func encode(_ v: Any?) -> String {
        guard let v else { return "null" }
        if JSONSerialization.isValidJSONObject(v), let d = try? JSONSerialization.data(withJSONObject: v) {
            return String(decoding: d, as: UTF8.self)
        }
        // Scalars, which JSONSerialization takes only inside something. What
        // it can't encode it raises for, which Swift cannot catch.
        if JSONSerialization.isValidJSONObject([v]), let d = try? JSONSerialization.data(withJSONObject: [v]), d.count >= 2 {
            return String(decoding: d[1..<(d.count - 1)], as: UTF8.self)
        }
        return "null"
    }

    static func call(_ c: PluginCallCall) {
        guard let p = plugins[c.plugin] else {
            Go.send(Event.pluginResult(req: c.req, result: "", error: "no plugin \(c.plugin) in this app", code: "NoPlugin"))
            return
        }
        var args: [String: Any] = [:]
        if let d = c.args.data(using: .utf8), let o = try? JSONSerialization.jsonObject(with: d) as? [String: Any] { args = o }
        var answered = false
        p.call(c.method, args) { r in
            DispatchQueue.main.async {
                guard !answered else { return }
                answered = true
                switch r {
                case .success(let v):
                    Go.send(Event.pluginResult(req: c.req, result: encode(v), error: "", code: ""))
                case .failure(let f):
                    Go.send(Event.pluginResult(req: c.req, result: "", error: f.message, code: f.code))
                }
            }
        }
    }
}

/// A window showing a plugin's view, or a native module's, which a surface
/// holds.
///
/// A view with a size of its own, by its intrinsicContentSize or its
/// constraints, has Auto Layout lay it out in the window: free along an axis
/// it shows at its own size, at most as large as the window where it is cut,
/// and as large where it is stretched. So the window lays out again as the
/// view's own size changes, which UIKit tells nobody otherwise.
final class PluginViewWindow: HostWindow {
    private let view: UIView
    /// The size the view takes by itself, 0 along an axis it has none.
    private(set) var natural = CGSize.zero
    /// The last width height(at:) was asked, and its answer.
    private var cut = CGSize.zero
    private var edges: [NSLayoutConstraint] = []
    private var width: Bound?
    private var height: Bound?
    /// The layouts are ours, or a check of the view's size is to come.
    private var busy = false, checking = false

    /// The constraints of a side of the view, at most one active.
    private struct Bound {
        let exact, most, none: NSLayoutConstraint
        init(_ d: NSLayoutDimension) {
            exact = d.constraint(equalToConstant: 0)
            most = d.constraint(lessThanOrEqualToConstant: 0)
            // Short of what the view's own constraints need.
            none = d.constraint(equalToConstant: 0)
            none.priority = .required - 1
        }

        func set(_ room: Room, insets: CGFloat) {
            exact.isActive = false
            most.isActive = false
            none.isActive = false
            switch room {
            case .free: break
            case .none: none.isActive = true
            case .exact(let v): exact.constant = max(v - insets, 0); exact.isActive = true
            case .most(let v): most.constant = max(v - insets, 0); most.isActive = true
            }
        }
    }

    private enum Room { case free, none, exact(CGFloat), most(CGFloat) }

    init(id: Int, view: UIView) {
        self.view = view
        super.init(id: id)
        view.translatesAutoresizingMaskIntoConstraints = true
        view.frame = bounds
        view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        addSubview(view)
        measure()
        fit()
    }

    required init?(coder: NSCoder) { fatalError() }

    private func measure() {
        var own = view.intrinsicContentSize
        if own.width <= 0 && own.height <= 0 { own = view.systemLayoutSizeFitting(UIView.layoutFittingCompressedSize) }
        guard own.width > 0 || own.height > 0 else {
            natural = .zero
            unconstrain()
            return
        }
        constrain()
        // SwiftUI's own size is the one it takes at the width it has, but
        // for no width: its own again.
        if own.width > 0 { _ = layOut(.none, own.height > 0 ? .free : .exact(bounds.height)) }
        let f = layOut(own.width > 0 ? .free : .exact(bounds.width), own.height > 0 ? .free : .exact(bounds.height))
        natural = CGSize(width: own.width > 0 ? f.width : 0, height: own.height > 0 ? f.height : 0)
    }

    /// The height the view takes w wide, narrower than by itself.
    func height(at w: CGFloat) -> CGFloat {
        guard view.superview === self, natural.height > 0, w > 0 else { return natural.height }
        cut = CGSize(width: w, height: layOut(.most(w), .free).height)
        fit()
        return cut.height
    }

    /// Lays the view out in the window, once it has its size.
    func fit() {
        guard !edges.isEmpty else { return }
        let (w, h) = (bounds.width, bounds.height)
        var width = Room.exact(w), height = Room.exact(h)
        if natural.width > 0 {
            if abs(w - natural.width) < 1 { width = .free } else if w < natural.width { width = .most(w) }
        }
        if natural.height > 0 {
            // Cut, it is as high as its lines, if Go gives it that.
            let narrow = natural.width > 0 && w < natural.width - 1
            let own = narrow ? abs(w - cut.width) < 1 ? cut.height : 0 : natural.height
            if abs(h - own) < 1 { height = .free } else if h < max(own, natural.height) + 1 { height = .most(h) }
            // Lines fill the width, for those centered or at its end: fewer
            // tell by their height.
            if narrow && abs(h - own) < 1 && own > natural.height + 1 { width = .exact(w) }
        }
        _ = layOut(width, height)
    }

    private func layOut(_ w: Room, _ h: Room) -> CGSize {
        busy = true
        defer { busy = false }
        let i = view.alignmentRectInsets
        edges[0].constant = i.left
        edges[1].constant = i.top
        width?.set(w, insets: i.left + i.right)
        height?.set(h, insets: i.top + i.bottom)
        setNeedsLayout()
        layoutIfNeeded()
        return view.frame.size
    }

    private func constrain() {
        guard edges.isEmpty else { return }
        view.translatesAutoresizingMaskIntoConstraints = false
        edges = [view.leftAnchor.constraint(equalTo: leftAnchor), view.topAnchor.constraint(equalTo: topAnchor)]
        NSLayoutConstraint.activate(edges)
        width = Bound(view.widthAnchor)
        height = Bound(view.heightAnchor)
    }

    private func unconstrain() {
        guard !edges.isEmpty else { return }
        release()
        view.translatesAutoresizingMaskIntoConstraints = true
        view.frame = bounds
    }

    /// Takes the constraints away.
    private func release() {
        NSLayoutConstraint.deactivate(edges)
        width?.set(.free, insets: 0)
        height?.set(.free, insets: 0)
        edges = []
    }

    // Another window takes the view, which lays it out its own way.
    override func willRemoveSubview(_ v: UIView) {
        super.willRemoveSubview(v)
        if v === view { release() }
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        if !busy && view.superview === self { check() }
    }

    /// Tells Go when the size the view takes by itself changed, or its height
    /// at the width asked last: not now, as measuring lays it out.
    func check() {
        guard !checking else { return }
        checking = true
        DispatchQueue.main.async { [weak self] in
            guard let self else { return }
            self.checking = false
            guard self.view.superview === self, self.holder != nil else { return }
            let was = (self.natural, self.cut)
            self.measure()
            if self.cut.width > 0, self.natural.height > 0 { _ = self.height(at: self.cut.width) } else { self.fit() }
            if was != (self.natural, self.cut) {
                Go.send(Event.viewResized(id: self.id, width: Double(self.natural.width), height: Double(self.natural.height)))
            }
        }
    }
}

/// The windows of the app, for native modules' Swift, which finds this
/// class by its name: a method taking a *mygo.Window gets its view
/// controller.
@objc(MyGoWindows) public final class MyGoWindows: NSObject {
    @MainActor @objc public static func controller(_ id: NSNumber) -> UIViewController? {
        guard let w = Host.shared.windows[id.intValue] else { return nil }
        return Navigation.shared.controller(w)
    }
}
