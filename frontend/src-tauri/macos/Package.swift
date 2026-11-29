// swift-tools-version: 5.9
import PackageDescription

let package = Package(
    name: "TurboistShare",
    platforms: [.macOS(.v11)],
    products: [
        .library(name: "ShareHandoff", targets: ["ShareHandoff"])
    ],
    targets: [
        .target(name: "ShareHandoff", path: "ShareHandoff/Sources"),
        .testTarget(
            name: "ShareHandoffTests",
            dependencies: ["ShareHandoff"],
            path: "ShareHandoff/Tests"
        ),
    ]
)
