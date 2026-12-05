// swift-tools-version: 6.2
// Runs the sync core's tests on the Mac, without the simulator: the sources
// are links into ../DailyNotebook, built with the app's concurrency settings.
import PackageDescription

let settings: [SwiftSetting] = [
    .defaultIsolation(MainActor.self),
    .enableUpcomingFeature("NonisolatedNonsendingByDefault"),
    .enableUpcomingFeature("InferIsolatedConformances"),
]

let package = Package(
    name: "SyncTests",
    platforms: [.macOS(.v26)],
    targets: [
        .target(name: "SyncCore", swiftSettings: settings),
        .testTarget(name: "SyncCoreTests", dependencies: ["SyncCore"], resources: [.copy("Fixtures")], swiftSettings: settings),
    ],
    swiftLanguageModes: [.v6]
)
