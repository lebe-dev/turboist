import Foundation
import XCTest

@testable import ShareHandoff

final class ShareHandoffTests: XCTestCase {
    private var root: URL!
    private var paths: ShareHandoffPaths!

    override func setUpWithError() throws {
        root = FileManager.default.temporaryDirectory
            .appendingPathComponent("turboist-share-tests-\(UUID().uuidString.lowercased())")
        paths = ShareHandoffPaths(root: root)
        try paths.prepare()
    }

    override func tearDownWithError() throws {
        try? FileManager.default.removeItem(at: root)
    }

    private func envelope(
        id: String = UUID().uuidString.lowercased(),
        url: String? = "https://example.com/article",
        title: String? = "Example article",
        text: String? = "Synthetic shared text"
    ) -> SharedDraftEnvelope {
        SharedDraftEnvelope(
            id: id,
            draft: SharedDraftPayload(url: url, title: title, text: text)
        )
    }

    private func inboxFiles() throws -> [URL] {
        try FileManager.default.contentsOfDirectory(
            at: paths.inbox,
            includingPropertiesForKeys: nil,
            options: [.skipsHiddenFiles]
        )
    }

    func testEnvelopeUsesVersionedSchemaAndStableIdentifier() throws {
        let id = "123e4567-e89b-42d3-a456-426614174000"
        let value = envelope(id: id)
        let data = try ShareHandoffCodec.encode(value)
        let object = try XCTUnwrap(
            JSONSerialization.jsonObject(with: data) as? [String: Any]
        )

        XCTAssertEqual(object["schema"] as? String, "turboist.share-draft")
        XCTAssertEqual(object["schemaVersion"] as? Int, 1)
        XCTAssertEqual(object["id"] as? String, id)
        XCTAssertNotNil(object["capturedAt"] as? String)
        let draft = try XCTUnwrap(object["draft"] as? [String: Any])
        XCTAssertEqual(draft["url"] as? String, "https://example.com/article")
        XCTAssertEqual(draft["title"] as? String, "Example article")
        XCTAssertEqual(draft["text"] as? String, "Synthetic shared text")
    }

    func testWriterWritesEnvelopeIntoInbox() throws {
        let id = UUID().uuidString.lowercased()
        let writer = ShareHandoffWriter(paths: paths)
        let file = try writer.write(envelope(id: id))

        XCTAssertEqual(file, paths.inbox.appendingPathComponent("\(id).json"))
        let decoded = try ShareHandoffCodec.decodeAndValidate(
            Data(contentsOf: file),
            expectedIdentifier: id
        )
        XCTAssertEqual(decoded.id, id)
        XCTAssertEqual(decoded.draft.url, "https://example.com/article")
        let attributes = try FileManager.default.attributesOfItem(atPath: file.path)
        let permissions = try XCTUnwrap(attributes[.posixPermissions] as? NSNumber).intValue
        XCTAssertEqual(permissions & 0o777, 0o600)
    }

    func testWriterRefusesToOverwriteAnIdentifier() throws {
        let id = UUID().uuidString.lowercased()
        let writer = ShareHandoffWriter(paths: paths)
        try writer.write(envelope(id: id, title: "First"))

        XCTAssertThrowsError(try writer.write(envelope(id: id, title: "Second"))) { error in
            guard case ShareHandoffError.identifierAlreadyExists = error else {
                return XCTFail("unexpected error: \(error)")
            }
        }
        let decoded = try ShareHandoffCodec.decodeAndValidate(
            Data(contentsOf: paths.inbox.appendingPathComponent("\(id).json"))
        )
        XCTAssertEqual(decoded.draft.title, "First")
    }

    func testConcurrentWritersKeepEveryEnvelope() throws {
        let writer = ShareHandoffWriter(paths: paths)
        let lock = NSLock()
        var failures: [Error] = []
        let count = 80

        DispatchQueue.concurrentPerform(iterations: count) { _ in
            do {
                try writer.write(envelope())
            } catch {
                lock.lock()
                failures.append(error)
                lock.unlock()
            }
        }

        XCTAssertTrue(failures.isEmpty, "\(failures)")
        XCTAssertEqual(try inboxFiles().count, count)
        for file in try inboxFiles() {
            XCTAssertNoThrow(
                try ShareHandoffCodec.decodeAndValidate(
                    Data(contentsOf: file),
                    expectedIdentifier: ShareHandoffCodec.identifier(
                        fromFileName: file.lastPathComponent
                    )
                )
            )
        }
    }

