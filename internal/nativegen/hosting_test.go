//go:build darwin && !ios

package nativegen

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestHostingView generates NativeHostingView for a module whose Swift
// uses it, alone, and lays it out with AppKit as a pane of native UI does,
// in a window never shown.
func TestHostingView(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "card")
	if err := Scaffold(dir, "card", []string{"swift"}); err != nil {
		t.Fatal(err)
	}
	decl := "package card\n\nimport \"github.com/egoist/mygo/native\"\n\n// Card is a card.\n//\n//mygo:native\ntype Card interface {\n\tnative.View\n\tSetText(text string)\n\tClose() error\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "card.go"), []byte(decl), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	impl := filepath.Join(SwiftDir(m), "Card.swift")
	write := func(src string) {
		t.Helper()
		if err := os.WriteFile(impl, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		if stale, err := Stale(dir); err != nil || len(stale) == 0 {
			t.Errorf("the generated Swift is not stale: %v, %v", stale, err)
		}
		if _, err := Generate(dir); err != nil {
			t.Fatal(err)
		}
		if stale, err := Stale(dir); err != nil || len(stale) > 0 {
			t.Errorf("the Swift generated is stale: %v, %v", stale, err)
		}
	}
	generated := filepath.Join(SwiftDir(m), SwiftFile(m))
	write("import AppKit\n")
	if src, _ := os.ReadFile(generated); strings.Contains(string(src), "SwiftUI") {
		t.Error("a module that shows no SwiftUI has it")
	}
	write(hostingCard)
	if testing.Short() {
		t.Skip("compiles Swift")
	}
	if _, err := exec.LookPath("swiftc"); err != nil {
		t.Skip("no Swift")
	}
	main := filepath.Join(t.TempDir(), "main.swift")
	if err := os.WriteFile(main, []byte(hostingProbe), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "probe")
	arch := map[string]string{"amd64": "x86_64"}[runtime.GOARCH]
	if arch == "" {
		arch = runtime.GOARCH
	}
	// As a module's Package.swift has it built.
	out, err := exec.Command("swiftc", "-swift-version", "5", "-target", arch+"-apple-macos12", "-o", bin, generated, impl, main).CombinedOutput()
	if err != nil {
		t.Fatalf("swiftc: %v\n%s", err, out)
	}
	if strings.Contains(string(out), "warning:") {
		t.Errorf("swiftc warns:\n%s", out)
	}
	if out, err := exec.Command(bin).CombinedOutput(); err != nil || len(out) > 0 {
		t.Errorf("%v\n%s", err, out)
	}
}

const hostingCard = `
import SwiftUI

@MainActor func makeCard() throws -> any Card { CardView() }

final class CardModel: ObservableObject { @Published var text = "Hi" }

struct CardBody: View {
    @ObservedObject var model: CardModel
    var body: some View { Text(model.text).padding(4) }
}

final class CardView: NativeHostingView<CardBody>, Card {
    let model = CardModel()
    init() { super.init(CardBody(model: model)) }
    func setText(text: String) { model.text = text }
    func close() throws {}
}
`

const hostingProbe = `
import SwiftUI

final class Pane: NSView {
    var told = false
    override var isFlipped: Bool { true }
    override func layout() { super.layout(); told = true }
}

@MainActor func probe() -> Int32 {
    var failures: Int32 = 0
    func check(_ ok: Bool, _ what: String) {
        if !ok { print("FAIL:", what); failures += 1 }
    }
    let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 400, height: 400), styleMask: [], backing: .buffered, defer: true)
    let pane = Pane(frame: NSRect(x: 0, y: 0, width: 300, height: 300))
    window.contentView!.addSubview(pane)
    let card = CardView()
    pane.addSubview(card)
    card.translatesAutoresizingMaskIntoConstraints = false
    let most = card.widthAnchor.constraint(lessThanOrEqualToConstant: 0), exact = card.widthAnchor.constraint(equalToConstant: 0)
    NSLayoutConstraint.activate([card.leftAnchor.constraint(equalTo: pane.leftAnchor), card.topAnchor.constraint(equalTo: pane.topAnchor)])
    func size(_ c: NSLayoutConstraint? = nil, _ w: CGFloat = 0) -> CGSize {
        most.isActive = false
        exact.isActive = false
        c?.constant = w
        c?.isActive = true
        pane.layoutSubtreeIfNeeded()
        return card.frame.size
    }
    // Until the pane hears of a change, as SwiftUI updates.
    func hears(_ what: String) {
        while !pane.told && Date() < end { RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.01)) }
        check(pane.told, "the pane does not hear of " + what)
    }
    let end = Date(timeIntervalSinceNow: 60)
    let short = size()
    check(short.width > 8 && short.height > 8, "a short text is \(short)")
    pane.told = false
    card.setText(text: "A much longer text, which wraps in a narrow pane")
    hears("a longer text")
    let long = size()
    check(long.width > 200 && long.height == short.height, "a long text is \(long)")
    let cut = size(most, 100), same = size(exact, 100), narrow = size(most, 60)
    check(cut.width <= 100 && cut.height > long.height * 1.5, "cut to 100, it is \(cut), \(long) by itself")
    check(same.height == cut.height, "100 wide, it is \(same), at most that, \(cut)")
    check(narrow.height > cut.height, "60 wide, it is \(narrow), 100 wide \(cut)")
    check(size() == long, "with room again, it is \(size())")
    pane.told = false
    card.setText(text: "Hi")
    hears("a shorter text")
    check(size() == short, "a short text again is \(size())")
    // As wide as before, and its lines fewer.
    card.setText(text: "A much longer text, which wraps in a narrow pane")
    while size(exact, 100).height != same.height && end > Date() { RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.01)) }
    pane.told = false
    card.setText(text: "Hi")
    hears("fewer lines")
    check(size(exact, 100).height == short.height, "with fewer lines, 100 wide, it is \(size(exact, 100))")

    let none = NSView.noIntrinsicMetric
    func own(_ v: some View) -> CGSize { NativeHostingView(v).intrinsicContentSize }
    let wide = own(Text("Hi").frame(maxWidth: .infinity)), slider = own(Slider(value: .constant(0.5)))
    check(wide.width == none && wide.height > 8, "a text that fills its width is \(wide)")
    check(slider.width == none && slider.height > 8, "a slider is \(slider)")
    let fills = NativeHostingView(Color.red)
    check(fills.intrinsicContentSize == CGSize(width: none, height: none) && fills.fittingSize == .zero, "a color has a size: \(fills.intrinsicContentSize), \(fills.fittingSize)")
    fills.content = .blue
    check(fills.content == .blue, "the content does not change")
    return failures
}
_ = NSApplication.shared
exit(MainActor.assumeIsolated { probe() })
`
