import AppKit
import Foundation

/// Test harness for the Share handoff. It is not part of the app.
///
/// `activate` invokes the registered extension through ShareKit, which is the
/// same path the system share sheet uses. It cannot replace a manual Safari
/// check: choosing the extension from a real share sheet is the owner gate.
let group = ProcessInfo.processInfo.environment["TURBOIST_SHARE_GROUP_ID"] ?? ""

guard !group.isEmpty else {
    FileHandle.standardError.write(Data("set TURBOIST_SHARE_GROUP_ID\n".utf8))
    exit(2)
}

let root = try ShareHandoffPaths.containerRoot(groupIdentifier: group)
let paths = ShareHandoffPaths(root: root)

func names(_ directory: URL) -> [String] {
    ((try? FileManager.default.contentsOfDirectory(atPath: directory.path)) ?? []).sorted()
}

func printState() {
    print("root: \(root.path)")
    for name in ["inbox", "processing", "delivered", "rejected", "claims"] {
        let files = names(root.appendingPathComponent(name))
        print("\(name): \(files.count) \(files)")
    }
    for name in names(paths.inbox).filter({ $0.hasSuffix(".json") }) {
        let data = try? Data(contentsOf: paths.inbox.appendingPathComponent(name))
        print("--- \(name)")
        print(data.flatMap { String(data: $0, encoding: .utf8) } ?? "<unreadable>")
    }
}

final class Delegate: NSObject, NSSharingServiceDelegate {
    func sharingService(_ sharingService: NSSharingService, didShareItems items: [Any]) {
        print("shared")
        NSApplication.shared.terminate(nil)
    }

    func sharingService(
        _ sharingService: NSSharingService,
        didFailToShareItems items: [Any],
        error: Error
    ) {
        print("failed: \(error.localizedDescription)")
        NSApplication.shared.terminate(nil)
    }
}

let arguments = Array(CommandLine.arguments.dropFirst())
switch arguments.first ?? "list" {
case "list":
    printState()
case "clear":
    try? FileManager.default.removeItem(at: root)
    print("cleared \(root.path)")
case "pending":
    print(try ShareHandoffConsumer(paths: paths).pendingIdentifiers())
case "take":
    let items = try ShareHandoffConsumer(paths: paths).takePending()
    for item in items {
        print(
            "claimed \(item.id) url=\(item.draft.url ?? "-") title=\(item.draft.title ?? "-") text=\(item.draft.text ?? "-")"
        )
    }
    if items.isEmpty { print("none") }
case "ack":
    guard arguments.count > 1 else { fatalError("ack <identifier>") }
    try ShareHandoffConsumer(paths: paths).acknowledge(identifier: arguments[1])
    print("acked \(arguments[1])")
case "release":
    guard arguments.count > 1 else { fatalError("release <identifier>") }
    try ShareHandoffConsumer(paths: paths).release(identifier: arguments[1])
    print("released \(arguments[1])")
case "activate":
    let kind = arguments.count > 1 ? arguments[1] : "url"
    let items: [Any]
    switch kind {
    case "text":
        items = ["Synthetic shared text from the T02 probe"]
    case "both":
        items = [
            URL(string: "https://example.com/t02?utm_source=probe")!,
            "Synthetic page title from the T02 probe",
        ]
    default:
        items = [URL(string: "https://example.com/t02?utm_source=probe")!]
    }
    let app = NSApplication.shared
    app.setActivationPolicy(.regular)
    let services = NSSharingService.sharingServices(forItems: items)
    guard let service = services.first(where: { $0.title == "Turboist" }) else {
        print("Turboist is not registered; services: \(services.map(\.title))")
        exit(1)
    }
    let delegate = Delegate()
    service.delegate = delegate
    service.perform(withItems: items)
    DispatchQueue.main.asyncAfter(deadline: .now() + 20) {
        NSApplication.shared.terminate(nil)
    }
    app.run()
default:
    print("usage: shareprobe [list|clear|pending|take|ack <id>|release <id>|activate url|text|both]")
}
