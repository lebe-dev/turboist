package ru.tinyops.turboist.nativeapp.updates

import android.content.Intent
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withTimeout
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import okhttp3.OkHttpClient
import org.junit.Rule
import org.junit.rules.TemporaryFolder
import ru.tinyops.turboist.nativeapp.di.SelfUpdateEnabled
import java.io.File
import java.security.MessageDigest
import java.util.concurrent.TimeUnit
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertSame
import kotlin.test.assertTrue

/**
 * The policy around a check: who may ask, when the answer is kept, and what the
 * user is allowed to turn off.
 *
 * The requests themselves are settled elsewhere; what is pinned here is that a
 * check happens only under the conditions the switches promise, and that coming
 * to the front does not turn into a request every time the user picks the phone
 * up.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class UpdateCoordinatorTest {
    @get:Rule
    val folder = TemporaryFolder()

    private val update =
        UpdateRelease(
            version = SemVer.parseOrNull("1.22.0")!!,
            tag = "1.22.0",
            name = "Turboist 1.22.0",
            notes = "notes",
            pageUrl = "https://github.com/lebe-dev/turboist/releases/tag/1.22.0",
            apkUrl = "https://example.test/turboist-1.22.0.apk",
            checksumUrl = "https://example.test/turboist-1.22.0.apk.sha256",
            isPrerelease = false,
            publishedAtEpochMs = null,
        )

    @Test
    fun `a manual check runs with automatic checks off`() =
        runTest {
            val fixture = Fixture(backgroundScope, answer = ReleaseLookup.Available(update, "\"etag\""))
            fixture.coordinator.start()
            runCurrent()

            val state = fixture.coordinator.checkNow()

            assertIs<UpdateCheckState.Available>(state)
            assertEquals(1, fixture.source.calls)
            assertFalse(fixture.schedule.scheduled)
            assertEquals("\"etag\"", fixture.preferences.read().etag)
            assertTrue(fixture.preferences.read().lastCheckedAtEpochMs != null)
        }

    @Test
    fun `a build that cannot install its own update never checks and never schedules`() =
        runTest {
            val fixture =
                Fixture(
                    backgroundScope,
                    enabled = false,
                    initial = UpdateSettings(autoCheck = true),
                    answer = ReleaseLookup.Available(update, "\"etag\""),
                )

            fixture.coordinator.start()
            runCurrent()
            assertEquals(UpdateCheckState.Idle, fixture.coordinator.checkNow())
            fixture.coordinator.runScheduledCheck()
            fixture.foreground.value = true
            runCurrent()

            assertEquals(0, fixture.source.calls)
            assertFalse(fixture.schedule.scheduled)
            assertTrue(fixture.schedule.stopped > 0)
        }

    @Test
    fun `the repeating check is armed only while automatic checks are on`() =
        runTest {
            val fixture = Fixture(backgroundScope, initial = UpdateSettings(autoCheck = true))

            fixture.coordinator.start()
            runCurrent()
            assertTrue(fixture.schedule.scheduled)

            fixture.preferences.setAutoCheck(false)
            runCurrent()
            assertFalse(fixture.schedule.scheduled)
        }

    @Test
    fun `a stale foreground check is skipped`() =
        runTest {
            val fixture =
                Fixture(
                    backgroundScope,
                    initial =
                        UpdateSettings(
                            autoCheck = true,
                            lastCheckedAtEpochMs = System.currentTimeMillis() - TimeUnit.HOURS.toMillis(1),
                        ),
                )

            fixture.coordinator.start()
            runCurrent()
            fixture.foreground.value = true
            runCurrent()

            assertEquals(0, fixture.source.calls)
        }

    @Test
    fun `an old foreground check runs once`() =
        runTest {
            val fixture =
                Fixture(
                    backgroundScope,
                    initial =
                        UpdateSettings(
                            autoCheck = true,
                            lastCheckedAtEpochMs = System.currentTimeMillis() - TimeUnit.HOURS.toMillis(7),
                        ),
                )

            fixture.coordinator.start()
            runCurrent()
            fixture.foreground.value = true
            runCurrent()

            assertEquals(1, fixture.source.calls)
            // The check writes its own timestamp, so a second arrival is throttled.
            fixture.foreground.value = false
            fixture.foreground.value = true
            runCurrent()
            assertEquals(1, fixture.source.calls)
        }

    @Test
    fun `a scheduled run stays quiet when automatic checks were turned off`() =
        runTest {
            val fixture = Fixture(backgroundScope, initial = UpdateSettings(autoCheck = false))

            fixture.coordinator.runScheduledCheck()

            assertEquals(0, fixture.source.calls)
        }

    @Test
    fun `a scheduled run checks when automatic checks are on`() =
        runTest {
            val fixture = Fixture(backgroundScope, initial = UpdateSettings(autoCheck = true))

            fixture.coordinator.runScheduledCheck()

            assertEquals(1, fixture.source.calls)
        }

    @Test
    fun `the switches and the cached etag reach the request`() =
        runTest {
            val fixture =
                Fixture(
                    backgroundScope,
                    initial = UpdateSettings(betaChannel = true, etag = "\"cached\""),
                    answer = ReleaseLookup.Available(update, "\"fresh\""),
                )

            fixture.coordinator.checkNow()

            assertTrue(fixture.source.requestedBetaChannel!!)
            assertEquals("\"cached\"", fixture.source.requestedEtag)
            assertEquals(SemVer.parseOrNull("1.21.0"), fixture.source.requestedVersion)
            assertEquals("\"fresh\"", fixture.preferences.read().etag)
        }

    @Test
    fun `a dismissed version is not offered again`() =
        runTest {
            val fixture =
                Fixture(
                    backgroundScope,
                    initial = UpdateSettings(skippedVersion = "1.22.0"),
                    answer = ReleaseLookup.Available(update, null),
                )

            assertEquals(UpdateCheckState.UpToDate, fixture.coordinator.checkNow())
        }

    @Test
    fun `dismissing the offered version stores it and clears the offer`() =
        runTest {
            val fixture = Fixture(backgroundScope, answer = ReleaseLookup.Available(update, null))
            assertIs<UpdateCheckState.Available>(fixture.coordinator.checkNow())

            fixture.coordinator.skip(update.version)

            assertEquals("1.22.0", fixture.preferences.read().skippedVersion)
            assertEquals(UpdateCheckState.UpToDate, fixture.coordinator.state.value)
        }

    @Test
    fun `a not-modified answer keeps what the previous check found`() =
        runTest {
            val fixture = Fixture(backgroundScope, answer = ReleaseLookup.Available(update, "\"etag\""))
            val offered = assertIs<UpdateCheckState.Available>(fixture.coordinator.checkNow())

            fixture.source.answer = ReleaseLookup.NotModified
            fixture.preferences.setSkippedVersion(null)
            val again = fixture.coordinator.checkNow()

            assertEquals(offered, again)
            assertTrue(fixture.preferences.read().lastCheckedAtEpochMs != null)
        }

    @Test
    fun `a refusal and a failure are states the screen can tell apart`() =
        runTest {
            val fixture = Fixture(backgroundScope, answer = ReleaseLookup.RateLimited(retryAfterSeconds = 60))
            assertEquals(UpdateCheckState.RateLimited(60), fixture.coordinator.checkNow())

            fixture.source.answer = ReleaseLookup.Failed(UpdateFailure.NETWORK)
            assertEquals(UpdateCheckState.Failed(UpdateFailure.NETWORK), fixture.coordinator.checkNow())
        }

    @Test
    fun `an up-to-date answer leaves nothing to offer`() =
        runTest {
            val fixture = Fixture(backgroundScope, answer = ReleaseLookup.UpToDate(etag = "\"etag\""))

            assertEquals(UpdateCheckState.UpToDate, fixture.coordinator.checkNow())
            assertNull(fixture.preferences.read().skippedVersion)
        }

    @Test
    fun `an install downloads, verifies and hands the file to the installer`() =
        runBlocking<Unit> {
            val server = MockWebServer().apply { start() }
            val scope = CoroutineScope(Dispatchers.Default + SupervisorJob())
            try {
                server.serve("the apk")
                val fixture = Fixture(scope)
                val release = releaseOn(server)

                fixture.coordinator.downloadAndInstall(release)

                val ready =
                    assertIs<UpdateInstallState.ReadyToInstall>(
                        withTimeout(TEST_TIMEOUT_MILLIS) {
                            fixture.coordinator.install.first { it is UpdateInstallState.ReadyToInstall }
                        },
                    )
                assertEquals(release.version, ready.version)
                assertSame(fixture.platform.installIntent, ready.installIntent)
                assertEquals("turboist-1.22.0.apk", fixture.platform.installedFile?.name)
            } finally {
                scope.cancel()
                server.close()
            }
        }

    @Test
    fun `a missing install permission is reported and retried`() =
        runBlocking<Unit> {
            val server = MockWebServer().apply { start() }
            val scope = CoroutineScope(Dispatchers.Default + SupervisorJob())
            try {
                server.serve("the apk")
                val fixture = Fixture(scope, permitted = false)
                val release = releaseOn(server)
                fixture.coordinator.downloadAndInstall(release)

                val needs =
                    assertIs<UpdateInstallState.NeedsPermission>(
                        withTimeout(TEST_TIMEOUT_MILLIS) {
                            fixture.coordinator.install.first { it is UpdateInstallState.NeedsPermission }
                        },
                    )
                assertSame(fixture.platform.settingsIntent, needs.settingsIntent)

                fixture.platform.permitted = true
                fixture.coordinator.downloadAndInstall(release)

                val ready = assertIs<UpdateInstallState.ReadyToInstall>(fixture.coordinator.install.value)
                assertSame(fixture.platform.installIntent, ready.installIntent)
                assertEquals("turboist-1.22.0.apk", fixture.platform.installedFile?.name)
            } finally {
                scope.cancel()
                server.close()
            }
        }

    private fun releaseOn(server: MockWebServer): UpdateRelease =
        update.copy(
            apkUrl = server.url("/turboist-1.22.0.apk").toString(),
            checksumUrl = server.url("/turboist-1.22.0.apk.sha256").toString(),
        )

    private fun MockWebServer.serve(body: String) {
        val digest =
            MessageDigest
                .getInstance("SHA-256")
                .digest(body.toByteArray())
                .joinToString("") { "%02x".format(it) }
        enqueue(MockResponse.Builder().code(200).body("$digest  turboist-1.22.0.apk\n").build())
        enqueue(MockResponse.Builder().code(200).body(body).build())
    }

    private inner class Fixture(
        scope: CoroutineScope,
        enabled: Boolean = true,
        initial: UpdateSettings = UpdateSettings(),
        answer: ReleaseLookup = ReleaseLookup.UpToDate(etag = null),
        permitted: Boolean = true,
    ) {
        val preferences = InMemoryPreferences(initial)
        val source = FakeSource(answer)
        val schedule = FakeSchedule()
        val foreground = MutableStateFlow(false)
        val platform = FakeInstallPlatform(permitted)
        val coordinator =
            UpdateCoordinator(
                source = source,
                preferences = preferences,
                schedule = schedule,
                selfUpdateAllowed = SelfUpdateEnabled(enabled),
                downloader =
                    ApkDownloader(
                        http = OkHttpClient(),
                        directory = File(folder.root, "updates"),
                        userAgent = "Turboist/test",
                        httpsOnly = false,
                    ),
                installer = ApkInstaller(platform),
                currentVersion = SemVer.parseOrNull("1.21.0")!!,
                foreground = foreground,
                scope = scope,
            )
    }

    private class FakeInstallPlatform(
        var permitted: Boolean,
    ) : InstallPlatform {
        val settingsIntent = Intent()
        val installIntent = Intent()
        var installedFile: File? = null

        override fun canRequestPackageInstalls(): Boolean = permitted

        override fun unknownSourcesSettingsIntent(): Intent = settingsIntent

        override fun installIntent(apk: File): Intent {
            installedFile = apk
            return installIntent
        }
    }

    private class InMemoryPreferences(
        initial: UpdateSettings,
    ) : UpdatePreferences {
        private val current = MutableStateFlow(initial)

        override val settings: Flow<UpdateSettings> = current

        override suspend fun read(): UpdateSettings = current.value

        override suspend fun setAutoCheck(enabled: Boolean) {
            current.update { it.copy(autoCheck = enabled) }
        }

        override suspend fun setBetaChannel(enabled: Boolean) {
            current.update { it.copy(betaChannel = enabled) }
        }

        override suspend fun recordCheck(
            checkedAtEpochMs: Long,
            etag: String?,
        ) {
            current.update { it.copy(lastCheckedAtEpochMs = checkedAtEpochMs, etag = etag ?: it.etag) }
        }

        override suspend fun setSkippedVersion(version: String?) {
            current.update { it.copy(skippedVersion = version) }
        }
    }

    private class FakeSource(
        var answer: ReleaseLookup,
    ) : UpdateReleaseSource {
        var calls: Int = 0
        var requestedVersion: SemVer? = null
        var requestedBetaChannel: Boolean? = null
        var requestedEtag: String? = null

        override suspend fun latestRelease(
            currentVersion: SemVer,
            betaChannel: Boolean,
            etag: String?,
        ): ReleaseLookup {
            calls += 1
            requestedVersion = currentVersion
            requestedBetaChannel = betaChannel
            requestedEtag = etag
            return answer
        }
    }

    private class FakeSchedule : UpdateSchedule {
        var scheduled: Boolean = false
        var stopped: Int = 0

        override fun keepChecking() {
            scheduled = true
        }

        override fun stopChecking() {
            scheduled = false
            stopped += 1
        }
    }

    private companion object {
        const val TEST_TIMEOUT_MILLIS = 10_000L
    }
}
