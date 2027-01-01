#if canImport(UIKit)
import UIKit

// The controls on iOS.

@MainActor func makeButton() throws -> any Button { SystemButton() }
@MainActor func makeSwitch() throws -> any Switch { SystemSwitch() }
@MainActor func makeSlider() throws -> any Slider { SystemSlider() }
@MainActor func makeSegmented() throws -> any Segmented { SystemSegmented() }
@MainActor func makeDatePicker() throws -> any DatePicker { SystemDatePicker() }

final class SystemButton: UIButton, Button {
    private var press: (@Sendable () -> Void)?

    init() {
        super.init(frame: .zero)
        configuration = .gray()
        addAction(UIAction { [weak self] _ in self?.press?() }, for: .primaryActionTriggered)
    }

    required init?(coder: NSCoder) { fatalError("not from a nib") }

    func setLook(look: Look, large: Bool) {
        let prominent = look == .prominent || look == .prominentGlass
        var c: UIButton.Configuration = prominent ? .filled() : .gray()
        #if compiler(>=6.2)
        if #available(iOS 26.0, *), look == .glass || look == .prominentGlass {
            c = prominent ? .prominentGlass() : .glass()
        }
        #endif
        c.buttonSize = large ? .large : .medium
        c.imagePadding = 6
        c.title = configuration?.title
        c.image = configuration?.image
        configuration = c
    }

    func setTitle(title: String, symbol: String, iconOnly: Bool) {
        let icon = symbol.isEmpty ? nil : UIImage(systemName: symbol)
        configuration?.image = icon
        configuration?.title = iconOnly && icon != nil ? nil : title
        accessibilityLabel = title
    }

    func onPress(f: @escaping @Sendable () -> Void) { press = f }
    func close() throws {}
}

final class SystemSwitch: UISwitch, Switch {
    private var change: (@Sendable (Bool) -> Void)?

    init() {
        super.init(frame: .zero)
        addAction(UIAction { [weak self] _ in self.map { $0.change?($0.isOn) } }, for: .valueChanged)
    }

    required init?(coder: NSCoder) { fatalError("not from a nib") }

    func setLabel(label: String) { accessibilityLabel = label }
    func setOn(on: Bool) { if isOn != on { setOn(on, animated: window != nil) } }
    func onChange(f: @escaping @Sendable (Bool) -> Void) { change = f }
    func close() throws {}
}

final class SystemSlider: UISlider, Slider {
    private var change: (@Sendable (Double) -> Void)?

    init() {
        super.init(frame: .zero)
        addAction(UIAction { [weak self] _ in self.map { $0.change?(Double($0.value)) } }, for: .valueChanged)
    }

    required init?(coder: NSCoder) { fatalError("not from a nib") }

    func setRange(lo: Double, hi: Double) {
        minimumValue = Float(lo)
        maximumValue = Float(hi)
    }

    func setValue(value: Double) { if self.value != Float(value) { self.value = Float(value) } }
    func onChange(f: @escaping @Sendable (Double) -> Void) { change = f }
    func close() throws {}
}

final class SystemSegmented: UISegmentedControl, Segmented {
    private var change: (@Sendable (Int) -> Void)?

    init() {
        super.init(frame: .zero)
        addAction(UIAction { [weak self] _ in self.map { $0.change?($0.selectedSegmentIndex) } }, for: .valueChanged)
    }

    // What UISegmentedControl's other initializers call.
    override init(frame: CGRect) { super.init(frame: frame) }
    required init?(coder: NSCoder) { fatalError("not from a nib") }

    func setLabels(labels: [String]) {
        removeAllSegments()
        for (i, label) in labels.enumerated() { insertSegment(withTitle: label, at: i, animated: false) }
    }

    func setSelected(index: Int) {
        selectedSegmentIndex = (0..<numberOfSegments).contains(index) ? index : UISegmentedControl.noSegment
    }

    func onChange(f: @escaping @Sendable (Int) -> Void) { change = f }
    func close() throws {}
}

final class SystemDatePicker: UIDatePicker, DatePicker {
    private var change: (@Sendable (Date) -> Void)?

    init() {
        super.init(frame: .zero)
        datePickerMode = .date
        preferredDatePickerStyle = .compact
        timeZone = TimeZone(secondsFromGMT: 0)
        addAction(UIAction { [weak self] _ in self.map { $0.change?($0.date) } }, for: .valueChanged)
    }

    required init?(coder: NSCoder) { fatalError("not from a nib") }

    func setDate(date: Date) { if self.date != date { setDate(date, animated: false) } }
    func onChange(f: @escaping @Sendable (Date) -> Void) { change = f }
    func close() throws {}
}
#endif
