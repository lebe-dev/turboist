package ru.tinyops.turboist.nativeapp.updates

import android.content.Intent
import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertSame

/**
 * The permission decision and the handoff the screen launches.
 *
 * The intents themselves are built by the platform implementation; what is pinned
 * here is which one the caller gets, and that the permission is read again after
 * the user has been to the settings screen.
 */
class ApkInstallerTest {
    private val apk = File("/data/user/0/ru.tinyops.android.turboist/cache/updates/turboist-1.22.0.apk")

    @Test
    fun `without the permission the handoff is the settings screen`() {
        val platform = FakeInstallPlatform(permitted = false)
        val installer = ApkInstaller(platform)

        val handoff = installer.handoff(apk)

        val needs = assertIs<InstallHandoff.NeedsPermission>(handoff)
        assertSame(platform.settingsIntent, needs.settingsIntent)
        assertEquals(0, platform.installed.size)
    }

    @Test
    fun `with the permission the handoff is the package installer`() {
        val platform = FakeInstallPlatform(permitted = true)
        val installer = ApkInstaller(platform)

        val handoff = installer.handoff(apk)

        val ready = assertIs<InstallHandoff.Ready>(handoff)
        assertSame(platform.installIntent, ready.installIntent)
        assertEquals(listOf(apk), platform.installed)
    }

    @Test
    fun `the permission is read again after the user comes back`() {
        val platform = FakeInstallPlatform(permitted = false)
        val installer = ApkInstaller(platform)
        assertIs<InstallHandoff.NeedsPermission>(installer.handoff(apk))

        platform.permitted = true

        assertIs<InstallHandoff.Ready>(installer.handoff(apk))
        assertEquals(listOf(apk), platform.installed)
    }

    @Test
    fun `the permission screen can be offered on its own`() {
        val platform = FakeInstallPlatform(permitted = true)
        val installer = ApkInstaller(platform)

        assertSame(platform.settingsIntent, installer.permissionIntent())
        assertEquals(0, platform.installed.size)
    }

    private class FakeInstallPlatform(
        var permitted: Boolean,
    ) : InstallPlatform {
        val settingsIntent = Intent()
        val installIntent = Intent()
        val installed = mutableListOf<File>()

        override fun canRequestPackageInstalls(): Boolean = permitted

        override fun unknownSourcesSettingsIntent(): Intent = settingsIntent

        override fun installIntent(apk: File): Intent {
            installed += apk
            return installIntent
        }
    }
}