    func testConsumerClaimsEachEnvelopeOnce() throws {
        let writer = ShareHandoffWriter(paths: paths)
        let ids = (0..<3).map { _ in UUID().uuidString.lowercased() }
        for id in ids {
            try writer.write(envelope(id: id))
        }

        let consumer = ShareHandoffConsumer(paths: paths)
        let claimed = try consumer.takePending()
        XCTAssertEqual(Set(claimed.map(\.id)), Set(ids))
        XCTAssertTrue(try consumer.takePending().isEmpty)

        for id in ids {
            try consumer.acknowledge(identifier: id)
        }
        XCTAssertTrue(try consumer.takePending().isEmpty)
        let delivered = try FileManager.default.contentsOfDirectory(
            at: paths.delivered,
            includingPropertiesForKeys: nil
        )
        XCTAssertEqual(delivered.count, 3)
    }

    func testConcurrentConsumersDoNotDoubleClaim() throws {
        let writer = ShareHandoffWriter(paths: paths)
        let count = 40
        for _ in 0..<count {
            try writer.write(envelope())
        }

        let lock = NSLock()
        var claimedIDs: [String] = []
        var failures: [Error] = []
        DispatchQueue.concurrentPerform(iterations: 8) { _ in
            do {
                let consumer = ShareHandoffConsumer(paths: paths)
                let items = try consumer.takePending()
                lock.lock()
                claimedIDs.append(contentsOf: items.map(\.id))
                lock.unlock()
            } catch {
                lock.lock()
                failures.append(error)
                lock.unlock()
            }
        }

        XCTAssertTrue(failures.isEmpty, "\(failures)")
        XCTAssertEqual(claimedIDs.count, count)
        XCTAssertEqual(Set(claimedIDs).count, count)
        XCTAssertTrue(try ShareHandoffConsumer(paths: paths).takePending().isEmpty)
    }

    func testConsumerRecoversADeadClaim() throws {
        let id = UUID().uuidString.lowercased()
        let writer = ShareHandoffWriter(paths: paths)
        _ = try writer.write(envelope(id: id))

        let first = ShareHandoffConsumer(paths: paths)
        XCTAssertEqual(try first.takePending().count, 1)

        let ownClaim = paths.claims.appendingPathComponent("\(id).\(getpid())")
        let deadClaim = paths.claims.appendingPathComponent("\(id).2147483647")
        try FileManager.default.moveItem(at: ownClaim, to: deadClaim)

        let second = ShareHandoffConsumer(paths: paths)
        let recovered = try second.takePending()
        XCTAssertEqual(recovered.map(\.id), [id])
        try second.acknowledge(identifier: id)
        XCTAssertTrue(try second.takePending().isEmpty)
    }

    func testDeliveredIdentifierIsNotReplayed() throws {
        let id = UUID().uuidString.lowercased()
        let writer = ShareHandoffWriter(paths: paths)
        try writer.write(envelope(id: id))
        let consumer = ShareHandoffConsumer(paths: paths)
        XCTAssertEqual(try consumer.takePending().count, 1)
        try consumer.acknowledge(identifier: id)

        try writer.write(envelope(id: id))
        XCTAssertTrue(try consumer.takePending().isEmpty)
        XCTAssertFalse(
            FileManager.default.fileExists(
                atPath: paths.inbox.appendingPathComponent("\(id).json").path
            )
        )
    }

    func testReleaseMakesAClaimAvailableAgain() throws {
        let id = UUID().uuidString.lowercased()
        let writer = ShareHandoffWriter(paths: paths)
        try writer.write(envelope(id: id))
        let consumer = ShareHandoffConsumer(paths: paths)
        XCTAssertEqual(try consumer.takePending().count, 1)
        try consumer.release(identifier: id)
        XCTAssertEqual(try consumer.takePending().count, 1)
    }

