package ru.tinyops.turboist.nativeapp.updates

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.Json
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import ru.tinyops.turboist.nativeapp.BuildConfig
import java.io.IOException
import java.time.Instant
import java.time.format.DateTimeParseException
import javax.inject.Inject
import javax.inject.Singleton

/** A release the app may install, narrowed to the two assets an upgrade needs. */
data class UpdateRelease(
    val version: SemVer,
    val tag: String,
    val name: String,
    val notes: String,
    val pageUrl: String,
    val apkUrl: String,
    val checksumUrl: String,
    val isPrerelease: Boolean,
    val publishedAtEpochMs: Long?,
)

/** Why a check could not produce an answer. */
enum class UpdateFailure {
    /** GitHub could not be reached, or stopped answering mid-request. */
    NETWORK,

    /** GitHub answered with a status the client does not handle. */
    SERVER,

    /** GitHub answered with something that is not the release list. */
    MALFORMED,
}

/** What one request to the release list produced. */
sealed interface ReleaseLookup {
    /** A release newer than the installed one, with the assets to install it. */
    data class Available(
        val release: UpdateRelease,
        val etag: String?,
    ) : ReleaseLookup

    /** The release list was read and holds nothing newer than the installed version. */
    data class UpToDate(
        val etag: String?,
    ) : ReleaseLookup

    /** The cached ETag still describes the release list; nothing was transferred. */
    data object NotModified : ReleaseLookup

    /** GitHub refused the request because this device has asked too often. */
    data class RateLimited(
        val retryAfterSeconds: Long?,
    ) : ReleaseLookup

    data class Failed(
        val failure: UpdateFailure,
    ) : ReleaseLookup
}

/**
 * Where a check asks for the newest release.
 *
 * An interface so the coordinator can be exercised without a server; the app
 * always talks to GitHub through [GitHubReleaseClient].
 */
interface UpdateReleaseSource {
    suspend fun latestRelease(
        currentVersion: SemVer,
        betaChannel: Boolean,
        etag: String?,
    ): ReleaseLookup
}

/**
 * Finds the newest installable release on GitHub Releases.
 *
 * This is deliberately not the app's main HTTP stack: that one is pinned to the
 * user's server and carries their credentials, and a release check must reach
 * GitHub without either. The client is therefore its own, and every request is
 * a plain HTTPS GET with no account attached.
 *
 * Selection follows the channel the user chose. The stable channel accepts only
 * published releases whose tag has no beta suffix; the beta channel accepts both
 * kinds. Either way a release must carry the APK and its checksum, must be
 * newer than the installed version, and is never offered as a downgrade.
 */
