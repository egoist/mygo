// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Systemcontrols",
    platforms: [.macOS(.v12), .iOS(.v16)],
    products: [.library(name: "Systemcontrols", type: .dynamic, targets: ["Systemcontrols"])],
    dependencies: [],
    targets: [
        .target(name: "Systemcontrols"),
    ],
    swiftLanguageModes: [.v5]
)
