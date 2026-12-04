package ru.tinyops.turboist.nativeapp.updates

import android.content.Context
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.flowOn
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import ru.tinyops.turboist.nativeapp.BuildConfig
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.security.MessageDigest
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Singleton

/** Progress and outcome of a release download. */
sealed interface UpdateDownloadState {
    /** Bytes have arrived; [totalBytes] is null when the server did not say how many there are. */
    data class Downloading(
        val downloadedBytes: Long,
        val totalBytes: Long?,
    ) : UpdateDownloadState

    /** The whole file has arrived and its SHA-256 is being checked. */
    data class Verifying(
        val totalBytes: Long,
    ) : UpdateDownloadState

    /** The file is in the cache, named after its version, and its digest matched. */
    data class Verified(
        val file: File,
    ) : UpdateDownloadState

    /** The download did not produce a file that may be installed. */
    data class Failed(
        val failure: UpdateDownloadFailure,
    ) : UpdateDownloadState
}

/** Why a release could not be downloaded or verified. */
enum class UpdateDownloadFailure {
    /** A release URL was not HTTPS, so no request was made. */
    INSECURE_URL,

    /** The checksum or the APK could not be transferred. */
    NETWORK,

    /** The checksum file was unreadable or did not hold a SHA-256 digest. */
    CHECKSUM,

    /** The APK arrived but its digest did not match. */
    INTEGRITY,

    /** The cache could not be written. */
    STORAGE,
}

/**
 * Downloads a release APK and proves it is the one the release published.
 *
 * The download goes to a temporary file in the app cache. The SHA-256 is computed
 * while the bytes arrive, and the file is named after its version only once the
 * digest matches; anything else is deleted before the failure is reported, so an
 * unverified or half-written APK is never left where the installer could reach it.
 *
 * Only HTTPS release URLs are accepted. The checksum is the format `shasum -a 256`
 * writes: a 64 character hex digest, optionally followed by the asset name.
 */
