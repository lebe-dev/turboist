package ru.tinyops.turboist.nativeapp.updates

import android.Manifest
import android.app.Application
import android.content.pm.PackageManager
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import ru.tinyops.turboist.nativeapp.BuildConfig
import kotlin.test.assertEquals

/**
 * The install permission belongs to the build that can install its own APK.
 *
 * The store build declares no `REQUEST_INSTALL_PACKAGES`, so Google Play has
 * nothing to refuse; the direct build declares it, which is what makes the
 * unknown-sources flow reachable at all. The test runs in both flavors and
 * states the rule once, against the merged manifest the variant actually has.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], application = Application::class)
class UpdateFlavorTest {
    @Test
    fun `the install permission follows the self update flag`() {
        val context = RuntimeEnvironment.getApplication()
        val info = context.packageManager.getPackageInfo(context.packageName, PackageManager.GET_PERMISSIONS)
        val declaresInstallPackages =
            info.requestedPermissions?.contains(Manifest.permission.REQUEST_INSTALL_PACKAGES) == true

        assertEquals(BuildConfig.SELF_UPDATE_ENABLED, declaresInstallPackages)
    }
}
