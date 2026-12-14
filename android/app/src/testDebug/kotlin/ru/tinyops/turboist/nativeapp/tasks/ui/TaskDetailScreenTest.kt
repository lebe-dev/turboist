package ru.tinyops.turboist.nativeapp.tasks.ui

import android.app.Application
import androidx.annotation.StringRes
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertTextEquals
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performImeAction
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import kotlinx.coroutines.flow.MutableSharedFlow
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import ru.tinyops.turboist.core.model.DayPart
import ru.tinyops.turboist.core.model.Label
import ru.tinyops.turboist.core.model.Priority
import ru.tinyops.turboist.core.model.Task
import ru.tinyops.turboist.core.model.TaskStatus
import ru.tinyops.turboist.core.model.view.TaskRelationGroup
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.tasks.BlockerRef
import ru.tinyops.turboist.nativeapp.tasks.TaskDetailUiState
import ru.tinyops.turboist.nativeapp.tasks.TaskListMessage
import ru.tinyops.turboist.nativeapp.tasks.TaskPlacement
import ru.tinyops.turboist.nativeapp.tasks.TaskRelationRef
import ru.tinyops.turboist.nativeapp.tasks.task
import ru.tinyops.turboist.nativeapp.tasks.taskListRows
import ru.tinyops.turboist.nativeapp.ui.theme.TurboistTheme
import java.time.LocalDate
import java.time.ZoneId
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/**
 * The detail screen composed for real, in every state it has to survive.
 *
 * The point of composing rather than asserting over the state object is that
 * this screen's rules are drawing rules: a blocked task must show a padlock and
 * refuse the tap, a description written in markup must read as prose rather than
 * as asterisks, a task the device does not hold must say so instead of showing
 * an empty form. None of that is visible from the state alone.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], qualifiers = "w411dp-h891dp", application = Application::class)
class TaskDetailScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val zone: ZoneId = ZoneId.of("Europe/Moscow")
    private val today: LocalDate = LocalDate.of(2026, 3, 12)
    private val messages = MutableSharedFlow<TaskListMessage>(extraBufferCapacity = 4)

    private val performed = mutableListOf<String>()

    private val opened = mutableListOf<String>()

    private fun text(resId: Int): String = RuntimeEnvironment.getApplication().getString(resId)

    private fun callbacks() =
        TaskDetailCallbacks(
            onBack = { performed += "back" },
            onRefresh = { performed += "refresh" },
            onToggleComplete = { performed += "toggle" },
            onRename = { performed += "rename $it" },
            onDescribe = { performed += "describe $it" },
            onPriority = { performed += "priority ${it.wire}" },
            onDayPart = { performed += "dayPart ${it.wire}" },
            onPlanState = { performed += "plan ${it.wire}" },
            onDueDate = { performed += "dueDate $it" },
            onDueTime = { performed += "dueTime $it" },
            onDeadlineDate = { performed += "deadlineDate $it" },
            onDeadlineTime = { performed += "deadlineTime $it" },
            onRecurrence = { performed += "recurrence $it" },
            onLabels = { performed += "labels $it" },
            onComplex = { performed += "complex $it" },
            onPrivate = { performed += "private $it" },
            onTogglePin = { performed += "pin" },
            onCancelTask = { performed += "cancel" },
            onDuplicate = { performed += "duplicate" },
            onMove = { performed += "move $it" },
            onDelete = { performed += "delete" },
            onAddSubtask = { performed += "subtask $it" },
            onToggleSubtask = { performed += "toggleSubtask ${it.localId}" },
            onSearchRelations = { performed += "searchRelations $it" },
            onAddRelation = { peer, group -> performed += "addRelation $peer $group" },
            onRemoveRelation = { performed += "removeRelation $it" },
            onOpenTask = { performed += "open $it" },
            onOpenProject = { performed += "openProject $it" },
            onOpenContext = { performed += "openContext $it" },
            onCreateLabel = { performed += "createLabel $it" },
        )

    private fun show(state: TaskDetailUiState) {
        compose.setContent {
            TurboistTheme {
                TaskDetailScreen(
                    state = state,
                    zone = zone,
                    today = today,
                    moveOptions = emptyList(),
                    messages = messages,
                    callbacks = callbacks(),
                )
            }
        }
        compose.waitForIdle()
    }

    /** Composes the screen with link opening captured rather than handed to a browser. */
    private fun showCapturingLinks(state: TaskDetailUiState) {
        val recorder =
            object : UriHandler {
                override fun openUri(uri: String) {
                    opened += uri
                }
            }
        compose.setContent {
            CompositionLocalProvider(LocalUriHandler provides recorder) {
                TurboistTheme {
                    TaskDetailScreen(
                        state = state,
                        zone = zone,
                        today = today,
                        moveOptions = emptyList(),
                        messages = messages,
                        callbacks = callbacks(),
                    )
                }
            }
        }
        compose.waitForIdle()
    }

    private fun stateOf(
        task: Task,
        blockers: List<BlockerRef> = emptyList(),
        relations: List<TaskRelationRef> = emptyList(),
        openSubtasks: List<Task> = emptyList(),
        doneSubtasks: List<Task> = emptyList(),
        placement: TaskPlacement = TaskPlacement(),
        priorityLocked: Boolean = false,
        knownLabels: List<Label> = emptyList(),
    ) = TaskDetailUiState(
        loading = false,
        task = task,
        placement = placement,
        blockers = blockers,
        relations = relations,
        openSubtasks = taskListRows(openSubtasks, emptyMap()),
        doneSubtasks = taskListRows(doneSubtasks, emptyMap()),
        priorityLocked = priorityLocked,
        knownLabels = knownLabels,
    )

    private fun label(
        localId: Long,
        name: String,
    ) = Label(localId = localId, serverId = localId, name = name, createdAt = 0, updatedAt = 0)

    private fun link(
        peerLocalId: Long,
        group: TaskRelationGroup,
        title: String,
        status: TaskStatus = TaskStatus.OPEN,
        id: Long = peerLocalId,
    ) = TaskRelationRef(
        relationLocalId = id,
        group = group,
        peerLocalId = peerLocalId,
        peerServerId = peerLocalId,
        peerTitle = title,
        peerStatus = status,
    )

    @Test
    fun `an open task shows its title and offers to be ticked off`() {
        show(stateOf(task(1, title = "Buy milk", priority = Priority.HIGH)))

        compose.onAllNodesWithText("Buy milk").onFirst().assertIsDisplayed()
        compose.onNodeWithContentDescription(text(R.string.task_markComplete)).assertIsDisplayed()
        compose.onNodeWithContentDescription(text(R.string.native_priority_p1)).assertIsDisplayed()
    }

    @Test
    fun `a finished task offers to be put back`() {
        show(stateOf(task(1, status = TaskStatus.COMPLETED, completedAt = 1_000L)))

        compose.onNodeWithContentDescription(text(R.string.task_markIncomplete)).assertIsDisplayed()
        // Where the task stands is the first half of the folded record's summary
        // line, so it reads without opening anything.
        compose
            .onAllNodesWithText(text(R.string.native_task_statusCompleted), substring = true)
            .onFirst()
            .performScrollTo()
            .assertIsDisplayed()
    }

    @Test
    fun `a blocked task shows a padlock, names what is in the way, and refuses the tap`() {
        show(
            stateOf(
                task(1, title = "Fit the shelf"),
                blockers = listOf(BlockerRef(taskLocalId = 2, serverId = 2, title = "Order brackets")),
            ),
        )

        compose.onNodeWithContentDescription(text(R.string.task_blockedTooltip)).assertIsNotEnabled()
        compose.onNodeWithText(text(R.string.page_task_relation_blockedBy)).assertIsDisplayed()
        compose.onNodeWithText("Order brackets").assertIsDisplayed()
    }

    @Test
    fun `tapping the work that is in the way opens it`() {
        show(
            stateOf(
                task(1),
                blockers = listOf(BlockerRef(taskLocalId = 42, serverId = 7, title = "Order brackets")),
            ),
        )

        compose.onNodeWithText("Order brackets").performClick()

        assertEquals(listOf("open 42"), performed)
    }

    @Test
    fun `a priority the project decides is shown, explained and not offered`() {
        show(stateOf(task(1, title = "In the plan", priority = Priority.HIGH), priorityLocked = true))

        compose.onNodeWithText(text(R.string.page_task_priorityLockedByTroiki)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithContentDescription(text(R.string.native_priority_p1)).assertIsNotEnabled()

        compose.onNodeWithContentDescription(text(R.string.native_priority_p3)).performClick()

        assertEquals(emptyList(), performed)
    }

    @Test
    fun `a description written in markup reads as prose`() {
        show(stateOf(task(1, description = "- first item\n- **second** item")))

        // The markers themselves are gone; the words they marked are not.
        compose.onNodeWithText("first item").performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("second item").performScrollTo().assertIsDisplayed()
    }

    @Test
    fun `a description with no markup is shown exactly as it was typed`() {
        show(stateOf(task(1, description = "2 * 3 = 6")))

        compose.onNodeWithText("2 * 3 = 6").performScrollTo().assertIsDisplayed()
    }

    @Test
    fun `two links sharing a long prefix are told apart and each opens its own address`() {
        val first = "https://example.com/projects/turboist/android/very/long/shared/prefix/12"
        val second = "https://example.com/projects/turboist/android/very/long/shared/prefix/34"
        showCapturingLinks(stateOf(task(1, description = "$first and $second")))

        val firstLabel = "example.com/projects/turboist/android/very/long/shared/prefix/12"
        val secondLabel = "example.com/projects/turboist/android/very/long/shared/prefix/34"
        compose
            .onNodeWithText(firstLabel)
            .performScrollTo()
            .assertIsDisplayed()
            .assertTextEquals(firstLabel)
        compose
            .onNodeWithText(secondLabel)
            .performScrollTo()
            .assertIsDisplayed()
            .assertTextEquals(secondLabel)

        compose.onNodeWithText(firstLabel).performScrollTo().performClick()
        compose.onNodeWithText(secondLabel).performScrollTo().performClick()

        assertEquals(listOf(first, second), opened)
    }

    @Test
    fun `a task with no description offers to be given one`() {
        show(stateOf(task(1)))

        // An empty description is a gap the user can fill rather than a fact
        // about the task, so the row says what tapping it does.
        compose.onNodeWithText(text(R.string.native_task_addDescription)).performScrollTo().assertIsDisplayed()
    }

    @Test
    fun `subtasks are listed, finished ones folded under their own heading`() {
        show(
            stateOf(
                task(1),
                openSubtasks = listOf(task(2, title = "Wash up", parentLocalId = 1)),
                doneSubtasks = listOf(task(3, title = "Dry up", parentLocalId = 1, status = TaskStatus.COMPLETED)),
            ),
        )

        compose.onNodeWithText(text(R.string.page_task_subtasks)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("Wash up").performScrollTo().assertIsDisplayed()
        compose.onAllNodesWithText("Dry up").assertCountEquals(0)

        compose
            .onNodeWithText(text(R.string.native_task_completedSubtasks) + " · 1")
            .performScrollTo()
            .performClick()
        compose.onNodeWithText("Dry up").performScrollTo().assertIsDisplayed()
    }

    @Test
    fun `a task in the inbox is told why it has no subtasks instead of being offered a field`() {
        show(stateOf(task(1, inboxId = 1), placement = TaskPlacement(inInbox = true)))

        compose
            .onNodeWithText(text(R.string.page_task_inboxSubtasksNoticePre))
            .performScrollTo()
            .assertIsDisplayed()
        compose.onAllNodesWithText(text(R.string.page_task_addSubtaskPlaceholder)).assertCountEquals(0)
    }

    @Test
    fun `the add-subtask field opens on screen and adds the line that was typed`() {
        show(stateOf(task(1), openSubtasks = listOf(task(2, title = "First"))))

        compose
            .onNodeWithText(text(R.string.page_task_addSubtaskPlaceholder))
            .performScrollTo()
            .performClick()
        compose.waitForIdle()

        // Opened at the bottom of a long page, it has to be brought into view
        // for the keyboard to have something to type into.
        val field = compose.onNodeWithText(text(R.string.page_task_addSubtaskPlaceholder))
        field.assertIsDisplayed()
        field.performTextInput("Second")
        compose.onNodeWithText("Second").assertIsDisplayed().performImeAction()
        compose.waitForIdle()

        assertTrue("subtask Second" in performed)
    }

    @Test
    fun `a task the device does not hold says so`() {
        show(TaskDetailUiState(loading = false))

        compose.onNodeWithText(text(R.string.page_task_notFound)).assertIsDisplayed()
    }

    @Test
    fun `a refusal is raised as the sentence the user reads`() {
        show(stateOf(task(1)))

        messages.tryEmit(TaskListMessage.BLOCKED)
        compose.waitForIdle()

        compose.onNodeWithText(text(R.string.task_toast_blockedCannotComplete)).assertIsDisplayed()
    }

    @Test
    fun `choosing a priority reports the level that was chosen`() {
        show(stateOf(task(1, priority = Priority.NONE)))

        compose.onNodeWithContentDescription(text(R.string.native_priority_p2)).performScrollTo().performClick()

        assertEquals(listOf("priority medium"), performed)
    }

    @Test
    fun `each link is listed under what it says, with the task at the other end named`() {
        show(
            stateOf(
                task(1),
                relations =
                    listOf(
                        link(9, TaskRelationGroup.BLOCKED_BY, "Order the parts"),
                        link(10, TaskRelationGroup.BLOCKS, "Ship it"),
                        link(11, TaskRelationGroup.RELATED, "Read the spec"),
                    ),
            ),
        )

        compose.onNodeWithText(text(R.string.page_task_relation_blockedBy)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("Order the parts").performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(text(R.string.page_task_relation_blocks)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("Ship it").performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(text(R.string.page_task_relation_related)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("Read the spec").performScrollTo().assertIsDisplayed()
    }

    @Test
    fun `a part of the day is picked with one tap on its icon`() {
        show(stateOf(task(1)))

        compose.onNodeWithContentDescription(text(R.string.native_task_whenExpand)).performClick()
        compose.onNodeWithContentDescription(text(R.string.task_dayPart_evening)).performScrollTo().performClick()

        assertEquals(listOf("dayPart evening"), performed)
    }

    @Test
    fun `a task with no links shows only the way to add one`() {
        show(stateOf(task(1)))

        compose.onNodeWithText(text(R.string.page_task_addRelation)).performScrollTo().assertIsDisplayed()
        compose.onAllNodesWithText(text(R.string.page_task_relationEmpty)).assertCountEquals(0)
        compose.onAllNodesWithText(text(R.string.page_task_relation_blockedBy)).assertCountEquals(0)
    }

    @Test
    fun `tapping a link goes to the task at the other end`() {
        show(stateOf(task(1), relations = listOf(link(9, TaskRelationGroup.BLOCKED_BY, "Order the parts"))))

        compose.onNodeWithText("Order the parts").performScrollTo().performClick()

        assertEquals(listOf("open 9"), performed)
    }

    @Test
    fun `a link can be taken off from the task it is listed on`() {
        show(stateOf(task(1), relations = listOf(link(9, TaskRelationGroup.RELATED, "Read the spec", id = 77))))

        compose.onNodeWithContentDescription(text(R.string.page_task_relationRemove)).performScrollTo().performClick()

        assertEquals(listOf("removeRelation 77"), performed)
    }

    @Test
    fun `a link to work that is already finished is struck through rather than hidden`() {
        show(
            stateOf(
                task(1),
                relations =
                    listOf(
                        link(9, TaskRelationGroup.BLOCKED_BY, "Order the parts", status = TaskStatus.COMPLETED),
                    ),
            ),
        )

        // It is still why this task was waiting, so it stays on screen.
        compose.onNodeWithText("Order the parts").performScrollTo().assertIsDisplayed()
    }

    @Test
    fun `a link refused for being there already is raised as the sentence the user reads`() {
        show(stateOf(task(1)))

        messages.tryEmit(TaskListMessage.RELATION_EXISTS)
        compose.waitForIdle()

        compose.onNodeWithText(text(R.string.native_task_relationExists)).assertIsDisplayed()
    }

    @Test
    fun `only the labels the task carries are on the page`() {
        val bug = label(1, "bug")
        val magic = label(2, "magic")

        show(stateOf(task(1, labels = listOf(bug)), knownLabels = listOf(bug, magic)))

        compose.onNodeWithText("bug").performScrollTo().assertIsDisplayed()
        // Every other label in the workspace is a choice about the task rather
        // than a fact about it, and choices live in the sheet.
        compose.onAllNodesWithText("magic").assertCountEquals(0)
    }

    @Test
    fun `the workspace's labels are offered once the sheet is asked for`() {
        val bug = label(1, "bug")
        val magic = label(2, "magic")

        show(stateOf(task(1, labels = listOf(bug)), knownLabels = listOf(bug, magic)))
        compose.onNodeWithText(text(R.string.native_task_change)).performScrollTo().performClick()
        compose.waitForIdle()

        compose.onNodeWithText("magic").assertIsDisplayed()
    }

    @Test
    fun `a name typed into the label sheet that no label has is offered as a new label`() {
        val bug = label(1, "bug")

        show(stateOf(task(1), knownLabels = listOf(bug)))
        compose.onNodeWithText(text(R.string.common_add)).performScrollTo().performClick()
        compose.waitForIdle()
        compose.onNodeWithText(text(R.string.native_task_findLabel)).performTextInput("errands")
        compose.waitForIdle()

        val offer = RuntimeEnvironment.getApplication().getString(R.string.native_labels_create, "errands")
        compose.onNodeWithText(offer).performClick()

        assertEquals(listOf("createLabel errands"), performed)
    }

    @Test
    fun `the when card starts as one row and opens into its four`() {
        show(stateOf(task(1)))

        compose.onAllNodesWithText(text(R.string.native_task_deadline)).assertCountEquals(0)

        compose.onNodeWithText(text(R.string.native_task_whenEmpty)).performScrollTo().performClick()
        compose.waitForIdle()

        compose.onNodeWithText(text(R.string.native_task_deadline)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(text(R.string.page_task_repeat)).performScrollTo().assertIsDisplayed()
    }

    @Test
    fun `the folded when card puts a task on today or tomorrow with one tap`() {
        show(stateOf(task(1)))

        compose.onNodeWithText(text(R.string.common_today)).performScrollTo().performClick()
        compose.onNodeWithText(text(R.string.common_tomorrow)).performScrollTo().performClick()

        assertEquals(listOf("dueDate $today", "dueDate ${today.plusDays(1)}"), performed)
    }

    @Test
    fun `the folded when card clears the date with one tap`() {
        val due = today.atStartOfDay(zone).toInstant().toEpochMilli()
        show(stateOf(task(1, dueAt = due)))

        compose.onNodeWithContentDescription(text(R.string.task_actions_clearDate)).performScrollTo().performClick()

        assertEquals(listOf("dueDate null"), performed)
    }

    @Test
    fun `the unfolded when card clears the date with one tap`() {
        val due = today.atStartOfDay(zone).toInstant().toEpochMilli()
        show(stateOf(task(1, dueAt = due)))

        compose.onNodeWithContentDescription(text(R.string.native_task_whenExpand)).performClick()
        compose.onNodeWithContentDescription(text(R.string.task_actions_clearDate)).performScrollTo().performClick()

        assertEquals(listOf("dueDate null"), performed)
    }

    @Test
    fun `a task with no date offers nothing to clear`() {
        show(stateOf(task(1)))

        compose.onAllNodesWithContentDescription(text(R.string.task_actions_clearDate)).assertCountEquals(0)
    }

    @Test
    fun `the folded when card picks a part of the day beside the quick days`() {
        show(stateOf(task(1)))

        compose.onNodeWithContentDescription(text(R.string.task_dayPart_morning)).performScrollTo().performClick()

        assertEquals(listOf("dayPart morning"), performed)
    }

    @Test
    fun `tapping the part of the day already chosen on the folded card takes it back to any time`() {
        show(stateOf(task(1, dayPart = DayPart.EVENING)))

        compose.onNodeWithContentDescription(text(R.string.task_dayPart_evening)).performScrollTo().performClick()

        assertEquals(listOf("dayPart ${DayPart.NONE.wire}"), performed)
    }

    @Test
    fun `what the task has been through is folded away until it is asked for`() {
        show(stateOf(task(1)))

        compose.onAllNodesWithText(text(R.string.native_task_created)).assertCountEquals(0)

        compose.onNodeWithText(text(R.string.native_task_details)).performScrollTo().performClick()
        compose.waitForIdle()

        compose.onNodeWithText(text(R.string.native_task_created)).performScrollTo().assertIsDisplayed()
    }

    @Test
    fun `everything that can be done to the task waits behind one control`() {
        show(stateOf(task(1)))

        compose.onAllNodesWithText(text(R.string.task_actions_duplicate)).assertCountEquals(0)

        compose.onNodeWithContentDescription(text(R.string.native_task_more)).performClick()
        compose.waitForIdle()

        compose.onNodeWithText(text(R.string.task_actions_duplicate)).assertIsDisplayed()
    }

    @Test
    fun `a task that already has work under it cannot be split, and the reason is on the row`() {
        show(stateOf(task(1), openSubtasks = listOf(task(2, title = "Wash up", parentLocalId = 1))))

        compose.onNodeWithContentDescription(text(R.string.native_task_more)).performClick()
        compose.waitForIdle()

        compose.onNodeWithText(text(R.string.task_actions_decomposeDisabled)).assertIsDisplayed()
    }

    @Test
    fun `the location row names where the task lives and opens its project`() {
        show(
            stateOf(
                task(1, projectLocalId = 4),
                placement = TaskPlacement(projectLocalId = 4, projectTitle = "Kitchen", sectionTitle = "Doing"),
            ),
        )

        compose.onNodeWithText("Kitchen · Doing").performScrollTo().assertIsDisplayed().performClick()

        assertEquals(listOf("openProject 4"), performed)
    }

    @Test
    fun `the location row of a subtask opens its parent`() {
        show(
            stateOf(
                task(2, projectLocalId = 4, parentLocalId = 1),
                placement =
                    TaskPlacement(
                        projectLocalId = 4,
                        projectTitle = "Kitchen",
                        parentLocalId = 1,
                        parentTitle = "Dinner",
                    ),
            ),
        )

        compose.onNodeWithText("Dinner").performScrollTo().performClick()

        assertEquals(listOf("open 1"), performed)
    }

    // --- dragging subtasks ----------------------------------------------------

    private fun showWithDrag(state: TaskDetailUiState) {
        compose.setContent {
            TurboistTheme {
                TaskDetailScreen(
                    state = state,
                    zone = zone,
                    today = today,
                    moveOptions = emptyList(),
                    messages = messages,
                    callbacks =
                        callbacks().copy(
                            onNestUnder = { dragged, target -> performed += "nest $dragged $target" },
                            onMakeDependent = { dragged, target -> performed += "depend $dragged $target" },
                            onDetachSubtask = { performed += "detach $it" },
                        ),
                )
            }
        }
        compose.waitForIdle()
    }

    /**
     * Long-presses [title], carries it over [over] when given, then onto the
     * panel's action labelled [action] and lets go there.
     *
     * The panel is how a drop is committed: the row under the finger only ever
     * says which task the drop is about.
     */
    private fun carryToAction(
        title: String,
        @StringRes action: Int,
        onto: String? = null,
    ) {
        // The target is brought on screen first, so the row carried to it is
        // still visible when the gesture starts; the page is long and its foot is
        // the only part the subtasks card occupies.
        onto?.let { compose.onNodeWithText(it).performScrollTo() }
        compose.onNodeWithText(title).performScrollTo()
        // Once the row is picked up the panel names the task too, so the row is
        // the first of the two from then on.
        val row = compose.onAllNodesWithText(title).onFirst()
        val rowTopLeft = row.fetchSemanticsNode().boundsInRoot.topLeft
        row.performTouchInput {
            down(center)
            advanceEventTime(viewConfiguration.longPressTimeoutMillis + 100)
            moveBy(Offset(0f, 4f))
        }
        compose.waitForIdle()
        onto?.let { there ->
            val target = compose.onNodeWithText(there).fetchSemanticsNode().boundsInRoot.center
            row.performTouchInput { moveTo(target - rowTopLeft) }
            compose.waitForIdle()
        }
        val actionCentre = compose.onNodeWithText(text(action)).fetchSemanticsNode().boundsInRoot.center
        row.performTouchInput {
            moveTo(actionCentre - rowTopLeft)
            up()
        }
        compose.waitForIdle()
    }

    @Test
    fun `a subtask carried over another and released on the nest action is nested under it`() {
        val subtasks =
            listOf(
                task(2, title = "Order the parts", parentLocalId = 1),
                task(3, title = "Assemble", parentLocalId = 1),
                task(4, title = "Paint it", parentLocalId = 1),
            )
        showWithDrag(stateOf(task(1, title = "Build a shelf"), openSubtasks = subtasks))

        carryToAction("Assemble", R.string.native_task_dragAction_nest, onto = "Paint it")

        assertEquals(listOf("nest 3 4"), performed)
    }

    /**
     * The drag reads the gesture before the row does, so both halves of that are
     * worth holding down: a tap is still the row's, and a hold that never moves
     * is the drag's and so is not mistaken for a tap.
     */
    @Test
    fun `a tap still opens a subtask, and holding one still without moving does nothing`() {
        showWithDrag(
            stateOf(
                task(1, title = "Build a shelf"),
                openSubtasks = listOf(task(3, title = "Assemble", parentLocalId = 1)),
            ),
        )
        compose.onNodeWithText("Assemble").performScrollTo().performClick()
        compose.waitForIdle()
        assertEquals(listOf("open 3"), performed)
        performed.clear()

        compose.onNodeWithText("Assemble").performTouchInput { down(center) }
        compose.mainClock.advanceTimeBy(LONG_PRESS_HOLD_MILLIS)
        compose.onAllNodesWithText("Assemble").onFirst().performTouchInput { up() }
        compose.waitForIdle()

        assertEquals(emptyList(), performed)
    }

    @Test
    fun `a subtask released on the lift-out action leaves its parent`() {
        val subtasks =
            listOf(
                task(2, title = "Order the parts", parentLocalId = 1),
                task(3, title = "Assemble", parentLocalId = 1),
            )
        showWithDrag(stateOf(task(1, title = "Build a shelf"), openSubtasks = subtasks))

        carryToAction("Assemble", R.string.native_task_dragAction_detach)

        assertEquals(listOf("detach 3"), performed)
    }

    @Test
    fun `the panel offers a dependency and names the row it will point at`() {
        val subtasks =
            listOf(
                task(2, title = "Order the parts", parentLocalId = 1),
                task(3, title = "Assemble", parentLocalId = 1),
                task(4, title = "Paint it", parentLocalId = 1),
            )
        showWithDrag(stateOf(task(1, title = "Build a shelf"), openSubtasks = subtasks))

        carryToAction("Assemble", R.string.native_task_dragAction_depend, onto = "Paint it")

        assertEquals(listOf("depend 3 4"), performed)
    }

    @Test
    fun `a subtask dragged up onto the row above it is nested under it`() {
        val subtasks =
            listOf(
                task(2, title = "Order the parts", parentLocalId = 1),
                task(3, title = "Assemble", parentLocalId = 1),
                task(4, title = "Paint it", parentLocalId = 1),
            )
        showWithDrag(stateOf(task(1, title = "Build a shelf"), openSubtasks = subtasks))

        carryToAction("Paint it", R.string.native_task_dragAction_nest, onto = "Assemble")

        assertEquals(listOf("nest 4 3"), performed)
    }

    @Test
    fun `lifting after long press keeps the panel open for tapping a target and action`() {
        val subtasks =
            listOf(
                task(2, title = "Order the parts", parentLocalId = 1),
                task(3, title = "Assemble", parentLocalId = 1),
                task(4, title = "Paint it", parentLocalId = 1),
            )
        showWithDrag(stateOf(task(1, title = "Build a shelf"), openSubtasks = subtasks))

        compose.onNodeWithText("Paint it").performScrollTo()
        compose.onNodeWithText("Assemble").performScrollTo().performTouchInput {
            down(center)
            advanceEventTime(viewConfiguration.longPressTimeoutMillis + 100)
            up()
        }
        compose.waitForIdle()

        compose.onNodeWithText(text(R.string.native_task_dragPanel_tapHint)).assertExists()
        compose.onNodeWithText("Paint it").performClick()
        compose.waitForIdle()
        compose.onNodeWithText(text(R.string.native_task_dragAction_nest)).performClick()
        compose.waitForIdle()

        assertEquals(listOf("nest 3 4"), performed)
    }

    @Test
    fun `the subtasks of a finished task are drawn as finished`() {
        val state =
            stateOf(
                task(1, status = TaskStatus.COMPLETED, completedAt = 1_000L),
                openSubtasks = listOf(task(2, title = "Sand it", parentLocalId = 1)),
            )
        show(state.copy(openSubtasks = state.openSubtasks.map { it.copy(ancestorCompleted = true) }))

        compose.onAllNodesWithContentDescription(text(R.string.task_markIncomplete)).assertCountEquals(2)
    }

    @Test
    fun `the label sheet leads with the labels applied lately`() {
        val labels = (1L..7L).map { label(it, "label $it") }
        show(stateOf(task(1), knownLabels = labels).copy(recentLabelOrder = listOf(6L, 2L)))

        compose.onNodeWithText(text(R.string.common_add)).performScrollTo().performClick()
        compose.waitForIdle()

        compose.onNodeWithText(text(R.string.label_picker_recent)).assertIsDisplayed()
        // Lifted into the recent row, so offered once rather than twice.
        compose.onAllNodesWithText("label 6").assertCountEquals(1)
    }

    @Test
    fun `the actions offer to copy the task as JSON`() {
        show(stateOf(task(1)))

        compose.onNodeWithContentDescription(text(R.string.native_task_more)).performClick()
        compose.waitForIdle()

        compose.onNodeWithText(text(R.string.task_actions_copyJson)).assertIsDisplayed()
    }
}

/** Comfortably longer than any long-press timeout. */
private const val LONG_PRESS_HOLD_MILLIS = 1_000L