@Singleton
class ApkDownloader
    internal constructor(
        private val http: OkHttpClient,
        private val directory: File,
        private val userAgent: String,
        private val httpsOnly: Boolean,
    ) {
        @Inject
        constructor(
            @ApplicationContext context: Context,
            http: OkHttpClient,
        ) : this(
            // An APK takes longer than the release check the shared client is
            // tuned for, so the call as a whole may not time out; a single read
            // still can, because a stalled connection is not progress.
            http =
                http
                    .newBuilder()
                    .readTimeout(DOWNLOAD_READ_TIMEOUT_SECONDS, TimeUnit.SECONDS)
                    .callTimeout(DOWNLOAD_CALL_TIMEOUT_SECONDS, TimeUnit.SECONDS)
                    .build(),
            directory = File(context.cacheDir, CACHE_DIRECTORY),
            userAgent = "Turboist/${BuildConfig.VERSION_NAME}",
            httpsOnly = true,
        )

        /**
         * Downloads and verifies [release], reporting how far it has got.
         *
         * The flow is cold: collecting it again downloads again. It emits
         * [UpdateDownloadState.Downloading] and [UpdateDownloadState.Verifying] while
         * working and finishes with exactly one [UpdateDownloadState.Verified] or
         * [UpdateDownloadState.Failed].
         */
        fun download(release: UpdateRelease): Flow<UpdateDownloadState> =
            flow {
                emit(downloadToCache(release) { emit(it) })
            }.flowOn(Dispatchers.IO)

        private suspend fun downloadToCache(
            release: UpdateRelease,
            report: suspend (UpdateDownloadState) -> Unit,
        ): UpdateDownloadState {
            if (httpsOnly && !release.isSecure()) {
                return UpdateDownloadState.Failed(UpdateDownloadFailure.INSECURE_URL)
            }
            val cache = preparedCache() ?: return UpdateDownloadState.Failed(UpdateDownloadFailure.STORAGE)
            return when (val expected = expectedDigest(release.checksumUrl)) {
                is ExpectedDigest.Known -> store(release, expected.value, cache, report)
                ExpectedDigest.Malformed -> UpdateDownloadState.Failed(UpdateDownloadFailure.CHECKSUM)
                ExpectedDigest.Unreachable -> UpdateDownloadState.Failed(UpdateDownloadFailure.NETWORK)
            }
        }

        /**
         * The cache directory, emptied of whatever an earlier attempt left.
         *
         * A file from a previous release has no use here and would only be found
         * by a later scan, so it goes before the new download starts.
         */
        private fun preparedCache(): File? {
            if (!directory.isDirectory && !directory.mkdirs()) return null
            directory.listFiles()?.forEach { stale ->
                if (stale.isDirectory) stale.deleteRecursively() else stale.delete()
            }
            return directory
        }

        /** The digest the release published, or why it could not be read. */
        private fun expectedDigest(url: String): ExpectedDigest =
            try {
                val request = Request.Builder().url(url).header("User-Agent", userAgent).build()
                http.newCall(request).execute().use { response ->
                    when {
                        !response.isSuccessful -> ExpectedDigest.Unreachable
                        response.body.contentLength() > MAX_CHECKSUM_BYTES -> ExpectedDigest.Malformed
                        else -> {
                            parseSha256Checksum(response.body.string())
                                ?.let(ExpectedDigest::Known)
                                ?: ExpectedDigest.Malformed
                        }
                    }
                }
            } catch (_: IOException) {
                // A checksum that cannot be fetched is a failed download, not an
                // exception the screen has to handle separately.
                ExpectedDigest.Unreachable
            }

        /** Streams the APK into the cache and moves it into place once it is proven. */
        private suspend fun store(
            release: UpdateRelease,
            expected: String,
            cache: File,
            report: suspend (UpdateDownloadState) -> Unit,
        ): UpdateDownloadState {
            val temporary = File(cache, "$ASSET_PREFIX${release.version}$TEMPORARY_SUFFIX")
            val target = File(cache, "$ASSET_PREFIX${release.version}$APK_SUFFIX")
            return try {
                val digest = MessageDigest.getInstance(SHA_256)
                val written = transfer(release.apkUrl, temporary, digest, report)
                report(UpdateDownloadState.Verifying(written))
                if (digest.digest().toHex() == expected) {
                    moveIntoPlace(temporary, target)
                } else {
                    temporary.delete()
                    UpdateDownloadState.Failed(UpdateDownloadFailure.INTEGRITY)
                }
            } catch (cancelled: CancellationException) {
                temporary.delete()
                throw cancelled
            } catch (_: IOException) {
                temporary.delete()
                UpdateDownloadState.Failed(UpdateDownloadFailure.NETWORK)
            }
        }

        /** Copies the response body onto [destination] and says how far it has got. */
        private suspend fun transfer(
            url: String,
            destination: File,
            digest: MessageDigest,
            report: suspend (UpdateDownloadState) -> Unit,
        ): Long {
            val request =
                Request
                    .Builder()
                    .url(url)
                    .header("User-Agent", userAgent)
                    .header("Accept", APK_MIME_TYPE)
                    .build()
            http.newCall(request).execute().use { response ->
                if (!response.isSuccessful) throw IOException("The APK download answered ${response.code}")
                val total = response.body.contentLength().takeIf { it >= 0 }
                report(UpdateDownloadState.Downloading(0, total))
                var written = 0L
                response.body.byteStream().use { input ->
                    FileOutputStream(destination).buffered().use { output ->
                        written = copy(input, output, digest, total, report)
                    }
                }
                report(UpdateDownloadState.Downloading(written, total))
                return written
            }
        }

        private suspend fun copy(
            input: InputStream,
            output: OutputStream,
            digest: MessageDigest,
            total: Long?,
            report: suspend (UpdateDownloadState) -> Unit,
        ): Long {
            val buffer = ByteArray(BUFFER_BYTES)
            var written = 0L
            var lastReported = 0L
            while (true) {
                currentCoroutineContext().ensureActive()
                val read = input.read(buffer)
                if (read < 0) return written
                output.write(buffer, 0, read)
                digest.update(buffer, 0, read)
                written += read
                if (written - lastReported >= PROGRESS_STEP_BYTES) {
                    lastReported = written
                    report(UpdateDownloadState.Downloading(written, total))
                }
            }
        }

        private fun moveIntoPlace(
            temporary: File,
            target: File,
        ): UpdateDownloadState {
            if (temporary.renameTo(target)) return UpdateDownloadState.Verified(target)
            temporary.delete()
            return UpdateDownloadState.Failed(UpdateDownloadFailure.STORAGE)
        }

        private fun UpdateRelease.isSecure(): Boolean =
            apkUrl.toHttpUrlOrNull()?.isHttps == true && checksumUrl.toHttpUrlOrNull()?.isHttps == true

        private fun ByteArray.toHex(): String = joinToString("") { "%02x".format(it) }

        private sealed interface ExpectedDigest {
            data class Known(
                val value: String,
            ) : ExpectedDigest

            data object Unreachable : ExpectedDigest

            data object Malformed : ExpectedDigest
        }

        private companion object {
            const val CACHE_DIRECTORY = "updates"
            const val ASSET_PREFIX = "turboist-"
            const val APK_SUFFIX = ".apk"
            const val TEMPORARY_SUFFIX = ".apk.part"
            const val SHA_256 = "SHA-256"
            const val APK_MIME_TYPE = "application/vnd.android.package-archive"
            const val BUFFER_BYTES = 64 * 1024
            const val PROGRESS_STEP_BYTES = 128L * 1024
            const val MAX_CHECKSUM_BYTES = 4096L
            const val DOWNLOAD_READ_TIMEOUT_SECONDS = 60L
            const val DOWNLOAD_CALL_TIMEOUT_SECONDS = 0L
        }
    }

/**
 * Reads the digest from a `shasum -a 256` line: 64 hex characters, optionally
 * followed by whitespace and the asset name. The digest is returned in lowercase,
 * or null when the text is not such a line.
 */
internal fun parseSha256Checksum(text: String): String? {
    val line = text.lineSequence().firstOrNull(String::isNotBlank)?.trim() ?: return null
    val value = line.substringBefore(' ').substringBefore('\t').lowercase()
    if (value.length != SHA256_HEX_LENGTH) return null
    return value.takeIf { digest -> digest.all { it in '0'..'9' || it in 'a'..'f' } }
}

private const val SHA256_HEX_LENGTH = 64
