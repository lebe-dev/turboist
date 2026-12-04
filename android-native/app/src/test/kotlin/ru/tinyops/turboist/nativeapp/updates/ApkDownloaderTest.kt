package ru.tinyops.turboist.nativeapp.updates

import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.runBlocking
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import okhttp3.OkHttpClient
import org.junit.Rule
import org.junit.rules.TemporaryFolder
import java.io.File
import java.security.MessageDigest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * The download as the app performs it: over HTTP in these tests, which is why
 * they drive the constructor that lets them say so. The HTTPS refusal itself is
 * checked with the production setting.
 */
class ApkDownloaderTest {
    @get:Rule
    val folder = TemporaryFolder()

    private val cache: File by lazy { File(folder.root, "updates") }

    @Test
    fun `progress is reported while the apk streams`() =
        runBlocking<Unit> {
            val server = MockWebServer().apply { start() }
            try {
                val body = "a".repeat(APK_BYTES)
                server.serve(body)
                val release = release(server)

                val states = downloader().download(release).toList()

                val progress = states.filterIsInstance<UpdateDownloadState.Downloading>()
                assertEquals(0L, progress.first().downloadedBytes)
                assertTrue(progress.any { it.downloadedBytes > 0 && it.downloadedBytes < body.length })
                assertIs<UpdateDownloadState.Verified>(states.last())
            } finally {
                server.close()
            }
        }

    @Test
    fun `a matching checksum leaves the apk named after its version`() =
        runBlocking<Unit> {
            val server = MockWebServer().apply { start() }
            try {
                val body = "the apk"
                server.serve(body)
                val release = release(server)

                val states = downloader().download(release).toList()

                val verified = assertIs<UpdateDownloadState.Verified>(states.last())
                assertEquals("turboist-1.22.0.apk", verified.file.name)
                assertEquals(body, verified.file.readText())
                assertEquals("/turboist-1.22.0.apk.sha256", server.takeRequest().url.encodedPath)
                assertEquals("/turboist-1.22.0.apk", server.takeRequest().url.encodedPath)
            } finally {
                server.close()
            }
        }

    @Test
    fun `a mismatched checksum deletes the download`() =
        runBlocking<Unit> {
            val server = MockWebServer().apply { start() }
            try {
                server.serve("one apk", digest = sha256("another apk"))

                val states = downloader().download(release(server)).toList()

                assertEquals(UpdateDownloadState.Failed(UpdateDownloadFailure.INTEGRITY), states.last())
                assertTrue(cache.listFiles().orEmpty().isEmpty())
            } finally {
                server.close()
            }
        }

    @Test
    fun `a non-https release is refused before anything is requested`() =
        runBlocking<Unit> {
            val server = MockWebServer().apply { start() }
            try {
                server.serve("the apk")

                val states = downloader(httpsOnly = true).download(release(server)).toList()

                assertEquals(UpdateDownloadState.Failed(UpdateDownloadFailure.INSECURE_URL), states.last())
                assertEquals(0, server.requestCount)
            } finally {
                server.close()
            }
        }

    @Test
    fun `stale files are gone before the new apk arrives`() =
        runBlocking<Unit> {
            val server = MockWebServer().apply { start() }
            try {
                cache.mkdirs()
                val staleApk = File(cache, "turboist-1.20.0.apk").apply { writeText("old") }
                val stalePartial = File(cache, "turboist-1.21.0.apk.part").apply { writeText("partial") }
                server.serve("the apk")

                val states = downloader().download(release(server)).toList()

                assertIs<UpdateDownloadState.Verified>(states.last())
                assertFalse(staleApk.exists())
                assertFalse(stalePartial.exists())
                assertEquals(listOf("turboist-1.22.0.apk"), cache.list().orEmpty().sorted())
            } finally {
                server.close()
            }
        }

    @Test
    fun `a checksum that cannot be fetched leaves nothing behind`() =
        runBlocking<Unit> {
            val server = MockWebServer().apply { start() }
            try {
                server.enqueue(MockResponse.Builder().code(500).build())

                val states = downloader().download(release(server)).toList()

                assertEquals(UpdateDownloadState.Failed(UpdateDownloadFailure.NETWORK), states.last())
                assertTrue(cache.listFiles().orEmpty().isEmpty())
            } finally {
                server.close()
            }
        }

    @Test
    fun `the checksum line is read in the shasum format`() {
        val digest = "a".repeat(64)

        assertEquals(digest, parseSha256Checksum("$digest  turboist-1.22.0.apk\n"))
        assertEquals(digest, parseSha256Checksum("$digest\n"))
        assertEquals(digest, parseSha256Checksum(digest.uppercase()))
        assertNull(parseSha256Checksum(""))
        assertNull(parseSha256Checksum("${digest}0  turboist-1.22.0.apk"))
        assertNull(parseSha256Checksum("not a digest"))
    }

    private fun downloader(httpsOnly: Boolean = false): ApkDownloader =
        ApkDownloader(
            http = OkHttpClient(),
            directory = cache,
            userAgent = "Turboist/test",
            httpsOnly = httpsOnly,
        )

    private fun release(server: MockWebServer): UpdateRelease =
        UpdateRelease(
            version = SemVer.parseOrNull("1.22.0")!!,
            tag = "1.22.0",
            name = "Turboist 1.22.0",
            notes = "notes",
            pageUrl = "https://github.com/lebe-dev/turboist/releases/tag/1.22.0",
            apkUrl = server.url("/turboist-1.22.0.apk").toString(),
            checksumUrl = server.url("/turboist-1.22.0.apk.sha256").toString(),
            isPrerelease = false,
            publishedAtEpochMs = null,
        )

    private fun MockWebServer.serve(
        body: String,
        digest: String = sha256(body),
    ) {
        enqueue(
            MockResponse
                .Builder()
                .code(200)
                .body("$digest  turboist-1.22.0.apk\n")
                .build(),
        )
        enqueue(MockResponse.Builder().code(200).body(body).build())
    }

    private fun sha256(text: String): String =
        MessageDigest
            .getInstance("SHA-256")
            .digest(text.toByteArray())
            .joinToString("") { "%02x".format(it) }

    private companion object {
        /** Enough for the progress step to be crossed more than once. */
        const val APK_BYTES = 300_000
    }
}
