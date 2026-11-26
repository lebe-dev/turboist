import Darwin
import Foundation

/// Files and rules shared by the Share extension and the desktop shell.
///
/// The extension only writes a complete envelope into the inbox; the shell
/// claims it, hands it to the UI and moves it to the delivered directory. A
/// stable identifier makes a repeated delivery harmless: the consumer can
/// recognise an envelope it has already accepted.
public enum ShareHandoffError: Error, LocalizedError, Equatable {
    case containerUnavailable(String)
    case invalidIdentifier(String)
    case invalidEnvelope(String)
    case identifierAlreadyExists(String)
    case envelopeTooLarge
    case io(String)

    public var errorDescription: String? {
        switch self {
        case let .containerUnavailable(group):
            return "app group container is unavailable: \(group)"
        case let .invalidIdentifier(identifier):
            return "invalid share identifier: \(identifier)"
        case let .invalidEnvelope(reason):
            return "invalid share envelope: \(reason)"
        case let .identifierAlreadyExists(identifier):
            return "share envelope already exists: \(identifier)"
        case .envelopeTooLarge:
            return "share envelope is too large"
        case let .io(reason):
            return "share handoff failed: \(reason)"
        }
    }
}

public enum ShareHandoffLimits {
    public static let maxEnvelopeBytes = 256 * 1024
    public static let maxURLLength = 8 * 1024
    public static let maxTitleLength = 8 * 1024
    public static let maxTextLength = 64 * 1024
    public static let staleClaimAge: TimeInterval = 60 * 60
}

public struct ShareHandoffPaths {
    public static let directoryName = "Share"
    public static let inboxName = "inbox"
    public static let processingName = "processing"
    public static let deliveredName = "delivered"
    public static let rejectedName = "rejected"
    public static let claimsName = "claims"

    public let root: URL

    public init(root: URL) {
        self.root = root
    }

    public var inbox: URL { root.appendingPathComponent(Self.inboxName, isDirectory: true) }
    public var processing: URL { root.appendingPathComponent(Self.processingName, isDirectory: true) }
    public var delivered: URL { root.appendingPathComponent(Self.deliveredName, isDirectory: true) }
    public var rejected: URL { root.appendingPathComponent(Self.rejectedName, isDirectory: true) }
    public var claims: URL { root.appendingPathComponent(Self.claimsName, isDirectory: true) }

    /// The group container written into the app bundle at packaging time.
    public static func containerRoot(groupIdentifier: String) throws -> URL {
        guard
            let base = FileManager.default.containerURL(
                forSecurityApplicationGroupIdentifier: groupIdentifier
            )
        else {
            throw ShareHandoffError.containerUnavailable(groupIdentifier)
        }
        return base.appendingPathComponent(directoryName, isDirectory: true)
    }

    public func prepare() throws {
        let fileManager = FileManager.default
        for directory in [inbox, processing, delivered, rejected, claims] {
            try fileManager.createDirectory(
                at: directory,
                withIntermediateDirectories: true,
                attributes: [.posixPermissions: 0o700]
            )
        }
    }
}

public struct SharedDraftSource: Codable, Equatable, Sendable {
    public var bundleIdentifier: String?
    public var name: String?

    public init(bundleIdentifier: String? = nil, name: String? = nil) {
        self.bundleIdentifier = bundleIdentifier
        self.name = name
    }
}

public struct SharedDraftPayload: Codable, Equatable, Sendable {
    public var url: String?
    public var title: String?
    public var text: String?

    public init(url: String? = nil, title: String? = nil, text: String? = nil) {
        self.url = url
        self.title = title
        self.text = text
    }

    public var isEmpty: Bool {
        [url, title, text].allSatisfy {
            (Self.normalized($0) ?? "").isEmpty
        }
    }

    public func normalized() -> SharedDraftPayload {
        SharedDraftPayload(
            url: Self.normalized(url),
            title: Self.normalized(title),
            text: Self.normalized(text)
        )
    }

    public static func normalized(_ value: String?) -> String? {
        guard let value else { return nil }
        let trimmed = value
            .replacingOccurrences(of: "\r\n", with: "\n")
            .replacingOccurrences(of: "\r", with: "\n")
            .trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? nil : trimmed
    }
}