    func testAcknowledgeIsIdempotent() throws {
        let id = UUID().uuidString.lowercased()
        let writer = ShareHandoffWriter(paths: paths)
        try writer.write(envelope(id: id))
        let consumer = ShareHandoffConsumer(paths: paths)
        _ = try consumer.takePending()
        try consumer.acknowledge(identifier: id)
        XCTAssertNoThrow(try consumer.acknowledge(identifier: id))
    }

    func testInvalidEnvelopeIsQuarantined() throws {
        let id = UUID().uuidString.lowercased()
        let file = paths.inbox.appendingPathComponent("\(id).json")
        try Data("{not json".utf8).write(to: file)

        XCTAssertTrue(try ShareHandoffConsumer(paths: paths).takePending().isEmpty)
        XCTAssertFalse(FileManager.default.fileExists(atPath: file.path))
        let rejected = try FileManager.default.contentsOfDirectory(
            at: paths.rejected,
            includingPropertiesForKeys: nil
        )
        XCTAssertEqual(rejected.count, 1)
    }

    func testValidationRejectsBadEnvelopes() throws {
        var wrongSchema = envelope()
        wrongSchema.schema = "other"
        XCTAssertThrowsError(try ShareHandoffCodec.validate(wrongSchema))

        var wrongVersion = envelope()
        wrongVersion.schemaVersion = 2
        XCTAssertThrowsError(try ShareHandoffCodec.validate(wrongVersion))

        var wrongID = envelope(id: "../escape")
        wrongID.id = "../escape"
        XCTAssertThrowsError(try ShareHandoffCodec.validate(wrongID))

        var fileURL = envelope(url: "file:///tmp/secret")
        fileURL.draft.url = "file:///tmp/secret"
        XCTAssertThrowsError(try ShareHandoffCodec.validate(fileURL))

        var empty = envelope()
        empty.draft = SharedDraftPayload(url: " ", title: "\n", text: nil)
        XCTAssertThrowsError(try ShareHandoffCodec.validate(empty))

        var longText = envelope()
        longText.draft.text = String(
            repeating: "a",
            count: ShareHandoffLimits.maxTextLength + 1
        )
        XCTAssertThrowsError(try ShareHandoffCodec.validate(longText))
    }

    func testFileNameValidationRejectsTraversal() {
        XCTAssertNil(ShareHandoffCodec.identifier(fromFileName: "../escape.json"))
        XCTAssertNil(ShareHandoffCodec.identifier(fromFileName: "not-a-uuid.json"))
        let id = UUID().uuidString.lowercased()
        XCTAssertEqual(
            ShareHandoffCodec.identifier(fromFileName: "\(id).json"),
            id
        )
    }

    func testPayloadShapesRoundTripThroughTheHandoff() throws {
        let shapes: [(String, SharedDraftPayload)] = [
            ("url", SharedDraftPayload(url: "https://example.com/a")),
            ("text", SharedDraftPayload(text: "Synthetic note")),
            ("title", SharedDraftPayload(title: "Synthetic title")),
            (
                "url-title-text",
                SharedDraftPayload(
                    url: "https://example.com/a",
                    title: "Example article",
                    text: "Selected text"
                )
            ),
        ]

        for (name, payload) in shapes {
            let root = FileManager.default.temporaryDirectory
                .appendingPathComponent("turboist-shape-\(name)-\(UUID().uuidString.lowercased())")
            let paths = ShareHandoffPaths(root: root)
            let writer = ShareHandoffWriter(paths: paths)
            let written = try writer.write(draft: payload)
            let consumer = ShareHandoffConsumer(paths: paths)
            let claimed = try consumer.takePending()
            XCTAssertEqual(claimed.map(\.id), [written.id], name)
            XCTAssertEqual(claimed.first?.draft, payload.normalized(), name)
            try consumer.acknowledge(identifier: written.id)
            XCTAssertTrue(try consumer.takePending().isEmpty, name)
            try? FileManager.default.removeItem(at: root)
        }
    }

