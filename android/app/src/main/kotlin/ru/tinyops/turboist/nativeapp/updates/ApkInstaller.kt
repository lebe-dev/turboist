package ru.tinyops.turboist.nativeapp.updates

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.Settings
import androidx.core.content.FileProvider
import dagger.hilt.android.qualifiers.ApplicationContext
import java.io.File
import javax.inject.Inject
import javax.inject.Singleton

/** What launching the install of a verified APK needs from the running app. */
sealed interface InstallHandoff {
    /** Android wants the user to allow installs from this app first; [settingsIntent] opens that screen. */
    data class NeedsPermission(
        val settingsIntent: Intent,
    ) : InstallHandoff

    /** The APK is ready; [installIntent] opens the system package installer. */
    data class Ready(
        val installIntent: Intent,
    ) : InstallHandoff
}

/**
 * The platform pieces an install handoff needs.
 *
 * An interface so the permission decision can be exercised without an Android
 * process; the app always uses [AndroidInstallPlatform].
 */
interface InstallPlatform {
    /** Whether Android will let this app start a package install. */
    fun canRequestPackageInstalls(): Boolean

    /** The system screen where the user allows installs from this app. */
    fun unknownSourcesSettingsIntent(): Intent

    /** The package installer opened on [apk] through the provider that shares the cache. */
    fun installIntent(apk: File): Intent
}

/** The [InstallPlatform] of the running app. */
class AndroidInstallPlatform(
    private val context: Context,
) : InstallPlatform {
    override fun canRequestPackageInstalls(): Boolean = context.packageManager.canRequestPackageInstalls()

    override fun unknownSourcesSettingsIntent(): Intent =
        Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:${context.packageName}"))

    override fun installIntent(apk: File): Intent {
        // The APK lives in the cache the provider exposes under "updates/";
        // the installer reads it through this grant rather than the file path.
        val uri = FileProvider.getUriForFile(context, "${context.packageName}$FILE_PROVIDER_SUFFIX", apk)
        return Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(uri, APK_MIME_TYPE)
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
        }
    }

    private companion object {
        const val FILE_PROVIDER_SUFFIX = ".updates.fileprovider"
        const val APK_MIME_TYPE = "application/vnd.android.package-archive"
    }
}

/**
 * Hands a verified APK to Android's package installer.
 *
 * Android gates in-place installs behind the per-app "install unknown apps"
 * permission. Until the user grants it, the installer offers the settings screen
 * instead of the installer; the caller shows the APK it was given once the
 * permission is there, which is what [handoff] answers with every time.
 */
@Singleton
class ApkInstaller
    internal constructor(
        private val platform: InstallPlatform,
    ) {
        @Inject
        constructor(
            @ApplicationContext context: Context,
        ) : this(AndroidInstallPlatform(context))

        /** Whether the user has allowed this app to start package installs. */
        fun canInstallPackages(): Boolean = platform.canRequestPackageInstalls()

        /** The screen where that permission is granted, for a caller that wants to offer it. */
        fun permissionIntent(): Intent = platform.unknownSourcesSettingsIntent()

        /**
         * What the screen should launch for [apk].
         *
         * The permission is read now rather than remembered, so calling this again
         * after the user returns from the settings screen is all a retry needs.
         */
        fun handoff(apk: File): InstallHandoff =
            if (platform.canRequestPackageInstalls()) {
                InstallHandoff.Ready(platform.installIntent(apk))
            } else {
                InstallHandoff.NeedsPermission(platform.unknownSourcesSettingsIntent())
            }
    }
