package ru.tinyops.turboist.nativeapp.updates

import androidx.datastore.preferences.core.PreferenceDataStoreFactory
import kotlinx.coroutines.test.runTest
import org.junit.Rule
import org.junit.rules.TemporaryFolder
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull

/** The stored switches, and the bookkeeping a check writes beside them. */
class UpdatePreferencesTest {
    @get:Rule
    val folder = TemporaryFolder()

    private fun preferences(): DataStoreUpdatePreferences {
        val file = folder.newFile("app_updates.preferences_pb")
        return DataStoreUpdatePreferences(PreferenceDataStoreFactory.create(produceFile = { file }))
    }

    @Test
    fun `a device that has never chosen checks nothing`() =
        runTest {
            val settings = preferences().read()

            assertFalse(settings.autoCheck)
            assertFalse(settings.betaChannel)
            assertNull(settings.lastCheckedAtEpochMs)
            assertNull(settings.etag)
            assertNull(settings.skippedVersion)
        }

    @Test
    fun `the switches and the bookkeeping survive a write`() =
        runTest {
            val preferences = preferences()

            preferences.setAutoCheck(true)
            preferences.setBetaChannel(true)
            preferences.recordCheck(checkedAtEpochMs = 1_700_000_000_000, etag = "\"etag-1\"")
            preferences.setSkippedVersion("1.22.0")

            assertEquals(
                UpdateSettings(
                    autoCheck = true,
                    betaChannel = true,
                    lastCheckedAtEpochMs = 1_700_000_000_000,
                    etag = "\"etag-1\"",
                    skippedVersion = "1.22.0",
                ),
                preferences.read(),
            )
        }

    @Test
    fun `a check without an etag keeps the cached one`() =
        runTest {
            val preferences = preferences()
            preferences.recordCheck(checkedAtEpochMs = 1, etag = "\"etag-1\"")

            preferences.recordCheck(checkedAtEpochMs = 2, etag = null)

            assertEquals("\"etag-1\"", preferences.read().etag)
            assertEquals(2, preferences.read().lastCheckedAtEpochMs)
        }
}