/// Merges the fields a source app shared into one capture draft.
///
/// Apps disagree on the combination they send, so each field is taken once: the
/// first non-empty URL, title and text win. A URL that is not http(s) is
/// ignored, the text newlines are normalized, and values respect the envelope
/// limits. An empty collector means there is nothing to save.
public struct SharedDraftCollector {
    public private(set) var url: String?
    public private(set) var title: String?
    public private(set) var text: String?

    public init() {}

    public mutating func offerURL(_ value: String?) {
        guard url == nil, let value = SharedDraftPayload.normalized(value) else { return }
        guard value.count <= ShareHandoffLimits.maxURLLength else { return }
        guard
            let parsed = URL(string: value),
            let scheme = parsed.scheme?.lowercased(),
            scheme == "http" || scheme == "https",
            parsed.host != nil
        else {
            return
        }
        url = value
    }

    public mutating func offerTitle(_ value: String?) {
        guard title == nil, let value = SharedDraftPayload.normalized(value) else { return }
        title = String(value.prefix(ShareHandoffLimits.maxTitleLength))
    }

    public mutating func offerText(_ value: String?) {
        guard text == nil, let value = SharedDraftPayload.normalized(value) else { return }
        text = String(value.prefix(ShareHandoffLimits.maxTextLength))
    }

    public var payload: SharedDraftPayload {
        SharedDraftPayload(url: url, title: title, text: text)
    }

    public var isEmpty: Bool {
        payload.isEmpty
    }
}

public struct SharedDraftEnvelope: Codable, Equatable, Sendable {
    public static let schemaName = "turboist.share-draft"
    public static let schemaVersion = 1

    public var schema: String
    public var schemaVersion: Int
    public var id: String
    public var capturedAt: String
    public var source: SharedDraftSource?
    public var draft: SharedDraftPayload

    public init(
        id: String = UUID().uuidString.lowercased(),
        capturedAt: String = ShareHandoffCodec.timestamp(),
        source: SharedDraftSource? = nil,
        draft: SharedDraftPayload
    ) {
        self.schema = Self.schemaName
        self.schemaVersion = Self.schemaVersion
        self.id = id
        self.capturedAt = capturedAt
        self.source = source
        self.draft = draft
    }
}

public enum ShareHandoffCodec {
    public static func timestamp(_ date: Date = Date()) -> String {
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        formatter.timeZone = TimeZone(secondsFromGMT: 0)
        return formatter.string(from: date)
    }

    public static func parseTimestamp(_ value: String) -> Date? {
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        formatter.timeZone = TimeZone(secondsFromGMT: 0)
        if let date = formatter.date(from: value) {
            return date
        }
        formatter.formatOptions = [.withInternetDateTime]
        return formatter.date(from: value)
    }

    public static func isCanonicalIdentifier(_ value: String) -> Bool {
        guard
            let uuid = UUID(uuidString: value),
            uuid.uuidString.lowercased() == value
        else {
            return false
        }
        return true
    }

    public static func identifier(fromFileName name: String) -> String? {
        guard name.hasSuffix(".json"), !name.hasPrefix(".") else { return nil }
        let identifier = String(name.dropLast(".json".count))
        return isCanonicalIdentifier(identifier) ? identifier : nil
    }

    public static func encode(_ envelope: SharedDraftEnvelope) throws -> Data {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        return try encoder.encode(envelope)
    }

    public static func decodeAndValidate(
        _ data: Data,
        expectedIdentifier: String? = nil
    ) throws -> SharedDraftEnvelope {
        guard data.count <= ShareHandoffLimits.maxEnvelopeBytes else {
            throw ShareHandoffError.envelopeTooLarge
        }
        let envelope: SharedDraftEnvelope
        do {
            envelope = try JSONDecoder().decode(SharedDraftEnvelope.self, from: data)
        } catch {
            throw ShareHandoffError.invalidEnvelope("unreadable JSON")
        }
        return try validate(envelope, expectedIdentifier: expectedIdentifier)
    }

