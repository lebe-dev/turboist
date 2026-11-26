import AppKit
import Foundation
import UniformTypeIdentifiers

/// The system Share extension.
///
/// It has no network code and no credentials. Its only job is to turn the
/// items another app shared into one versioned draft envelope and to write it
/// into the shared App Group container before telling the user it was saved.
/// Opening Turboist is the shell's job on its next activation.
final class ShareViewController: NSViewController {
    private enum Attachment {
        case url
        case title
        case text
    }

    private let message = NSTextField(wrappingLabelWithString: "Saving to Turboist...")
    private var collector = SharedDraftCollector()
    private var pending = 0
    private var timedOut = false
    private var context: NSExtensionContext?
    private var viewReady = false
    private var started = false
    private var finished = false

    override func loadView() {
        let view = NSView(frame: NSRect(x: 0, y: 0, width: 380, height: 112))
        let heading = NSTextField(labelWithString: "Turboist")
        heading.font = NSFont.systemFont(ofSize: 15, weight: .semibold)
        heading.frame = NSRect(x: 20, y: 74, width: 340, height: 22)
        view.addSubview(heading)

        message.font = NSFont.systemFont(ofSize: 13)
        message.textColor = .secondaryLabelColor
        message.frame = NSRect(x: 20, y: 28, width: 340, height: 40)
        view.addSubview(message)
        self.view = view
    }

    override func beginRequest(with context: NSExtensionContext) {
        self.context = context
        startIfReady()
    }

    override func viewDidAppear() {
        super.viewDidAppear()
        viewReady = true
        startIfReady()
    }

    private func startIfReady() {
        guard viewReady, context != nil, !started else { return }
        started = true
        collectInputItems()
    }

    private func collectInputItems() {
        guard
            let items = context?.inputItems as? [NSExtensionItem],
            !items.isEmpty
        else {
            finish()
            return
        }

        for item in items {
            if collector.title == nil, let title = item.attributedTitle?.string {
                collector.offerTitle(title)
            }
            if collector.text == nil, let text = item.attributedContentText?.string {
                collector.offerText(text)
            }
            for provider in item.attachments ?? [] {
                if provider.hasItemConformingToTypeIdentifier(UTType.url.identifier) {
                    load(provider, type: UTType.url.identifier, as: .url)
                }
                if provider.hasItemConformingToTypeIdentifier("public.url-name") {
                    load(provider, type: "public.url-name", as: .title)
                }
                if provider.hasItemConformingToTypeIdentifier(UTType.plainText.identifier) {
                    load(provider, type: UTType.plainText.identifier, as: .text)
                }
            }
        }

        if pending == 0 {
            finish()
            return
        }
        DispatchQueue.main.asyncAfter(deadline: .now() + 8) { [weak self] in
            guard let self, !self.finished else { return }
            self.timedOut = true
            self.finish()
        }
    }

    private func load(_ provider: NSItemProvider, type: String, as attachment: Attachment) {
        pending += 1
        provider.loadItem(forTypeIdentifier: type, options: nil) { [weak self] item, _ in
            DispatchQueue.main.async {
                guard let self else { return }
                self.apply(item, as: attachment)
                self.pending -= 1
                if self.pending == 0 || self.timedOut {
                    self.finish()
                }
            }
        }
    }

    private func apply(_ item: NSSecureCoding?, as attachment: Attachment) {
        guard let item else { return }
        switch attachment {
        case .url:
            let value: URL?
            if let url = item as? URL {
                value = url
            } else if let url = item as? NSURL {
                value = url as URL
            } else if let string = item as? String {
                value = URL(string: string)
            } else if let string = item as? NSString {
                value = URL(string: string as String)
            } else if let data = item as? Data, let string = String(data: data, encoding: .utf8) {
                value = URL(string: string)
            } else {
                value = nil
            }
            guard let value else { return }
            collector.offerURL(value.absoluteString)
        case .title:
            if let string = stringValue(item) {
                collector.offerTitle(string)
            }
        case .text:
            if let string = stringValue(item) {
                collector.offerText(string)
            }
        }
    }

    private func stringValue(_ item: NSSecureCoding?) -> String? {
        if let string = item as? String { return string }
        if let string = item as? NSString { return string as String }
        if let attributed = item as? NSAttributedString { return attributed.string }
        if let data = item as? Data { return String(data: data, encoding: .utf8) }
        return nil
    }

    private func finish() {
        guard !finished else { return }
        finished = true

        let draft = collector.payload
        guard !draft.isEmpty else {
            showFailure("Nothing to save.")
            return
        }

        guard
            let group = Bundle.main.object(forInfoDictionaryKey: "TurboistShareGroup") as? String,
            !group.isEmpty
        else {
            showFailure("Turboist is not configured for sharing.")
            return
        }

        do {
            let root = try ShareHandoffPaths.containerRoot(groupIdentifier: group)
            let writer = ShareHandoffWriter(paths: ShareHandoffPaths(root: root))
            let frontmost = NSWorkspace.shared.frontmostApplication
            let source = SharedDraftSource(
                bundleIdentifier: frontmost?.bundleIdentifier,
                name: frontmost?.localizedName
            )
            try writer.write(draft: draft, source: source)
            message.stringValue = "Saved to Turboist.\nOpen Turboist to review it."
            complete(after: 0.8)
        } catch {
            showFailure("Could not save this share.")
        }
    }

    private func showFailure(_ text: String) {
        message.stringValue = text
        let error = NSError(
            domain: "ru.tinyops.turboist.desktop.share",
            code: 1,
            userInfo: [NSLocalizedDescriptionKey: text]
        )
        DispatchQueue.main.asyncAfter(deadline: .now() + 1.4) { [weak self] in
            self?.context?.cancelRequest(withError: error)
        }
    }

    private func complete(after delay: TimeInterval) {
        DispatchQueue.main.asyncAfter(deadline: .now() + delay) { [weak self] in
            self?.context?.completeRequest(returningItems: [], completionHandler: nil)
        }
    }
}
