package ru.tinyops.turboist.nativeapp.updates

import android.app.Application
import android.content.Intent
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isToggleable
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.ui.theme.TurboistTheme
import ru.tinyops.turboist.nativeapp.updates.ui.UpdateSettingsGroup
import kotlin.test.assertEquals

/**
 * The update rows as they are drawn.
 *
 * The coordinator is checked on its own elsewhere. What is left here is what the
 * rows are for: that both switches start off and report the value they would
 * become, that a manual check is always offered, that an offered release can be
 * installed or put off, and that Android's unknown-sources permission is asked
 * for with the screen the installer named.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], qualifiers = "w411dp-h891dp", application = Application::class)
class UpdateSettingsGroupUiTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun `both switches are off until the user turns them on`() {
        show(UpdateUiState(enabled = true, currentVersion = "1.21.0"))

        compose.onNode(hasText(text(R.string.settings_updates_autoCheckLabel)) and isToggleable()).assertIsOff()
        compose.onNode(hasText(text(R.string.settings_updates_betaLabel)) and isToggleable()).assertIsOff()
    }

    @Test
    fun `a switch reports the value it would become`() {
        val changes = mutableListOf<Boolean>()
        show(
            UpdateUiState(enabled = true, autoCheck = false),
            callbacks = UpdateCallbacks(onSetAutoCheck = { changes += it }),
        )

        compose.onNode(hasText(text(R.string.settings_updates_autoCheckLabel)) and isToggleable()).performClick()

        assertEquals(listOf(true), changes)
    }

    @Test
    fun `a manual check is offered whatever the automatic switch says`() {
        var checks = 0
        show(
            UpdateUiState(enabled = true, autoCheck = false),
            callbacks = UpdateCallbacks(onCheckNow = { checks++ }),
        )

        compose.onNode(hasText(text(R.string.settings_updates_checkNow)) and hasClickAction()).performClick()

        assertEquals(1, checks)
    }

    @Test
    fun `an offered release shows its version, badge, notes and actions`() {
        val release = release("1.22.0-beta.1")
        var installed: UpdateRelease? = null
        var dismissed: UpdateRelease? = null
        show(
            UpdateUiState(enabled = true, check = UpdateCheckState.Available(release)),
            callbacks = UpdateCallbacks(onInstall = { installed = it }, onLater = { dismissed = it }),
        )

        compose
            .onNodeWithText(text(R.string.settings_updates_available_version, release.version.toString()))
            .assertIsDisplayed()
        compose.onNodeWithText(text(R.string.settings_updates_available_betaBadge)).assertIsDisplayed()
        compose.onNodeWithText(text(R.string.settings_updates_available_releaseNotes)).assertIsDisplayed()

        compose.onNodeWithText(text(R.string.settings_updates_available_install)).performClick()
        compose.onNodeWithText(text(R.string.settings_updates_available_later)).performClick()

        assertEquals(release, installed)
        assertEquals(release, dismissed)
    }

    @Test
    fun `download progress is the bytes that have arrived`() {
        val release = release("1.22.0")
        show(
            UpdateUiState(
                enabled = true,
                check = UpdateCheckState.Available(release),
                install = UpdateInstallState.Downloading(release.version, downloadedBytes = 512, totalBytes = 1024),
            ),
        )

        compose.onNodeWithText(text(R.string.settings_updates_downloading, 50)).assertIsDisplayed()
    }

    @Test
    fun `unknown sources are asked for with the screen the installer named`() {
        val release = release("1.22.0")
        val settingsIntent = Intent("test.unknown.sources")
        var launched: Intent? = null
        show(
            UpdateUiState(
                enabled = true,
                check = UpdateCheckState.Available(release),
                install = UpdateInstallState.NeedsPermission(release.version, settingsIntent),
            ),
            callbacks = UpdateCallbacks(onLaunchIntent = { launched = it }),
        )

        compose.onNodeWithText(text(R.string.settings_updates_unknownSources)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(text(R.string.settings_updates_openSystemSettings)).performClick()

        assertEquals(settingsIntent, launched)
    }

    @Test
    fun `a failed download says so and offers another try`() {
        val release = release("1.22.0")
        var installed: UpdateRelease? = null
        show(
            UpdateUiState(
                enabled = true,
                check = UpdateCheckState.Available(release),
                install = UpdateInstallState.Failed(UpdateDownloadFailure.INTEGRITY),
            ),
            callbacks = UpdateCallbacks(onInstall = { installed = it }),
        )

        compose.onNodeWithText(text(R.string.settings_updates_verifyFailed)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(text(R.string.app_retry)).performClick()

        assertEquals(release, installed)
    }

    @Test
    fun `a build that cannot install itself draws no update rows`() {
        show(UpdateUiState(enabled = false))

        compose.onNodeWithText(text(R.string.settings_updates_heading)).assertDoesNotExist()
        compose.onNodeWithText(text(R.string.settings_updates_autoCheckLabel)).assertDoesNotExist()
    }

    private fun show(
        state: UpdateUiState,
        callbacks: UpdateCallbacks = UpdateCallbacks(),
    ) {
        compose.setContent {
            TurboistTheme {
                Column(modifier = Modifier.verticalScroll(rememberScrollState())) {
                    UpdateSettingsGroup(state = state, callbacks = callbacks)
                }
            }
        }
        compose.waitForIdle()
    }

    private fun text(
        resId: Int,
        vararg arguments: Any,
    ): String = RuntimeEnvironment.getApplication().getString(resId, *arguments)

    private fun release(version: String): UpdateRelease {
        val parsed = SemVer.parseOrNull(version) ?: error("not a version: $version")
        return UpdateRelease(
            version = parsed,
            tag = version,
            name = version,
            notes = "",
            pageUrl = "https://example.test/releases/$version",
            apkUrl = "https://example.test/turboist-$version.apk",
            checksumUrl = "https://example.test/turboist-$version.apk.sha256",
            isPrerelease = parsed.isPrerelease,
            publishedAtEpochMs = null,
        )
    }
}
