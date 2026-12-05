package ru.tinyops.turboist.nativeapp.tasks.ui

import android.app.Application
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTextInput
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import ru.tinyops.turboist.core.sync.write.TaskDestination
import ru.tinyops.turboist.nativeapp.tasks.MoveProject
import ru.tinyops.turboist.nativeapp.ui.theme.TurboistTheme
import kotlin.test.assertEquals

/** The move sheet as a list of every project, however many there are. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], qualifiers = "w411dp-h891dp", application = Application::class)
class TaskMoveSheetTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun `a project below the fold can be scrolled to and chosen`() {
        var picked: TaskDestination? = null
        val projects = (1..30).map { MoveProject(it.toLong(), "Project $it", emptyList()) }

        compose.setContent {
            TurboistTheme {
                TaskMoveSheet(
                    projects = projects,
                    onPick = { picked = it },
                    onDismiss = {},
                )
            }
        }
        compose.waitForIdle()

        compose.onNodeWithTag(TASK_MOVE_SHEET_TAG).performScrollToNode(hasText("Project 30"))
        compose.onNodeWithText("Project 30").assertIsDisplayed().performClick()

        assertEquals(TaskDestination.InProject(30), picked)
    }

    @Test
    fun `typing in the search hides the projects that do not match`() {
        var picked: TaskDestination? = null
        val projects = listOf(MoveProject(1, "Alpha", emptyList()), MoveProject(2, "Beta", emptyList()))

        compose.setContent {
            TurboistTheme {
                TaskMoveSheet(
                    projects = projects,
                    onPick = { picked = it },
                    onDismiss = {},
                )
            }
        }
        compose.waitForIdle()

        compose.onNodeWithTag(TASK_MOVE_SEARCH_TAG).performTextInput("Beta")

        compose.onNodeWithText("Alpha").assertDoesNotExist()
        compose.onNode(hasText("Beta") and hasClickAction() and !hasSetTextAction()).performClick()

        assertEquals(TaskDestination.InProject(2), picked)
    }
}
