package ru.tinyops.turboist.nativeapp.projects.ui

import android.app.Application
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import kotlinx.coroutines.flow.emptyFlow
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import ru.tinyops.turboist.core.model.Context
import ru.tinyops.turboist.core.model.Project
import ru.tinyops.turboist.core.model.ProjectLock
import ru.tinyops.turboist.core.model.ProjectStatus
import ru.tinyops.turboist.core.model.ProjectType
import ru.tinyops.turboist.core.model.Task
import ru.tinyops.turboist.core.model.view.LabelUsagePeriod
import ru.tinyops.turboist.core.model.view.ProjectActivity
import ru.tinyops.turboist.core.model.view.ProjectPeriodActivity
import ru.tinyops.turboist.core.model.view.ProjectRadar
import ru.tinyops.turboist.core.model.view.projectRadar
import ru.tinyops.turboist.core.sync.write.ProjectStatusAction
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.projects.BoardColumn
import ru.tinyops.turboist.nativeapp.projects.ProjectBoardUiState
import ru.tinyops.turboist.nativeapp.projects.ProjectGroup
import ru.tinyops.turboist.nativeapp.projects.ProjectsUiState
import ru.tinyops.turboist.nativeapp.tasks.TaskListRow
import ru.tinyops.turboist.nativeapp.ui.theme.TurboistTheme
import java.time.LocalDate
import java.time.ZoneId
import kotlin.test.assertEquals