    public static func validate(
        _ envelope: SharedDraftEnvelope,
        expectedIdentifier: String? = nil
    ) throws -> SharedDraftEnvelope {
        guard envelope.schema == SharedDraftEnvelope.schemaName else {
            throw ShareHandoffError.invalidEnvelope("unknown schema")
        }
        guard envelope.schemaVersion == SharedDraftEnvelope.schemaVersion else {
            throw ShareHandoffError.invalidEnvelope("unsupported schema version")
        }
        guard isCanonicalIdentifier(envelope.id) else {
            throw ShareHandoffError.invalidIdentifier(envelope.id)
        }
        if let expectedIdentifier, expectedIdentifier != envelope.id {
            throw ShareHandoffError.invalidEnvelope("identifier does not match file name")
        }
        guard parseTimestamp(envelope.capturedAt) != nil else {
            throw ShareHandoffError.invalidEnvelope("invalid capture time")
        }

        let draft = envelope.draft.normalized()
        if let url = draft.url {
            guard url.count <= ShareHandoffLimits.maxURLLength else {
                throw ShareHandoffError.invalidEnvelope("URL is too long")
            }
            guard
                let parsed = URL(string: url),
                let scheme = parsed.scheme?.lowercased(),
                scheme == "http" || scheme == "https",
                parsed.host != nil
            else {
                throw ShareHandoffError.invalidEnvelope("URL is not an http(s) address")
            }
        }
        if let title = draft.title, title.count > ShareHandoffLimits.maxTitleLength {
            throw ShareHandoffError.invalidEnvelope("title is too long")
        }
        if let text = draft.text, text.count > ShareHandoffLimits.maxTextLength {
            throw ShareHandoffError.invalidEnvelope("text is too long")
        }
        guard !draft.isEmpty else {
            throw ShareHandoffError.invalidEnvelope("nothing was shared")
        }

        var normalized = envelope
        normalized.draft = draft
        return normalized
    }
}

public struct ShareHandoffWriter {
    public let paths: ShareHandoffPaths

    public init(paths: ShareHandoffPaths) {
        self.paths = paths
    }

    @discardableResult
    public func write(draft: SharedDraftPayload, source: SharedDraftSource? = nil) throws
        -> SharedDraftEnvelope
    {
        let envelope = SharedDraftEnvelope(source: source, draft: draft)
        try write(envelope)
        return envelope
    }

    @discardableResult
    public func write(_ envelope: SharedDraftEnvelope) throws -> URL {
        try paths.prepare()
        let validated = try ShareHandoffCodec.validate(envelope, expectedIdentifier: envelope.id)
        let data = try ShareHandoffCodec.encode(validated)
        guard data.count <= ShareHandoffLimits.maxEnvelopeBytes else {
            throw ShareHandoffError.envelopeTooLarge
        }

        let destination = paths.inbox.appendingPathComponent("\(validated.id).json")
        if FileManager.default.fileExists(atPath: destination.path) {
            throw ShareHandoffError.identifierAlreadyExists(validated.id)
        }

        let temporary = paths.inbox.appendingPathComponent(
            ".tmp-\(validated.id)-\(getpid())-\(UInt32.random(in: 0...UInt32.max))"
        )
        do {
            try data.write(to: temporary, options: [])
            try FileManager.default.setAttributes(
                [.posixPermissions: 0o600],
                ofItemAtPath: temporary.path
            )
            let linked = temporary.path.withCString { source in
                destination.path.withCString { target in
                    link(source, target)
                }
            }
            if linked != 0 {
                let code = errno
                try? FileManager.default.removeItem(at: temporary)
                if code == EEXIST {
                    throw ShareHandoffError.identifierAlreadyExists(validated.id)
                }
                throw ShareHandoffError.io(String(cString: strerror(code)))
            }
            try? FileManager.default.removeItem(at: temporary)
        } catch {
            try? FileManager.default.removeItem(at: temporary)
            throw error
        }
        return destination
    }
}

public final class ShareHandoffConsumer {
    public let paths: ShareHandoffPaths
    public let processID: Int32

    public init(paths: ShareHandoffPaths, processID: Int32 = getpid()) {
        self.paths = paths
        self.processID = processID
    }

