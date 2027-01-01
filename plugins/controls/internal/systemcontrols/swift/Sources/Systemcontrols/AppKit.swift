#if canImport(AppKit)
import AppKit

// The controls on macOS, each its own target.

@MainActor func makeButton() throws -> any Button { SystemButton() }
@MainActor func makeSwitch() throws -> any Switch { SystemSwitch() }
@MainActor func makeSlider() throws -> any Slider { SystemSlider() }
@MainActor func makeSegmented() throws -> any Segmented { SystemSegmented() }
@MainActor func makeDatePicker() throws -> any DatePicker { SystemDatePicker() }

final class SystemButton: NSButton, Button {
    private var press: (@Sendable () -> Void)?

    init() {
        super.init(frame: .zero)
        bezelStyle = .rounded
        setButtonType(.momentaryPushIn)
        target = self
        action = #selector(pressed)
    }

    required init?(coder: NSCoder) { fatalError("not from a nib") }

    @objc private func pressed() { press?() }

    func setLook(look: Look, large: Bool) {
        controlSize = large ? .large : .regular
        font = .systemFont(ofSize: NSFont.systemFontSize(for: controlSize))
        let prominent = look == .prominent || look == .prominentGlass
        bezelColor = prominent ? .controlAccentColor : nil
        bezelStyle = .rounded
        #if compiler(>=6.2)
        if #available(macOS 26.0, *), look == .glass || look == .prominentGlass {
            bezelStyle = .glass
        }
        #endif
    }

    func setTitle(title: String, symbol: String, iconOnly: Bool) {
        let icon = symbol.isEmpty ? nil : NSImage(systemSymbolName: symbol, accessibilityDescription: nil)
        let alone = iconOnly && icon != nil
        self.title = alone ? "" : title
        image = icon
        imagePosition = icon == nil ? .noImage : alone ? .imageOnly : .imageLeading
        imageHugsTitle = true
        toolTip = alone ? title : nil
        setAccessibilityLabel(title)
    }

    func onPress(f: @escaping @Sendable () -> Void) { press = f }
    func close() throws {}
}

final class SystemSwitch: NSSwitch, Switch {
    private var change: (@Sendable (Bool) -> Void)?

    init() {
        super.init(frame: .zero)
        target = self
        action = #selector(changed)
    }

    required init?(coder: NSCoder) { fatalError("not from a nib") }

    @objc private func changed() { change?(state == .on) }

    func setLabel(label: String) { setAccessibilityLabel(label) }

    func setOn(on: Bool) {
        let to: NSControl.StateValue = on ? .on : .off
        guard state != to else { return }
        if window == nil { state = to } else { animator().state = to }
    }

    func onChange(f: @escaping @Sendable (Bool) -> Void) { change = f }
    func close() throws {}
}

final class SystemSlider: NSSlider, Slider {
    private var change: (@Sendable (Double) -> Void)?

    init() {
        super.init(frame: .zero)
        isContinuous = true
        target = self
        action = #selector(changed)
    }

    required init?(coder: NSCoder) { fatalError("not from a nib") }

    @objc private func changed() { change?(doubleValue) }

    func setRange(lo: Double, hi: Double) {
        minValue = lo
        maxValue = hi
    }

    func setValue(value: Double) { if doubleValue != value { doubleValue = value } }
    func onChange(f: @escaping @Sendable (Double) -> Void) { change = f }
    func close() throws {}
}

final class SystemSegmented: NSSegmentedControl, Segmented {
    private var change: (@Sendable (Int) -> Void)?

    init() {
        super.init(frame: .zero)
        trackingMode = .selectOne
        segmentDistribution = .fillEqually
        target = self
        action = #selector(changed)
    }

    required init?(coder: NSCoder) { fatalError("not from a nib") }

    @objc private func changed() { change?(selectedSegment) }

    func setLabels(labels: [String]) {
        segmentCount = labels.count
        for (i, label) in labels.enumerated() { setLabel(label, forSegment: i) }
    }

    func setSelected(index: Int) { selectedSegment = (0..<segmentCount).contains(index) ? index : -1 }
    func onChange(f: @escaping @Sendable (Int) -> Void) { change = f }
    func close() throws {}
}

final class SystemDatePicker: NSDatePicker, DatePicker {
    private var change: (@Sendable (Date) -> Void)?

    init() {
        super.init(frame: .zero)
        datePickerStyle = .textField
        datePickerElements = .yearMonthDay
        presentsCalendarOverlay = true
        timeZone = TimeZone(secondsFromGMT: 0)
        target = self
        action = #selector(changed)
    }

    required init?(coder: NSCoder) { fatalError("not from a nib") }

    @objc private func changed() { change?(dateValue) }

    func setDate(date: Date) { if dateValue != date { dateValue = date } }
    func onChange(f: @escaping @Sendable (Date) -> Void) { change = f }
    func close() throws {}
}
#endif