/**
 * The project screens as they are actually drawn.
 *
 * The presenters are checked on their own elsewhere, so what is left to a screen
 * is what a screen is for: that the things on it are visible and that touching
 * one asks for what it says it will. Both screens are driven in their stateless
 * form, which is the same one the app composes.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], qualifiers = "w411dp-h891dp", application = Application::class)
class ProjectScreensTest {
    @get:Rule
    val compose = createComposeRule()

    private val zone: ZoneId = ZoneId.of("Europe/Moscow")
    private val today: LocalDate = LocalDate.of(2026, 3, 12)

    private fun text(
        resId: Int,
        vararg arguments: Any,
    ): String = RuntimeEnvironment.getApplication().getString(resId, *arguments)

    private fun context(
        localId: Long,
        name: String,
    ) = Context(localId = localId, serverId = localId, name = name, createdAt = 0, updatedAt = 0)

    private fun project(
        localId: Long,
        title: String,
        status: ProjectStatus = ProjectStatus.OPEN,
        type: ProjectType = ProjectType.GENERIC,
    ) = Project(
        localId = localId,
        serverId = localId,
        contextLocalId = 1,
        title = title,
        status = status,
        type = type,
        createdAt = 0,
        updatedAt = 0,
    )

    private fun task(
        localId: Long,
        title: String,
    ) = Task(localId = localId, serverId = localId, title = title, createdAt = 0, updatedAt = 0)

    private fun projectsCallbacks(record: (String) -> Unit) =
        ProjectsCallbacks(
            onNarrowTo = { record("narrow ${it.name}") },
            onSearch = { record("search $it") },
            onRefresh = { record("refresh") },
            onCreateProject = { contextLocalId, title, _, _ -> record("create $contextLocalId $title") },
            onOpenProject = { record("openProject ${it.localId}") },
            onOpenContext = { record("openContext ${it.localId}") },
        )

    private fun boardCallbacks(record: (String) -> Unit) =
        ProjectBoardCallbacks(
            onRefresh = { record("refresh") },
            onOpenTask = { record("openTask ${it.localId}") },
            onToggleComplete = { record("toggle ${it.localId}") },
            onMoveTask = { taskLocalId, sectionLocalId -> record("moveTask $taskLocalId $sectionLocalId") },
            onAddTask = { sectionLocalId, title -> record("addTask $sectionLocalId $title") },
            onCreateSection = { record("createSection $it") },
            onRenameSection = { sectionLocalId, title -> record("renameSection $sectionLocalId $title") },
            onDeleteSection = { record("deleteSection $it") },
            onMoveSectionEarlier = { record("moveEarlier $it") },
            onMoveSectionLater = { record("moveLater $it") },
            onRename = { record("rename $it") },
            onSetStatus = { record("status ${it.segment}") },
            onTogglePin = { record("togglePin") },
            onSetTroiki = { record("troiki ${it?.wire}") },
            onSetPrivate = { record("private $it") },
            onDelete = { record("delete") },
        )

    @Test
    fun `the projects screen groups projects under their context and opens one`() {
        val done = mutableListOf<String>()
        compose.setContent {
            TurboistTheme {
                ProjectsScreen(
                    state =
                        ProjectsUiState(
                            loading = false,
                            groups = listOf(ProjectGroup(context(1, "Work"), listOf(project(10, "Website")))),
                        ),
                    messages = emptyFlow(),
                    callbacks = projectsCallbacks { done += it },
                )
            }
        }

        compose.onNodeWithText("Work").assertIsDisplayed()
        compose.onNodeWithText("Website").assertIsDisplayed()
        compose.onNodeWithText("Website").performClick()

        assertEquals(listOf("openProject 10"), done)
    }

    @Test
    fun `the activity radar is shut until asked for and then shows where the work went`() {
        val done = mutableListOf<String>()
        var state by mutableStateOf(
            ProjectsUiState(loading = false, groups = listOf(ProjectGroup(context(1, "Work"), emptyList()))),
        )
        compose.setContent {
            TurboistTheme {
                ProjectsScreen(
                    state = state,
                    messages = emptyFlow(),
                    callbacks =
                        projectsCallbacks { done += it }.copy(
                            onToggleRadar = {
                                done += "toggleRadar"
                                state = state.copy(radarExpanded = true, radar = radar())
                            },
                        ),
                )
            }
        }

        compose.onNodeWithText(text(R.string.page_projects_radar_title)).assertIsDisplayed()
        compose.onNodeWithContentDescription(text(R.string.page_projects_radar_aria)).assertDoesNotExist()

        compose.onNodeWithText(text(R.string.page_projects_radar_title)).performClick()

        assertEquals(listOf("toggleRadar"), done)
        compose.onNodeWithContentDescription(text(R.string.page_projects_radar_aria)).assertIsDisplayed()
    }

    private fun radar(): ProjectRadar =
        requireNotNull(
            projectRadar(
                listOf("alpha" to 5, "bravo" to 2, "charlie" to 1).mapIndexed { index, (title, completed) ->
                    ProjectActivity(
                        project(index + 1L, title),
                        mapOf(LabelUsagePeriod.WEEK to ProjectPeriodActivity(completed = completed)),
                    )
                },
                LabelUsagePeriod.WEEK,
            ),
        )

    @Test
    fun `a context heading leads to the context itself`() {
        val done = mutableListOf<String>()
        compose.setContent {
            TurboistTheme {
                ProjectsScreen(
                    state =
                        ProjectsUiState(
                            loading = false,
                            groups = listOf(ProjectGroup(context(1, "Work"), emptyList())),
                        ),
                    messages = emptyFlow(),
                    callbacks = projectsCallbacks { done += it },
                )
            }
        }

        compose.onNodeWithText("Work").performClick()

        assertEquals(listOf("openContext 1"), done)
    }

    @Test
    fun `a workspace known to hold nothing says what the screen is for`() {
        compose.setContent {
            TurboistTheme {
                ProjectsScreen(
                    state = ProjectsUiState(loading = false),
                    messages = emptyFlow(),
                    callbacks = projectsCallbacks { },
                )
            }
        }

        compose.onNodeWithText(text(R.string.page_projects_emptyTitle)).assertIsDisplayed()
    }

    @Test
    fun `a context with no projects still offers somewhere to file the next one`() {
        compose.setContent {
            TurboistTheme {
                ProjectsScreen(
                    state =
                        ProjectsUiState(
                            loading = false,
                            groups = listOf(ProjectGroup(context(4, "Work"), emptyList())),
                        ),
                    messages = emptyFlow(),
                    callbacks = projectsCallbacks { },
                )
            }
        }

        // The heading stays and keeps its own way to add a project: replacing it
        // with "nothing here" would leave the user with a message and nowhere to
        // act on it. The button names the context it files into, which is what an
        // assistive reader announces.
        compose.onNodeWithText("Work").assertIsDisplayed()
        compose
            .onNodeWithContentDescription(text(R.string.sidebar_addToAriaLabel, "Work"))
            .assertIsDisplayed()
    }

    @Test
    fun `the board draws its columns without a heading for the project's own column`() {
        compose.setContent {
            TurboistTheme {
                ProjectScreen(
                    state =
                        ProjectBoardUiState(
                            loading = false,
                            project = project(1, "Website"),
                            contextName = "Work",
                            columns =
                                listOf(
                                    BoardColumn("root", null, null, null, emptyList(), emptyList()),
                                    BoardColumn(
                                        key = "doing",
                                        sectionLocalId = 10,
                                        title = "Doing",
                                        position = 0,
                                        open = listOf(TaskListRow(task(5, "Ship it"), depth = 0, projectTitle = null)),
                                        done = emptyList(),
                                    ),
                                ),
                        ),
                    zone = zone,
                    today = today,
                    messages = emptyFlow(),
                    callbacks = boardCallbacks { },
                )
            }
        }

        compose.onNodeWithText(text(R.string.dialog_moveSection_noSection)).assertDoesNotExist()
        compose.onNodeWithText("Doing").assertIsDisplayed()
        compose.onNodeWithText("Ship it").assertIsDisplayed()
    }

    @Test
    fun `a project that is gone says so instead of drawing an empty board`() {
        compose.setContent {
            TurboistTheme {
                ProjectScreen(
                    state = ProjectBoardUiState(loading = false, project = null),
                    zone = zone,
                    today = today,
                    messages = emptyFlow(),
                    callbacks = boardCallbacks { },
                )
            }
        }

        compose.onNodeWithText(text(R.string.page_project_notFound)).assertIsDisplayed()
    }

    @Test
    fun `finishing the project is asked for from its actions`() {
        val done = mutableListOf<String>()
        compose.setContent {
            TurboistTheme {
                ProjectScreen(
                    state = ProjectBoardUiState(loading = false, project = project(1, "Website")),
                    zone = zone,
                    today = today,
                    messages = emptyFlow(),
                    callbacks = boardCallbacks { done += it },
                )
            }
        }

        compose.onNodeWithContentDescription(text(R.string.project_actionsAriaLabel)).performClick()
        compose.onNodeWithText(text(R.string.project_complete)).performClick()

        assertEquals(listOf("status " + ProjectStatusAction.COMPLETE.segment), done)
    }

    @Test
    fun `a finished project is offered no place in the daily plan`() {
        compose.setContent {
            TurboistTheme {
                ProjectScreen(
                    state =
                        ProjectBoardUiState(
                            loading = false,
                            project = project(1, "Website", status = ProjectStatus.COMPLETED),
                        ),
                    zone = zone,
                    today = today,
                    messages = emptyFlow(),
                    callbacks = boardCallbacks { },
                )
            }
        }

        compose.onNodeWithContentDescription(text(R.string.project_actionsAriaLabel)).performClick()
        compose.onNodeWithText(text(R.string.project_reopen)).assertIsDisplayed()
    }

    private fun boardWith(vararg rows: TaskListRow) =
        ProjectBoardUiState(
            loading = false,
            project = project(1, "Website"),
            contextName = "Work",
            columns =
                listOf(
                    BoardColumn("root", null, null, null, rows.toList(), emptyList()),
                    BoardColumn("doing", 10, "Doing", 0, emptyList(), emptyList()),
                ),
            tasks = rows.map { it.task },
        )

    /**
     * Picking a row up took over the long press, so a long press that never moves
     * has to keep the job it had before: asking which column the task goes to.
     */
    @Test
    fun `a long press that does not move still asks which column the task should go to`() {
        compose.setContent {
            TurboistTheme {
                ProjectScreen(
                    state = boardWith(TaskListRow(task(5, "Ship it"), depth = 0, projectTitle = null)),
                    zone = zone,
                    today = today,
                    messages = emptyFlow(),
                    callbacks = boardCallbacks { },
                )
            }
        }

        // Held past the long-press timeout on the clock, as a finger would be, and
        // only then let go: the row is picked up and put down without moving.
        compose.onNodeWithText("Ship it").performTouchInput { down(center) }
        compose.mainClock.advanceTimeBy(LONG_PRESS_HOLD_MILLIS)
        compose.onAllNodesWithText("Ship it").onFirst().performTouchInput { up() }
        // The sheet slides in; let it finish before asking whether it is on screen.
        compose.mainClock.advanceTimeBy(LONG_PRESS_HOLD_MILLIS)
        compose.waitForIdle()

        compose.onNodeWithText(text(R.string.dialog_moveSection_title)).assertIsDisplayed()
    }

    @Test
    fun `a reader that cannot drag can still ask for the column through an action`() {
        val calls = mutableListOf<String>()
        compose.setContent {
            TurboistTheme {
                ProjectScreen(
                    state = boardWith(TaskListRow(task(5, "Ship it"), depth = 0, projectTitle = null)),
                    zone = zone,
                    today = today,
                    messages = emptyFlow(),
                    callbacks = boardCallbacks { calls += it },
                )
            }
        }

        val label = text(R.string.dialog_moveSection_title)
        val withMoveAction =
            SemanticsMatcher("offers \"$label\"") { node ->
                node.config.getOrNull(SemanticsActions.CustomActions).orEmpty().any { it.label == label }
            }
        val action =
            compose
                .onNode(withMoveAction)
                .fetchSemanticsNode()
                .config[SemanticsActions.CustomActions]
                .first { it.label == label }
        compose.runOnIdle { action.action() }
        compose.waitForIdle()

        compose.onNodeWithText(text(R.string.dialog_moveSection_title)).assertIsDisplayed()
    }

    @Test
    fun `a carried subtask is lifted out through the action panel`() {
        val calls = mutableListOf<String>()
        val parent = task(5, "Ship it")
        val child = task(6, "Write notes").copy(parentLocalId = 5)
        compose.setContent {
            TurboistTheme {
                ProjectScreen(
                    state =
                        boardWith(
                            TaskListRow(parent, depth = 0, projectTitle = null),
                            TaskListRow(child, depth = 1, projectTitle = null),
                        ),
                    zone = zone,
                    today = today,
                    messages = emptyFlow(),
                    callbacks = boardCallbacks { calls += it }.copy(onDetach = { calls += "detach $it" }),
                )
            }
        }
        // Once the row is picked up the panel names the task too, so the row is
        // the first of the two from then on.
        val row = compose.onAllNodesWithText("Write notes").onFirst()
        val rowTopLeft = row.fetchSemanticsNode().boundsInRoot.topLeft

        row.performTouchInput {
            down(center)
            advanceEventTime(viewConfiguration.longPressTimeoutMillis + 100)
            moveBy(Offset(0f, 10f))
        }
        compose.waitForIdle()
        val actionCentre =
            compose.onNodeWithText(text(R.string.native_task_dragAction_detach))
                .fetchSemanticsNode()
                .boundsInRoot.center
        // Gesture coordinates are the row's own, so the action's centre is moved into them.
        row.performTouchInput {
            moveTo(actionCentre - rowTopLeft)
            up()
        }
        compose.waitForIdle()

        assertEquals(listOf("detach 6"), calls)
    }

    @Test
    fun `project header displays lock badge when work lock is active`() {
        val unlockDate = LocalDate.of(2026, 3, 25)
        val lockedProject = project(1, "Website").copy(workLockedUntil = ProjectLock.untilMillis(unlockDate, zone))
        compose.setContent {
            TurboistTheme {
                ProjectScreen(
                    state =
                        ProjectBoardUiState(
                            loading = false,
                            project = lockedProject,
                            contextName = "Work",
                            columns =
                                listOf(
                                    BoardColumn(
                                        key = "unfiled",
                                        sectionLocalId = null,
                                        title = null,
                                        position = null,
                                        open = emptyList(),
                                        done = emptyList(),
                                    ),
                                ),
                        ),
                    zone = zone,
                    today = today,
                    messages = emptyFlow(),
                    callbacks = boardCallbacks {},
                )
            }
        }

        val expectedBadge = text(R.string.native_projectLock_badge, formatProjectLockDate(unlockDate))
        compose.onNodeWithText(expectedBadge).assertIsDisplayed()
    }

    @Test
    fun `lock project menu opens confirmation dialog and confirms chosen preset`() {
        val lockedDates = mutableListOf<LocalDate>()
        compose.setContent {
            TurboistTheme {
                ProjectScreen(
                    state =
                        ProjectBoardUiState(
                            loading = false,
                            project = project(1, "Website"),
                            contextName = "Work",
                            columns =
                                listOf(
                                    BoardColumn(
                                        key = "unfiled",
                                        sectionLocalId = null,
                                        title = null,
                                        position = null,
                                        open = emptyList(),
                                        done = emptyList(),
                                    ),
                                ),
                        ),
                    zone = zone,
                    today = today,
                    messages = emptyFlow(),
                    callbacks = boardCallbacks {}.copy(onLockWork = { lockedDates += it }),
                )
            }
        }

        compose.onNodeWithContentDescription(text(R.string.project_actionsAriaLabel)).performClick()
        compose.onNodeWithText(text(R.string.native_projectLock_menu)).performClick()
        compose.onNodeWithText(text(R.string.native_projectLock_dialogTitle)).assertIsDisplayed()
        compose.onNodeWithText(text(R.string.native_projectLock_preset7Days)).performClick()
        compose.onNodeWithText(text(R.string.native_projectLock_confirm)).performClick()

        assertEquals(listOf(today.plusDays(7)), lockedDates)
    }
}

/** Comfortably longer than any long-press timeout. */
private const val LONG_PRESS_HOLD_MILLIS = 1_000L