    func testAcknowledgeAfterReleaseLeavesTheEnvelopeRetryable() throws {
        let id = UUID().uuidString.lowercased()
        try ShareHandoffWriter(paths: paths).write(envelope(id: id))
        let consumer = ShareHandoffConsumer(paths: paths)
        XCTAssertEqual(try consumer.takePending().count, 1)

        // A persistence failure returns the envelope; acknowledging afterwards
        // must not remove it from the inbox.
        try consumer.release(identifier: id)
        XCTAssertNoThrow(try consumer.acknowledge(identifier: id))
        XCTAssertEqual(try consumer.takePending().map(\.id), [id])
    }

    func testAConsumerThatQuitsBeforeAcknowledgingIsRecovered() throws {
        let id = UUID().uuidString.lowercased()
        try ShareHandoffWriter(paths: paths).write(envelope(id: id))

        // A claim left by a process that no longer exists, as after a crash.
        let first = ShareHandoffConsumer(paths: paths, processID: 2147483647)
        XCTAssertEqual(try first.takePending().map(\.id), [id])

        // The first consumer is gone without acknowledging; a later consumer
        // with another process identifier recovers the claim.
        let second = ShareHandoffConsumer(paths: paths, processID: 2)
        XCTAssertEqual(try second.takePending().map(\.id), [id])
        try second.acknowledge(identifier: id)
        XCTAssertTrue(try second.takePending().isEmpty)
    }
}

final class SharedDraftCollectorTests: XCTestCase {
    func testURLOtherwiseIgnoredWhenMissing() {
        var collector = SharedDraftCollector()
        collector.offerURL(nil)
        XCTAssertTrue(collector.isEmpty)
    }

    func testURLOnly() {
        var collector = SharedDraftCollector()
        collector.offerURL("https://example.com/a")
        XCTAssertEqual(
            collector.payload,
            SharedDraftPayload(url: "https://example.com/a")
        )
    }

    func testTextOnly() {
        var collector = SharedDraftCollector()
        collector.offerText("  Synthetic note  ")
        XCTAssertEqual(collector.payload, SharedDraftPayload(text: "Synthetic note"))
    }

    func testURLTitleAndText() {
        var collector = SharedDraftCollector()
        collector.offerURL("https://example.com/a")
        collector.offerTitle(" Example article ")
        collector.offerText("Selected\ntext")
        XCTAssertEqual(
            collector.payload,
            SharedDraftPayload(
                url: "https://example.com/a",
                title: "Example article",
                text: "Selected\ntext"
            )
        )
    }

    func testFirstNonEmptyValueWins() {
        var collector = SharedDraftCollector()
        collector.offerTitle("")
        collector.offerTitle("First")
        collector.offerTitle("Second")
        collector.offerURL("https://example.com/a")
        collector.offerURL("https://example.com/b")
        XCTAssertEqual(collector.title, "First")
        XCTAssertEqual(collector.url, "https://example.com/a")
    }

    func testUnsupportedValuesAreIgnored() {
        var collector = SharedDraftCollector()
        collector.offerURL("file:///tmp/secret")
        collector.offerURL("not a link")
        collector.offerTitle("   ")
        collector.offerText("\n")
        XCTAssertTrue(collector.isEmpty)
    }

    func testCRLFIsNormalized() {
        var collector = SharedDraftCollector()
        collector.offerText("line one\r\nline two\rline three")
        XCTAssertEqual(collector.text, "line one\nline two\nline three")
    }

    func testValuesRespectTheEnvelopeLimits() {
        var collector = SharedDraftCollector()
        collector.offerTitle(
            String(repeating: "a", count: ShareHandoffLimits.maxTitleLength + 10)
        )
        collector.offerText(
            String(repeating: "b", count: ShareHandoffLimits.maxTextLength + 10)
        )
        collector.offerURL("https://example.com/" + String(repeating: "c", count: 8 * 1024))
        XCTAssertEqual(collector.title?.count, ShareHandoffLimits.maxTitleLength)
        XCTAssertEqual(collector.text?.count, ShareHandoffLimits.maxTextLength)
        XCTAssertNil(collector.url)
    }
}