    /// Claims complete envelopes and leaves them in `processing` until the
    /// caller acknowledges them. Claiming is per-identifier and exclusive, so
    /// two shell instances cannot take the same envelope.
    public func takePending(limit: Int = Int.max) throws -> [SharedDraftEnvelope] {
        try paths.prepare()
        try recoverStale()
        let delivered = deliveredIdentifiers()
        var claimed: [SharedDraftEnvelope] = []

        for file in try envelopeFiles(in: paths.inbox) {
            if claimed.count >= limit { break }
            guard let identifier = ShareHandoffCodec.identifier(fromFileName: file.lastPathComponent)
            else {
                quarantine(file, identifier: "invalid-name")
                continue
            }
            if delivered.contains(identifier) {
                try? FileManager.default.removeItem(at: file)
                continue
            }
            if FileManager.default.fileExists(
                atPath: paths.processing.appendingPathComponent("\(identifier).json").path
            ) {
                continue
            }
            guard try createClaim(identifier) else { continue }

            let processing = paths.processing.appendingPathComponent("\(identifier).json")
            do {
                try move(file, to: processing)
            } catch {
                removeClaim(identifier)
                continue
            }
            do {
                let attributes = try FileManager.default.attributesOfItem(atPath: processing.path)
                let size = (attributes[.size] as? NSNumber)?.intValue ?? 0
                guard size <= ShareHandoffLimits.maxEnvelopeBytes else {
                    throw ShareHandoffError.envelopeTooLarge
                }
                let data = try Data(contentsOf: processing)
                let envelope = try ShareHandoffCodec.decodeAndValidate(
                    data,
                    expectedIdentifier: identifier
                )
                claimed.append(envelope)
            } catch {
                quarantine(processing, identifier: identifier)
                removeClaim(identifier)
            }
        }
        return claimed
    }

    /// Marks a claimed envelope as accepted. Safe to call twice.
    public func acknowledge(identifier: String) throws {
        guard ShareHandoffCodec.isCanonicalIdentifier(identifier) else {
            throw ShareHandoffError.invalidIdentifier(identifier)
        }
        let processing = paths.processing.appendingPathComponent("\(identifier).json")
        let delivered = paths.delivered.appendingPathComponent("\(identifier).json")
        if FileManager.default.fileExists(atPath: delivered.path) {
            try? FileManager.default.removeItem(at: processing)
            removeClaim(identifier)
            return
        }
        if FileManager.default.fileExists(atPath: processing.path) {
            try paths.prepare()
            try move(processing, to: delivered)
        }
        removeClaim(identifier)
    }

    /// Returns a claimed envelope to the inbox; used when the UI could not
    /// persist it. A later launch, or the same launch, can pick it up again.
    public func release(identifier: String) throws {
        guard ShareHandoffCodec.isCanonicalIdentifier(identifier) else {
            throw ShareHandoffError.invalidIdentifier(identifier)
        }
        let processing = paths.processing.appendingPathComponent("\(identifier).json")
        let inbox = paths.inbox.appendingPathComponent("\(identifier).json")
        if FileManager.default.fileExists(atPath: processing.path) {
            if FileManager.default.fileExists(atPath: inbox.path) {
                try? FileManager.default.removeItem(at: processing)
            } else {
                try move(processing, to: inbox)
            }
        }
        removeClaim(identifier)
    }

    public func pendingIdentifiers() throws -> [String] {
        let inbox = try envelopeFiles(in: paths.inbox).compactMap {
            ShareHandoffCodec.identifier(fromFileName: $0.lastPathComponent)
        }
        let processing = try envelopeFiles(in: paths.processing).compactMap {
            ShareHandoffCodec.identifier(fromFileName: $0.lastPathComponent)
        }
        return Array(Set(inbox + processing)).sorted()
    }

    private func createClaim(_ identifier: String) throws -> Bool {
        let path = paths.claims.appendingPathComponent("\(identifier).\(processID)")
        let descriptor = open(path.path, O_CREAT | O_EXCL | O_WRONLY, S_IRUSR | S_IWUSR)
        if descriptor >= 0 {
            close(descriptor)
            return true
        }
        if errno == EEXIST {
            return false
        }
        throw ShareHandoffError.io(String(cString: strerror(errno)))
    }

    private func removeClaim(_ identifier: String) {
        for file in (try? envelopeClaims()) ?? [] where file.hasPrefix("\(identifier).") {
            try? FileManager.default.removeItem(
                at: paths.claims.appendingPathComponent(file)
            )
        }
    }

    private func deliveredIdentifiers() -> Set<String> {
        let files = (try? envelopeFiles(in: paths.delivered)) ?? []
        return Set(files.compactMap {
            ShareHandoffCodec.identifier(fromFileName: $0.lastPathComponent)
        })
    }

