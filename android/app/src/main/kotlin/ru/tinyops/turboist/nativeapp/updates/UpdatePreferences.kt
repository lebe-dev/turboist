package ru.tinyops.turboist.nativeapp.updates

import android.content.Context
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.booleanPreferencesKey
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.longPreferencesKey
import androidx.datastore.preferences.core.stringPreferencesKey
import androidx.datastore.preferences.preferencesDataStore
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import javax.inject.Inject
import javax.inject.Singleton

private val Context.updateOptions: DataStore<Preferences> by preferencesDataStore(name = "app_updates")

private val AUTO_CHECK = booleanPreferencesKey("auto_check")
private val BETA_CHANNEL = booleanPreferencesKey("beta_channel")
private val LAST_CHECKED_AT = longPreferencesKey("last_checked_at")
private val ETAG = stringPreferencesKey("etag")
private val SKIPPED_VERSION = stringPreferencesKey("skipped_version")

/**
 * The update settings this device carries.
 *
 * Both switches are off until the user turns them on: checking for updates is a
 * request that leaves the device, and nobody should be making it on the user's
 * behalf. The remaining values are the check's own bookkeeping rather than
 * settings, kept beside the switches so one read answers everything a check
 * needs.
 */
data class UpdateSettings(
    val autoCheck: Boolean = false,
    val betaChannel: Boolean = false,
    val lastCheckedAtEpochMs: Long? = null,
    val etag: String? = null,
    val skippedVersion: String? = null,
)

/**
 * The stored update settings.
 *
 * An interface so a test can drive the coordinator without a file behind it;
 * the app always uses the DataStore-backed one.
 */
interface UpdatePreferences {
    val settings: Flow<UpdateSettings>

    /** The settings as they are now, for work that needs an answer rather than a stream. */
    suspend fun read(): UpdateSettings

    suspend fun setAutoCheck(enabled: Boolean)

    suspend fun setBetaChannel(enabled: Boolean)

    /**
     * Records a check that reached GitHub, whether or not it found an update.
     *
     * The ETag is what makes the next check cheap: with it GitHub answers "not
     * modified" and the request costs nothing against the unauthenticated quota.
     * A response that carries no ETag leaves the cached one alone.
     */
    suspend fun recordCheck(
        checkedAtEpochMs: Long,
        etag: String?,
    )

    suspend fun setSkippedVersion(version: String?)
}

@Singleton
class DataStoreUpdatePreferences internal constructor(
    private val store: DataStore<Preferences>,
) : UpdatePreferences {
    @Inject
    constructor(
        @ApplicationContext context: Context,
    ) : this(context.updateOptions)

    override val settings: Flow<UpdateSettings> =
        store.data
            .map { stored ->
                UpdateSettings(
                    autoCheck = stored[AUTO_CHECK] ?: false,
                    betaChannel = stored[BETA_CHANNEL] ?: false,
                    lastCheckedAtEpochMs = stored[LAST_CHECKED_AT],
                    etag = stored[ETAG],
                    skippedVersion = stored[SKIPPED_VERSION],
                )
            }
            .distinctUntilChanged()

    override suspend fun read(): UpdateSettings = settings.first()

    override suspend fun setAutoCheck(enabled: Boolean) {
        store.edit { it[AUTO_CHECK] = enabled }
    }

    override suspend fun setBetaChannel(enabled: Boolean) {
        store.edit { it[BETA_CHANNEL] = enabled }
    }

    override suspend fun recordCheck(
        checkedAtEpochMs: Long,
        etag: String?,
    ) {
        store.edit { stored ->
            stored[LAST_CHECKED_AT] = checkedAtEpochMs
            if (etag != null) stored[ETAG] = etag
        }
    }

    override suspend fun setSkippedVersion(version: String?) {
        store.edit { stored ->
            if (version == null) stored.remove(SKIPPED_VERSION) else stored[SKIPPED_VERSION] = version
        }
    }
}
