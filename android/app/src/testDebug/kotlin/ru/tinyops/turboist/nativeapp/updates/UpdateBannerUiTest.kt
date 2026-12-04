package ru.tinyops.turboist.nativeapp.updates

import android.app.Application
import android.content.Intent
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.ui.theme.TurboistTheme
import ru.tinyops.turboist.nativeapp.updates.ui.UpdateBanner
import kotlin.test.assertEquals

/**
 * The update strip in the app shell.
 *
 * It is drawn only where the shell says it belongs, it names the release it is
 * offering, and both of its answers are one tap: put it off, or install. The
 * install handoff is launched from here as well, which is what makes it happen
 * once even when the download began on another screen.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], qualifiers = "w411dp-h891dp", application = Application::class)
class UpdateBannerUiTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun `an offered release is named, with install and later`() {
        val release = release("1.22.0")
        show(UpdateUiState(enabled = true, check = UpdateCheckState.Available(release)))

        compose.onNodeWithText(text(R.string.updates_banner_title)).assertIsDisplayed()
        compose
            .onNodeWithText(text(R.string.updates_banner_version, release.version.toString()))
            .assertIsDisplayed()
        compose.onNodeWithText(text(R.string.updates_banner_install)).assertIsDisplayed()
        compose.onNodeWithText(text(R.string.updates_banner_dismiss)).assertIsDisplayed()
    }

    @Test
    fun `install starts the download`() {
        val release = release("1.22.0")
        var installed: UpdateRelease? = null
        show(
            UpdateUiState(enabled = true, check = UpdateCheckState.Available(release)),
            callbacks = UpdateCallbacks(onInstall = { installed = it }),
        )

        compose.onNodeWithText(text(R.string.updates_banner_install)).performClick()

        assertEquals(release, installed)
    }

    @Test
    fun `dismiss puts the release off`() {
        val release = release("1.22.0")
        var dismissed: UpdateRelease? = null
        show(
            UpdateUiState(enabled = true, check = UpdateCheckState.Available(release)),
            callbacks = UpdateCallbacks(onLater = { dismissed = it }),
        )

        compose.onNodeWithText(text(R.string.updates_banner_dismiss)).performClick()

        assertEquals(release, dismissed)
    }

    @Test
    fun `nothing is drawn without a release to offer`() {
        show(UpdateUiState(enabled = true, check = UpdateCheckState.UpToDate))

        compose.onNodeWithText(text(R.string.updates_banner_title)).assertDoesNotExist()
    }

    @Test
    fun `a build that cannot install itself draws nothing`() {
        val release = release("1.22.0")
        show(UpdateUiState(enabled = false, check = UpdateCheckState.Available(release)))

        compose.onNodeWithText(text(R.string.updates_banner_title)).assertDoesNotExist()
    }

    @Test
    fun `the shell can hide the strip while a download is still being finished`() {
        val release = release("1.22.0")
        val installIntent = Intent("test.install")
        var launched: Intent? = null
        show(
            UpdateUiState(
                enabled = true,
                check = UpdateCheckState.Available(release),
                install = UpdateInstallState.ReadyToInstall(release.version, installIntent),
            ),
            callbacks = UpdateCallbacks(onLaunchIntent = { launched = it }),
            visible = false,
        )

        compose.waitForIdle()

        compose.onNodeWithText(text(R.string.updates_banner_title)).assertDoesNotExist()
        assertEquals(installIntent, launched)
    }

    @Test
    fun `unknown sources name the settings screen the installer offered`() {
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

        compose.onNodeWithText(text(R.string.settings_updates_unknownSources)).assertIsDisplayed()
        compose.onNodeWithText(text(R.string.settings_updates_openSystemSettings)).performClick()

        assertEquals(settingsIntent, launched)
    }

    private fun show(
        state: UpdateUiState,
        callbacks: UpdateCallbacks = UpdateCallbacks(),
        visible: Boolean = true,
    ) {
        compose.setContent {
            TurboistTheme {
                Column(modifier = Modifier.verticalScroll(rememberScrollState())) {
                    UpdateBanner(state = state, callbacks = callbacks, visible = visible)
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
