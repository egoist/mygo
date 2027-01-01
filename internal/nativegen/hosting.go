package nativegen

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// hostingName finds the class of swiftHosting in Swift.
var hostingName = regexp.MustCompile(`\bNativeHostingView\b`)

// usesHosting reports whether the Swift of a module shows SwiftUI with
// NativeHostingView, which is then generated with the rest: in every module
// with a view, it would have those without it load SwiftUI too.
func usesHosting(m *Module) bool {
	found := false
	filepath.WalkDir(SwiftDir(m), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".swift") || strings.HasSuffix(path, ".mygo.swift") {
			return nil
		}
		if src, err := os.ReadFile(path); err == nil && hostingName.Match(src) {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// SwiftHosting is NativeHostingView, in Swift that has NativeView.
const SwiftHosting = `
// MARK: - SwiftUI

/// A view of the module that shows SwiftUI, for a class of the
/// implementation to extend:
///
///     final class CardView: NativeHostingView<CardBody>, Card {
///         let model = CardModel()
///         init() { super.init(CardBody(model: model)) }
///     }
///
/// It is as large as its content by itself, and as high as that wraps where
/// it is narrower; along an axis the content fills, as with
/// .frame(maxWidth: .infinity), it has no size of its own and stretches.
@MainActor class NativeHostingView<Content: SwiftUI.View>: NativeView {
    /// Tells as SwiftUI lays its view out, which it does as the content changes.
    #if canImport(AppKit)
    private final class Host: NSHostingController<Content> {
        var laidOut: (() -> Void)?
        override func viewDidLayout() {
            super.viewDidLayout()
            laidOut?()
        }
    }
    #else
    private final class Host: UIHostingController<Content> {
        var laidOut: (() -> Void)?
        override func viewDidLayoutSubviews() {
            super.viewDidLayoutSubviews()
            laidOut?()
        }
    }
    #endif
    private let host: Host
    private var own = CGSize.zero
    private var tall: NSLayoutConstraint?

    /// What the view shows.
    var content: Content {
        get { host.rootView }
        set { host.rootView = newValue }
    }

    init(_ content: Content) {
        host = Host(rootView: content)
        super.init(frame: .zero)
        // Of SwiftUI's own constraints, those of its size alone: others keep
        // text that wraps from its height (fit).
        #if canImport(AppKit)
        let view = host.view
        if #available(macOS 13.0, *) { host.sizingOptions = .intrinsicContentSize }
        #else
        let view = host.view!
        view.backgroundColor = .clear
        if #available(iOS 16.0, *) { host.sizingOptions = .intrinsicContentSize }
        // Native UI keeps clear of the bars and the keyboard.
        if #available(iOS 16.4, *) { host.safeAreaRegions = [] }
        #endif
        view.translatesAutoresizingMaskIntoConstraints = false
        addSubview(view)
        NSLayoutConstraint.activate([
            view.leftAnchor.constraint(equalTo: leftAnchor), view.rightAnchor.constraint(equalTo: rightAnchor),
            view.topAnchor.constraint(equalTo: topAnchor), view.bottomAnchor.constraint(equalTo: bottomAnchor),
        ])
        // Over the height either view asks for by itself, under the one
        // native UI gives.
        tall = heightAnchor.constraint(equalToConstant: 0)
        tall?.priority = .init(760)
        own = measure()
        host.laidOut = { [weak self] in self?.fit() }
    }

    @available(*, unavailable) required init?(coder: NSCoder) { fatalError() }

    /// More than any content takes by itself: one as large fills its space.
    private var far: CGFloat { 10_000 }

    /// The size the content takes with all the room it wants.
    private func measure() -> CGSize {
        let s = host.sizeThatFits(in: CGSize(width: far, height: far))
        return CGSize(width: s.width < far ? s.width : Self.noIntrinsicMetric, height: s.height < far ? s.height : Self.noIntrinsicMetric)
    }

    private func fit() {
        let size = measure()
        if size != own {
            own = size
            invalidateIntrinsicContentSize()
            #if canImport(AppKit)
            superview?.needsLayout = true
            #else
            superview?.setNeedsLayout()
            #endif
        }
        guard let tall, bounds.width > 0 else { return }
        let h = own.height < 0 ? far : host.sizeThatFits(in: CGSize(width: bounds.width, height: far)).height
        if h >= far {
            tall.isActive = false
        } else if !tall.isActive || abs(h - tall.constant) > 0.1 {
            tall.constant = h
            tall.isActive = true
        }
    }

    override var intrinsicContentSize: CGSize { own }

    #if canImport(AppKit)
    override var fittingSize: NSSize { own.width < 0 && own.height < 0 ? .zero : super.fittingSize }
    #else
    override func systemLayoutSizeFitting(_ size: CGSize) -> CGSize {
        own.width < 0 && own.height < 0 ? .zero : super.systemLayoutSizeFitting(size)
    }
    #endif
}
`
