package ru.tinyops.turboist.nativeapp.updates

import kotlinx.coroutines.runBlocking
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import okhttp3.OkHttpClient
import java.time.Instant
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertTrue

/**
 * The release list as GitHub serves it, and what this client is willing to offer
 * from it.
 *
 * The cases are the ones that decide whether a correct artifact is installed:
 * the channel, the ordering, the two assets a release must carry, and the
 * refusals that must not be mistaken for "no update".
 */
class GitHubReleaseClientTest {
    private val installed = SemVer.parseOrNull("1.21.0")!!
    private val publishedAtEpochMs = Instant.parse("2026-05-01T10:00:00Z").toEpochMilli()

    @Test
    fun `the stable channel ignores beta releases`() {
        Fixture().use { fixture ->
            fixture.server.enqueue(
                releaseList(
                    release("1.22.0-beta.2", prerelease = true),
                    release("1.22.0"),
                ),
            )

            val lookup = fixture.latest(betaChannel = false)

            val available = assertIs<ReleaseLookup.Available>(lookup)
            assertEquals("1.22.0", available.release.tag)
            assertEquals(SemVer.parseOrNull("1.22.0"), available.release.version)
        }
    }

    @Test
    fun `the stable channel has nothing to offer when only betas exist`() {
        Fixture().use { fixture ->
            fixture.server.enqueue(releaseList(release("1.22.0-beta.2", prerelease = true)))

            assertEquals(ReleaseLookup.UpToDate(etag = null), fixture.latest(betaChannel = false))
        }
    }

    @Test
    fun `the beta channel offers the newest release of either kind`() {
        Fixture().use { fixture ->
            fixture.server.enqueue(
                releaseList(
                    release("1.22.0"),
                    release("1.23.0-beta.10", prerelease = true),
                    release("1.23.0-beta.2", prerelease = true),
                ),
            )

            val lookup = fixture.latest(betaChannel = true)

            val available = assertIs<ReleaseLookup.Available>(lookup)
            assertEquals("1.23.0-beta.10", available.release.tag)
            assertTrue(available.release.isPrerelease)
        }
    }

    @Test
    fun `a release older than the installed build is never offered`() {
        Fixture().use { fixture ->
            fixture.server.enqueue(releaseList(release("1.20.0"), release("1.21.0")))

            assertEquals(ReleaseLookup.UpToDate(etag = null), fixture.latest(betaChannel = true))
        }
    }

    @Test
    fun `only releases with both installable assets are offered`() {
        Fixture().use { fixture ->
            fixture.server.enqueue(
                releaseList(
                    release("1.30.0", draft = true),
                    release("v1.31.0"),
                    release("1.32.0-rc.1"),
                    release("1.33.0", checksumUrl = null),
                    release("1.34.0", apkUrl = null),
                    release("1.35.0", apkUrl = "http://example.test/turboist-1.35.0.apk"),
                    release("1.22.0"),
                ),
            )

            val lookup = fixture.latest(betaChannel = false)

            val available = assertIs<ReleaseLookup.Available>(lookup)
            assertEquals("1.22.0", available.release.tag)
        }
    }

    @Test
    fun `a release carries the links and the wording the screen shows`() {
        Fixture().use { fixture ->
            fixture.server.enqueue(releaseList(release("1.22.0")))

            val available = assertIs<ReleaseLookup.Available>(fixture.latest(betaChannel = false))

            assertEquals("Turboist 1.22.0", available.release.name)
            assertEquals("What changed in 1.22.0", available.release.notes)
            assertEquals("https://github.com/lebe-dev/turboist/releases/tag/1.22.0", available.release.pageUrl)
            assertEquals("https://example.test/turboist-1.22.0.apk", available.release.apkUrl)
            assertEquals("https://example.test/turboist-1.22.0.apk.sha256", available.release.checksumUrl)
            assertEquals(publishedAtEpochMs, available.release.publishedAtEpochMs)
        }
    }

