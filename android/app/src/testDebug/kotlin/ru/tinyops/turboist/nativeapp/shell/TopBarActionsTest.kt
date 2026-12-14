package ru.tinyops.turboist.nativeapp.shell

import android.app.Application
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.navigation.compose.rememberNavController
import kotlinx.coroutines.flow.MutableSharedFlow
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.navigation.AppScreens
import ru.tinyops.turboist.nativeapp.sync.SyncOutcome
import ru.tinyops.turboist.nativeapp.sync.SyncStatus
import ru.tinyops.turboist.nativeapp.ui.theme.TurboistTheme
import kotlin.test.assertEquals

/**
 * The top bar's actions, while the sync status moves underneath them.
 *
 * The sync indicator comes and goes several times a minute — a cycle starts, a
 * queue drains — and every one of those changes changes the width of what sits
 * in the bar. The controls beside it belong to the screen, not to the sync
 * engine, so their position has to survive all of it: a bar whose buttons jump
 * sideways while the user is aiming at one is a bar that is fighting the hand.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], qualifiers = "w411dp-h891dp", application = Application::class)
class TopBarActionsTest {
    @get:Rule
    val compose = createComposeRule()

    private val status = mutableStateOf(SyncStatus(outcome = SyncOutcome.SYNCED, lastSyncAt = 1_000))

    @Test
    fun `a chip for queued work does not move the actions beside it`() {
        launch()
        val before = quickSwitcherBounds()

        status.value = SyncStatus(outcome = SyncOutcome.SYNCED, lastSyncAt = 1_000, waiting = 3)
        compose.waitForIdle()

        compose
            .onNodeWithContentDescription(text(R.string.offline_pendingCount, 3))
            .assertIsDisplayed()
        assertEquals(before, quickSwitcherBounds())
    }

    @Test
    fun `a running cycle does not move the actions beside it`() {
        compose.mainClock.autoAdvance = false
        launch()
        compose.mainClock.advanceTimeByFrame()
        val before = quickSwitcherBounds()

        status.value = SyncStatus(outcome = SyncOutcome.SYNCED, lastSyncAt = 1_000, syncing = true)
        compose.mainClock.advanceTimeBy(SPINNER_DELAY_MS * 2)
        compose.waitForIdle()

        compose.onNodeWithContentDescription(text(R.string.native_sync_inProgress)).assertIsDisplayed()
        assertEquals(before, quickSwitcherBounds())
    }

    private fun launch() {
        compose.setContent {
            TurboistTheme {
                AppShell(
                    counts = DrawerCounts(),
                    newIntents = MutableSharedFlow(),
                    unverifiedSession = false,
                    onSignOut = {},
                    navController = rememberNavController(),
                    screens = stubScreens(),
                    syncStatus = status.value,
                )
            }
        }
        compose.waitForIdle()
    }

    private fun quickSwitcherBounds() =
        compose.onNodeWithTag(QUICK_SWITCHER_BUTTON_TAG).fetchSemanticsNode().boundsInRoot

    private fun text(
        resId: Int,
        vararg arguments: Any,
    ): String = RuntimeEnvironment.getApplication().getString(resId, *arguments)

    /** Every destination and overlay stood in for: this is about the bar, not the screens. */
    private fun stubScreens() =
        AppScreens(
            today = { StubScreen(R.string.nav_today) },
            tomorrow = { StubScreen(R.string.nav_tomorrow) },
            week = { StubScreen(R.string.nav_week) },
            nextWeek = { StubScreen(R.string.nav_nextWeek) },
            inbox = { StubScreen(R.string.nav_inbox) },
            completed = { StubScreen(R.string.nav_completed) },
            search = { StubScreen(R.string.nav_search) },
            settings = { StubScreen(R.string.nav_settings) },
            projects = { _, _ -> StubScreen(R.string.nav_projects) },
            troiki = { _, _ -> StubScreen(R.string.nav_troiki) },
            labels = { StubScreen(R.string.nav_labels) },
            harpoon = { _, _ -> },
            todayLock = {},
            weekLock = {},
            quickAdd = { _, _, _ -> },
            quickSwitcher = { _ -> },
        )
}