@Singleton
class GitHubReleaseClient internal constructor(
    private val http: OkHttpClient,
    private val endpoint: HttpUrl,
    private val userAgent: String,
) : UpdateReleaseSource {
    @Inject
    constructor(
        http: OkHttpClient,
    ) : this(
        http = http,
        endpoint = ENDPOINT.toHttpUrl(),
        userAgent = "Turboist/${BuildConfig.VERSION_NAME}",
    )

    @Suppress("SwallowedException")
    override suspend fun latestRelease(
        currentVersion: SemVer,
        betaChannel: Boolean,
        etag: String?,
    ): ReleaseLookup =
        withContext(Dispatchers.IO) {
            val request =
                Request.Builder()
                    .url(endpoint)
                    .header("Accept", ACCEPT)
                    .header("User-Agent", userAgent)
                    .apply { if (etag != null) header("If-None-Match", etag) }
                    .build()
            try {
                http.newCall(request).execute().use { response ->
                    val newEtag = response.header("ETag")
                    when {
                        response.code == HTTP_NOT_MODIFIED -> ReleaseLookup.NotModified
                        response.code == HTTP_FORBIDDEN || response.code == HTTP_TOO_MANY_REQUESTS ->
                            ReleaseLookup.RateLimited(retryAfterSeconds(response))
                        !response.isSuccessful -> ReleaseLookup.Failed(UpdateFailure.SERVER)
                        else -> parse(response.body.string(), currentVersion, betaChannel, newEtag)
                    }
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (io: IOException) {
                // A failed request is an outcome the check reports, not a defect
                // to propagate: the same screen handles it either way.
                ReleaseLookup.Failed(UpdateFailure.NETWORK)
            }
        }

    @Suppress("SwallowedException")
    private fun parse(
        body: String,
        currentVersion: SemVer,
        betaChannel: Boolean,
        etag: String?,
    ): ReleaseLookup {
        val releases =
            try {
                json.decodeFromString<List<GitHubRelease>>(body)
            } catch (malformed: SerializationException) {
                // Whatever arrived, it is not the release list this client knows.
                return ReleaseLookup.Failed(UpdateFailure.MALFORMED)
            } catch (malformed: IllegalArgumentException) {
                return ReleaseLookup.Failed(UpdateFailure.MALFORMED)
            }
        val newest =
            releases
                .asSequence()
                .mapNotNull { select(it, currentVersion, betaChannel) }
                .maxByOrNull { it.version }
        return if (newest == null) ReleaseLookup.UpToDate(etag) else ReleaseLookup.Available(newest, etag)
    }

    /** The release as an installable update, or null when it is not one. */
    private fun select(
        release: GitHubRelease,
        currentVersion: SemVer,
        betaChannel: Boolean,
    ): UpdateRelease? {
        val version = SemVer.parseOrNull(release.tagName) ?: return null
        val apkName = "$ASSET_PREFIX${release.tagName}$APK_SUFFIX"
        val apkUrl = release.assets.firstOrNull { it.name == apkName }?.browserDownloadUrl?.takeIf { it.isSecure() }
        val checksumUrl =
            release.assets
                .firstOrNull { it.name == "$apkName$CHECKSUM_SUFFIX" }
                ?.browserDownloadUrl
                ?.takeIf { it.isSecure() }
        if (release.draft || !acceptable(release, version, currentVersion, betaChannel)) return null
        if (apkUrl == null || checksumUrl == null) return null
        return UpdateRelease(
            version = version,
            tag = release.tagName,
            name = release.name?.takeIf(String::isNotBlank) ?: release.tagName,
            notes = release.body.orEmpty(),
            pageUrl = release.htmlUrl,
            apkUrl = apkUrl,
            checksumUrl = checksumUrl,
            isPrerelease = version.isPrerelease,
            publishedAtEpochMs = release.publishedAt?.let(::instantMillis),
        )
    }

    /**
     * Whether this release is one the chosen channel may install.
     *
     * The stable channel is the default, and a beta is not a stable release even
     * if GitHub forgot to flag it. Only ever forward as well: a device already on
     * a newer build is done.
     */
    private fun acceptable(
        release: GitHubRelease,
        version: SemVer,
        currentVersion: SemVer,
        betaChannel: Boolean,
    ): Boolean = (betaChannel || (!release.prerelease && !version.isPrerelease)) && version > currentVersion

    /** How long the server asked the client to wait, if it said. */
    private fun retryAfterSeconds(response: Response): Long? {
        response.header("Retry-After")?.toLongOrNull()?.let { return it }
        // GitHub reports the reset instant rather than a delay on quota refusals.
        val resetAtSeconds = response.header("X-RateLimit-Reset")?.toLongOrNull() ?: return null
        return ((resetAtSeconds * MILLIS_PER_SECOND - System.currentTimeMillis()) / MILLIS_PER_SECOND).coerceAtLeast(0)
    }

    private fun String.isSecure(): Boolean = startsWith("https://", ignoreCase = true)

    private fun instantMillis(text: String): Long? =
        try {
            Instant.parse(text).toEpochMilli()
        } catch (malformed: DateTimeParseException) {
            null
        }

    private companion object {
        const val ENDPOINT = "https://api.github.com/repos/lebe-dev/turboist/releases?per_page=20"
        const val ACCEPT = "application/vnd.github+json"
        const val ASSET_PREFIX = "turboist-"
        const val APK_SUFFIX = ".apk"
        const val CHECKSUM_SUFFIX = ".sha256"
        const val HTTP_NOT_MODIFIED = 304
        const val HTTP_FORBIDDEN = 403
        const val HTTP_TOO_MANY_REQUESTS = 429
        const val MILLIS_PER_SECOND = 1000L

        val json: Json = Json { ignoreUnknownKeys = true }
    }
}

/**
 * The dedicated HTTP client for release checks.
 *
 * No interceptor, no cookie jar, no account. Timeouts are short enough that a
 * check run at launch does not keep the process busy when GitHub is slow.
 * Wired in the updates module.
 */
@Serializable
private data class GitHubRelease(
    @SerialName("tag_name") val tagName: String = "",
    val name: String? = null,
    val body: String? = null,
    val draft: Boolean = false,
    val prerelease: Boolean = false,
    @SerialName("published_at") val publishedAt: String? = null,
    @SerialName("html_url") val htmlUrl: String = "",
    val assets: List<GitHubAsset> = emptyList(),
)

@Serializable
private data class GitHubAsset(
    val name: String = "",
    @SerialName("browser_download_url") val browserDownloadUrl: String = "",
)
