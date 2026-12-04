package ru.tinyops.turboist.nativeapp.di

import android.content.Context
import androidx.work.WorkManager
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import okhttp3.OkHttpClient
import ru.tinyops.turboist.nativeapp.BuildConfig
import ru.tinyops.turboist.nativeapp.updates.DataStoreUpdatePreferences
import ru.tinyops.turboist.nativeapp.updates.GitHubReleaseClient
import ru.tinyops.turboist.nativeapp.updates.SemVer
import ru.tinyops.turboist.nativeapp.updates.UpdatePreferences
import ru.tinyops.turboist.nativeapp.updates.UpdateReleaseSource
import ru.tinyops.turboist.nativeapp.updates.UpdateSchedule
import ru.tinyops.turboist.nativeapp.updates.WorkManagerUpdateSchedule
import java.util.concurrent.TimeUnit
import javax.inject.Singleton

/** Whether this build is allowed to download and install a release of itself. */
data class SelfUpdateEnabled(
    val value: Boolean,
)

private const val CONNECT_TIMEOUT_SECONDS = 15L
private const val READ_TIMEOUT_SECONDS = 30L
private const val CALL_TIMEOUT_SECONDS = 60L

/**
 * The update checker's small graph.
 *
 * It is separate from the network module because none of it shares the app's
 * HTTP stack: the release list lives on a public host that must not receive the
 * user's server address or credentials. The job scheduler is reached here only
 * when a coordinator is built, which the application object does after its own
 * injection, not during it.
 */
@Module
@InstallIn(SingletonComponent::class)
object UpdatesModule {
    @Provides
    @Singleton
    fun selfUpdateEnabled(): SelfUpdateEnabled = SelfUpdateEnabled(BuildConfig.SELF_UPDATE_ENABLED)

    /** The version this build compares releases against, with any build stamp dropped. */
    @Provides
    @Singleton
    fun currentVersion(): SemVer =
        SemVer.parseOrNull(BuildConfig.VERSION_NAME)
            ?: error("VERSION_NAME is not a release version: ${BuildConfig.VERSION_NAME}")

    /**
     * The HTTP client release checks use.
     *
     * Its own client rather than the app's: that one is pinned to the user's
     * server and carries their credentials, and neither belongs in a request to
     * GitHub. Short timeouts keep a check run at launch from holding the process
     * for long when the network is slow.
     */
    @Provides
    @Singleton
    fun updateHttpClient(): OkHttpClient =
        OkHttpClient
            .Builder()
            .connectTimeout(CONNECT_TIMEOUT_SECONDS, TimeUnit.SECONDS)
            .readTimeout(READ_TIMEOUT_SECONDS, TimeUnit.SECONDS)
            .callTimeout(CALL_TIMEOUT_SECONDS, TimeUnit.SECONDS)
            .build()

    @Provides
    @Singleton
    fun updatePreferences(preferences: DataStoreUpdatePreferences): UpdatePreferences = preferences

    @Provides
    @Singleton
    fun updateReleaseSource(client: GitHubReleaseClient): UpdateReleaseSource = client

    @Provides
    @Singleton
    fun updateSchedule(
        @ApplicationContext context: Context,
    ): UpdateSchedule = WorkManagerUpdateSchedule(WorkManager.getInstance(context))
}