    @Test
    fun `a cached etag makes the next request conditional and a 304 says nothing changed`() {
        Fixture().use { fixture ->
            fixture.server.enqueue(releaseList(release("1.22.0"), etag = "\"etag-1\""))
            fixture.server.enqueue(MockResponse.Builder().code(304).build())

            val first = assertIs<ReleaseLookup.Available>(fixture.latest(betaChannel = false, etag = null))
            assertEquals("\"etag-1\"", first.etag)

            assertEquals(ReleaseLookup.NotModified, fixture.latest(betaChannel = false, etag = first.etag))

            val firstRequest = fixture.server.takeRequest()
            assertEquals("application/vnd.github+json", firstRequest.headers["Accept"])
            assertEquals("Turboist/1.21.0", firstRequest.headers["User-Agent"])
            val path = firstRequest.url.encodedPath + "?" + firstRequest.url.encodedQuery
            assertEquals("/repos/lebe-dev/turboist/releases?per_page=20", path)
            val secondRequest = fixture.server.takeRequest()
            assertEquals("\"etag-1\"", secondRequest.headers["If-None-Match"])
        }
    }

    @Test
    fun `a check with nothing newer still returns the etag to cache`() {
        Fixture().use { fixture ->
            fixture.server.enqueue(releaseList(etag = "\"etag-2\""))

            assertEquals(ReleaseLookup.UpToDate(etag = "\"etag-2\""), fixture.latest(betaChannel = false))
        }
    }

    @Test
    fun `a refused request is reported as rate limiting, whatever the status`() {
        Fixture().use { fixture ->
            fixture.server.enqueue(
                MockResponse
                    .Builder()
                    .code(403)
                    .setHeader("Retry-After", "60")
                    .build(),
            )
            fixture.server.enqueue(
                MockResponse
                    .Builder()
                    .code(429)
                    .setHeader("X-RateLimit-Reset", "${(System.currentTimeMillis() / 1000) + 120}")
                    .build(),
            )

            assertEquals(ReleaseLookup.RateLimited(retryAfterSeconds = 60), fixture.latest(betaChannel = false))
            val second = assertIs<ReleaseLookup.RateLimited>(fixture.latest(betaChannel = false))
            assertTrue(second.retryAfterSeconds!! in 100..120)
        }
    }

    @Test
    fun `a server that cannot be read is a failure, not an empty release list`() {
        Fixture().use { fixture ->
            fixture.server.enqueue(MockResponse.Builder().code(500).build())
            fixture.server.enqueue(MockResponse.Builder().code(200).body("not a release list").build())

            assertEquals(ReleaseLookup.Failed(UpdateFailure.SERVER), fixture.latest(betaChannel = false))
            assertEquals(ReleaseLookup.Failed(UpdateFailure.MALFORMED), fixture.latest(betaChannel = false))
        }
    }

    private inner class Fixture : AutoCloseable {
        val server: MockWebServer = MockWebServer().apply { start() }
        private val client =
            GitHubReleaseClient(
                http = OkHttpClient(),
                endpoint = server.url("/repos/lebe-dev/turboist/releases?per_page=20"),
                userAgent = "Turboist/1.21.0",
            )

        fun latest(
            betaChannel: Boolean,
            etag: String? = null,
        ): ReleaseLookup = runBlocking { client.latestRelease(installed, betaChannel, etag) }

        override fun close() {
            server.close()
        }
    }

    private fun releaseList(
        vararg releases: String,
        etag: String? = null,
    ): MockResponse {
        val builder =
            MockResponse
                .Builder()
                .code(200)
                .setHeader("Content-Type", "application/json")
                .body(releases.joinToString(prefix = "[", postfix = "]"))
        if (etag != null) builder.setHeader("ETag", etag)
        return builder.build()
    }

    private fun release(
        tag: String,
        draft: Boolean = false,
        prerelease: Boolean = false,
        apkUrl: String? = "https://example.test/turboist-$tag.apk",
        checksumUrl: String? = "https://example.test/turboist-$tag.apk.sha256",
    ): String {
        val assets =
            buildList {
                if (apkUrl != null) add(asset("turboist-$tag.apk", apkUrl))
                if (checksumUrl != null) add(asset("turboist-$tag.apk.sha256", checksumUrl))
            }
        return """
            {
              "tag_name": "$tag",
              "name": "Turboist $tag",
              "body": "What changed in $tag",
              "draft": $draft,
              "prerelease": $prerelease,
              "published_at": "2026-05-01T10:00:00Z",
              "html_url": "https://github.com/lebe-dev/turboist/releases/tag/$tag",
              "assets": [${assets.joinToString(",")}]
            }
            """.trimIndent()
    }

    private fun asset(
        name: String,
        url: String,
    ): String = """{"name":"$name","browser_download_url":"$url"}"""
}
