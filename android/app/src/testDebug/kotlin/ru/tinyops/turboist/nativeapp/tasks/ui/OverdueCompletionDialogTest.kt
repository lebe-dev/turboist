package ru.tinyops.turboist.nativeapp.tasks.ui

import android.app.Application
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.tasks.TaskListUiState
import ru.tinyops.turboist.nativeapp.tasks.overdueSection
import ru.tinyops.turboist.nativeapp.tasks.task
import ru.tinyops.turboist.nativeapp.ui.theme.TurboistTheme
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId
import kotlin.test.assertEquals

/**
 * Ticking off work that has slipped its date asks which day it was really
 * finished on, and writes that day rather than the moment of the tick.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], qualifiers = "w411dp-h891dp", application = Application::class)
class OverdueCompletionDialogTest {
    @get:Rule
    val compose = createComposeRule()

    private val zone: ZoneId = ZoneId.of("Europe/Moscow")
    private val today: LocalDate = LocalDate.of(2026, 3, 12)

    private fun text(resId: Int): String = RuntimeEnvironment.getApplication().getString(resId)

    private fun show(
        picked: MutableList<Long>,
        completed: MutableList<String>,
    ) {
        val late =
            task(
                1,
                title = "Late",
                dueAt = today.minusDays(2).atTime(LocalTime.MIDNIGHT).atZone(zone).toInstant().toEpochMilli(),
            )
        val state =
            TaskListUiState(
                loading = false,
                sections = listOfNotNull(overdueSection(listOf(late), emptyMap())),
            )
        compose.setContent {
            TurboistTheme {
                TaskList(
                    state = state,
                    zone = zone,
                    today = today,
                    empty = null,
                    callbacks =
                        TaskListCallbacks(
                            onToggleComplete = { completed += "complete ${it.localId}" },
                            onOpen = {},
                            onPark = {},
                            onMoveToDay = { _, _ -> },
                            onStartSelection = {},
                            onSelectToggle = {},
                            onClearSelection = {},
                            onRefresh = {},
                            onCompleteAt = { _, at -> picked += at },
                        ),
                )
            }
        }
        compose.waitForIdle()
    }

    @Test
    fun `ticking late work asks for the day, and nothing is written before an answer`() {
        val picked = mutableListOf<Long>()
        val completed = mutableListOf<String>()
        show(picked, completed)

        compose.onNodeWithContentDescription(text(R.string.task_markComplete)).performClick()
        compose.waitForIdle()

        compose.onNodeWithText(text(R.string.task_completeOverdue_title)).assertIsDisplayed()
        assertEquals(emptyList(), completed, "the task waits for the answer")
        assertEquals(emptyList(), picked)
    }

    @Test
    fun `picking yesterday completes the task on the last minute of yesterday`() {
        val picked = mutableListOf<Long>()
        val completed = mutableListOf<String>()
        show(picked, completed)

        compose.onNodeWithContentDescription(text(R.string.task_markComplete)).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(text(R.string.task_completeOverdue_yesterday)).performClick()
        compose.waitForIdle()

        val yesterday = today.minusDays(1)
        assertEquals(listOf(yesterday.atTime(23, 59).atZone(zone).toInstant().toEpochMilli()), picked)
        assertEquals(emptyList(), completed)
    }
}