    private func recoverStale() throws {
        let claimNames = (try? envelopeClaims()) ?? []
        for name in claimNames {
            let parts = name.split(separator: ".")
            guard
                parts.count == 2,
                let pid = Int32(parts[1])
            else {
                if isOld(paths.claims.appendingPathComponent(name)) {
                    try? FileManager.default.removeItem(
                        at: paths.claims.appendingPathComponent(name)
                    )
                }
                continue
            }
            let identifier = String(parts[0])
            guard ShareHandoffCodec.isCanonicalIdentifier(identifier) else {
                if isOld(paths.claims.appendingPathComponent(name)) {
                    try? FileManager.default.removeItem(
                        at: paths.claims.appendingPathComponent(name)
                    )
                }
                continue
            }
            if pid == processID || processIsAlive(pid) { continue }
            recover(identifier)
            try? FileManager.default.removeItem(at: paths.claims.appendingPathComponent(name))
        }

        // A processing file without a claim is left over from a broken run.
        for file in try envelopeFiles(in: paths.processing) {
            guard let identifier = ShareHandoffCodec.identifier(fromFileName: file.lastPathComponent)
            else {
                quarantine(file, identifier: "invalid-name")
                continue
            }
            if deliveredIdentifiers().contains(identifier) {
                try? FileManager.default.removeItem(at: file)
                continue
            }
            let hasClaim = claimNames.contains { $0.hasPrefix("\(identifier).") }
            if !hasClaim {
                recover(identifier)
            }
        }
    }

    private func recover(_ identifier: String) {
        let processing = paths.processing.appendingPathComponent("\(identifier).json")
        let delivered = paths.delivered.appendingPathComponent("\(identifier).json")
        guard FileManager.default.fileExists(atPath: processing.path) else { return }
        if FileManager.default.fileExists(atPath: delivered.path) {
            try? FileManager.default.removeItem(at: processing)
            return
        }
        let inbox = paths.inbox.appendingPathComponent("\(identifier).json")
        if FileManager.default.fileExists(atPath: inbox.path) {
            try? FileManager.default.removeItem(at: processing)
        } else {
            try? move(processing, to: inbox)
        }
    }

    private func processIsAlive(_ pid: Int32) -> Bool {
        guard pid > 0 else { return false }
        if kill(pid, 0) == 0 { return true }
        return errno == EPERM
    }

    private func quarantine(_ file: URL, identifier: String) {
        let rejected = paths.rejected
        try? FileManager.default.createDirectory(
            at: rejected,
            withIntermediateDirectories: true
        )
        let stamp = Int(Date().timeIntervalSince1970)
        let target = rejected.appendingPathComponent("\(identifier).\(stamp).json")
        if !FileManager.default.fileExists(atPath: target.path) {
            try? move(file, to: target)
        } else {
            try? FileManager.default.removeItem(at: file)
        }
    }

    private func envelopeFiles(in directory: URL) throws -> [URL] {
        guard FileManager.default.fileExists(atPath: directory.path) else { return [] }
        let files = try FileManager.default.contentsOfDirectory(
            at: directory,
            includingPropertiesForKeys: [.contentModificationDateKey, .isRegularFileKey],
            options: [.skipsHiddenFiles]
        )
        return files
            .filter { $0.pathExtension == "json" }
            .sorted { left, right in
                let leftDate = (try? left.resourceValues(forKeys: [.contentModificationDateKey])
                    .contentModificationDate) ?? .distantPast
                let rightDate = (try? right.resourceValues(forKeys: [.contentModificationDateKey])
                    .contentModificationDate) ?? .distantPast
                if leftDate == rightDate {
                    return left.lastPathComponent < right.lastPathComponent
                }
                return leftDate < rightDate
            }
    }

    private func envelopeClaims() throws -> [String] {
        guard FileManager.default.fileExists(atPath: paths.claims.path) else { return [] }
        return try FileManager.default.contentsOfDirectory(atPath: paths.claims.path)
    }

    private func isOld(_ file: URL) -> Bool {
        guard
            let date = try? file.resourceValues(forKeys: [.contentModificationDateKey])
                .contentModificationDate
        else {
            return false
        }
        return Date().timeIntervalSince(date) > ShareHandoffLimits.staleClaimAge
    }

    private func move(_ source: URL, to destination: URL) throws {
        if rename(source.path, destination.path) != 0 {
            throw ShareHandoffError.io(String(cString: strerror(errno)))
        }
    }
}
