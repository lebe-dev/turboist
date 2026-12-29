package ru.tinyops.turboist.nativeapp.tasks

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import ru.tinyops.turboist.core.model.DayPart
import ru.tinyops.turboist.core.model.Label
import ru.tinyops.turboist.core.model.PlanState
import ru.tinyops.turboist.core.model.Priority
import ru.tinyops.turboist.core.model.Task
import ru.tinyops.turboist.core.model.TaskStatus
import ru.tinyops.turboist.core.model.view.BlockEdge
import ru.tinyops.turboist.core.model.view.DependencyDropRefusal
import ru.tinyops.turboist.core.model.view.NestDropRefusal
import ru.tinyops.turboist.core.model.view.TaskRelationGroup
import ru.tinyops.turboist.core.sync.write.TaskDestination
import ru.tinyops.turboist.core.sync.write.TaskEdit
import ru.tinyops.turboist.core.sync.write.WriteRefused
import ru.tinyops.turboist.nativeapp.labels.RecentLabels
import ru.tinyops.turboist.nativeapp.labels.withRecentLabel
import ru.tinyops.turboist.nativeapp.labelsuggest.FakeLabelSuggestions
import ru.tinyops.turboist.nativeapp.labelsuggest.SuggestionSurface
import ru.tinyops.turboist.nativeapp.sync.SyncScheduler
import ru.tinyops.turboist.nativeapp.templates.TemplateCapture
import ru.tinyops.turboist.nativeapp.templates.TemplateUse
import java.time.LocalDate
import java.time.ZoneId
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/**
 * What the task detail screen does when the user touches it.
 *
 * Two claims are checked over and over. Every write is applied without waiting
 * for a server, so nothing here has a network in it at all; and every field
 * editor sends exactly the field that changed, because a write carrying more
 * than that would overwrite whatever another device changed in the meantime.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class TaskDetailPresenterTest {
    private val zone: ZoneId = ZoneId.of("Europe/Moscow")
    private val content = MutableStateFlow<TaskDetailContent?>(null)
    private val actions = RecordingActions()
    private val sync = CountingScheduler()
    private val relationSearch = StubRelationSearch()

    /** Every write the screen can make, remembered rather than performed. */
    private class RecordingActions : TaskDetailActions {
        val calls = mutableListOf<String>()
        val edits = mutableListOf<TaskEdit>()
        var refuseWith: WriteRefused? = null

        private fun record(call: String) {
            calls += call
            refuseWith?.let { throw it }
        }

        override suspend fun complete(
            taskLocalId: Long,
            completedAt: Long?,
        ) = record("complete $taskLocalId")

        override suspend fun uncomplete(taskLocalId: Long) = record("uncomplete $taskLocalId")

        override suspend fun edit(
            taskLocalId: Long,
            edit: TaskEdit,
        ) {
            edits += edit
            record("edit $taskLocalId")
        }

        override suspend fun cancel(taskLocalId: Long) = record("cancel $taskLocalId")

        override suspend fun pin(taskLocalId: Long) = record("pin $taskLocalId")

        override suspend fun unpin(taskLocalId: Long) = record("unpin $taskLocalId")

        override suspend fun duplicate(taskLocalId: Long) = record("duplicate $taskLocalId")

        override suspend fun duplicateTo(
            taskLocalId: Long,
            dueAt: Long,
            dueHasTime: Boolean,
        ) = record("duplicateTo $taskLocalId $dueAt $dueHasTime")

        override suspend fun decompose(
            taskLocalId: Long,
            titles: List<String>,
        ) = record("decompose $taskLocalId ${titles.joinToString("|")}")

        override suspend fun plan(
            taskLocalId: Long,
            state: PlanState,
        ) = record("plan $taskLocalId ${state.wire}")

        override suspend fun move(
            taskLocalId: Long,
            destination: TaskDestination,
        ) = record("move $taskLocalId $destination")

        override suspend fun delete(taskLocalId: Long) = record("delete $taskLocalId")

        override suspend fun createSubtask(
            parentTaskLocalId: Long,
            title: String,
        ) = record("subtask $parentTaskLocalId $title")

        override suspend fun addRelation(
            taskLocalId: Long,
            peerTaskLocalId: Long,
            group: TaskRelationGroup,
        ) = record("addRelation $taskLocalId $peerTaskLocalId $group")

        override suspend fun removeRelation(
            taskLocalId: Long,
            relationLocalId: Long,
        ) = record("removeRelation $taskLocalId $relationLocalId")

        override suspend fun addBlocker(
            taskLocalId: Long,
            blockerLocalId: Long,
        ): Long {
            record("addBlocker $taskLocalId $blockerLocalId")
            return ADDED_RELATION_LOCAL_ID
        }

        override suspend fun createLabel(name: String): Long {
            record("createLabel $name")
            return CREATED_LABEL_LOCAL_ID
        }
    }

    /** A device that answers the picker with whatever a test put in it. */
    private class StubRelationSearch : TaskRelationSearch {
        var answer: List<TaskRelationCandidate> = emptyList()
        val asked = mutableListOf<String>()
        var recents: List<TaskRelationCandidate> = emptyList()
        val recentAsks = mutableListOf<Pair<Set<Long>, Int>>()

        override suspend fun candidates(typed: String): List<TaskRelationCandidate> {
            asked += typed
            return answer
        }

        override suspend fun recent(
            excluding: Set<Long>,
            limit: Int,
        ): List<TaskRelationCandidate> {
            recentAsks += excluding to limit
            return recents
        }
    }

    /** A sync engine nobody is supposed to need for any of this. */
    private class CountingScheduler : SyncScheduler {
        var requests = 0

        override suspend fun requestSyncNow() {
            requests++
        }
    }

    private fun detail(
        task: Task,
        subtasks: List<Task> = emptyList(),
        blockers: List<BlockerRef> = emptyList(),
        relations: List<TaskRelationRef> = emptyList(),
        placement: TaskPlacement = TaskPlacement(),
        knownLabels: List<Label> = emptyList(),
        priorityLockedByTroiki: Boolean = false,
        blockEdges: List<BlockEdge> = emptyList(),
    ) = TaskDetailContent(
        task = task,
        placement = placement,
        blockers = blockers,
        relations = relations,
        subtasks = subtasks,
        projectTitles = emptyMap(),
        knownLabels = knownLabels,
        priorityLockedByTroiki = priorityLockedByTroiki,
        blockEdges = blockEdges,
    )

    private fun link(
        peerLocalId: Long,
        group: TaskRelationGroup = TaskRelationGroup.BLOCKED_BY,
        title: String = "Order the parts",
        status: TaskStatus = TaskStatus.OPEN,
    ) = TaskRelationRef(
        relationLocalId = peerLocalId,
        group = group,
        peerLocalId = peerLocalId,
        peerServerId = peerLocalId,
        peerTitle = title,
        peerStatus = status,
    )

    private fun candidate(
        taskLocalId: Long,
        title: String = "Order the parts",
    ) = TaskRelationCandidate(
        taskLocalId = taskLocalId,
        serverId = taskLocalId,
        title = title,
        status = TaskStatus.OPEN,
        projectTitle = null,
    )

    @Test
    fun `the label picker is led by what the model suggests for the task, minus what it already has`() =
        runTest {
            val money = Label(localId = 1, name = "money", createdAt = 0, updatedAt = 0)
            val health = Label(localId = 2, name = "health", createdAt = 0, updatedAt = 0)
            val work = Label(localId = 3, name = "work", createdAt = 0, updatedAt = 0)
            val suggestions = FakeLabelSuggestions().apply { answer = listOf(1L, 2L, 3L) }
            val presenter =
                TaskDetailPresenter(
                    backgroundScope,
                    content,
                    actions,
                    sync,
                    labelSuggestions = suggestions,
                )
            backgroundScope.launch { presenter.state.collect {} }
            content.value =
                detail(
                    task(7, title = "Pay the rent", projectLocalId = 4, labels = listOf(health)),
                    knownLabels = listOf(money, health, work),
                )
            runCurrent()

            assertEquals(listOf("money", "work"), presenter.state.value.suggestedLabels.map { it.name })
            val asked = suggestions.asked.single()
            assertEquals("Pay the rent", asked.title)
            assertEquals(4L, asked.projectLocalId)
            assertEquals(7L, asked.taskLocalId, "the task must not vote for itself")
            assertEquals(SuggestionSurface.PICKER, asked.surface)
        }

    @Test
    fun `labels coming and going do not ask the model again`() =
        runTest {
            val money = Label(localId = 1, name = "money", createdAt = 0, updatedAt = 0)
            val suggestions = FakeLabelSuggestions().apply { answer = listOf(1L) }
            val presenter = TaskDetailPresenter(backgroundScope, content, actions, sync, labelSuggestions = suggestions)
            backgroundScope.launch { presenter.state.collect {} }
            content.value = detail(task(7, title = "Pay the rent"), knownLabels = listOf(money))
            runCurrent()
            content.value = detail(task(7, title = "Pay the rent", labels = listOf(money)), knownLabels = listOf(money))
            runCurrent()

            assertEquals(1, suggestions.asked.size)
            assertTrue(presenter.state.value.suggestedLabels.isEmpty())
        }

    @Test
    fun `the state carries the task it was given, and is no longer loading`() =
        runTest {
            val presenter = TaskDetailPresenter(backgroundScope, content, actions, sync)
            backgroundScope.launch { presenter.state.collect {} }
            content.value = detail(task(1, title = "Buy milk"))
            runCurrent()

            assertFalse(presenter.state.value.loading)
            assertEquals("Buy milk", presenter.state.value.task?.title)
            assertFalse(presenter.state.value.missing)
        }

    @Test
    fun `a task the replica does not hold is missing rather than merely unread`() =
        runTest {
            val presenter = TaskDetailPresenter(backgroundScope, content, actions, sync)
            assertFalse(presenter.state.value.missing, "nothing has been read yet, so nothing is known to be absent")

            backgroundScope.launch { presenter.state.collect {} }
            content.value = null
            runCurrent()

            assertTrue(presenter.state.value.missing)
        }

    @Test
    fun `renaming sends the title and nothing else`() =
        runTest {
            val presenter = open(task(1, title = "old", description = "kept", priority = Priority.HIGH))

            presenter.rename("new")
            runCurrent()

            assertEquals(listOf("title"), actions.edits.single().touchedFields())
            assertEquals("new", actions.edits.single().title)
        }

    @Test
    fun `renaming drops the spaces and stops the title ends with`() =
        runTest {
            val presenter = open(task(1, title = "old"))

            presenter.rename("  Buy milk. ")
            runCurrent()

            assertEquals("Buy milk", actions.edits.single().title)
        }

    @Test
    fun `each field editor sends one field`() =
        runTest {
            val presenter =
                open(task(1, title = "t", description = "d", priority = Priority.LOW, dayPart = DayPart.NONE))

            presenter.describe("longer")
            presenter.setPriority(Priority.HIGH)
            presenter.setDayPart(DayPart.MORNING)
            presenter.setComplex(true)
            presenter.setPrivate(true)
            presenter.setDueDate(LocalDate.of(2026, 3, 12), zone)
            runCurrent()

            assertEquals(
                listOf(
                    listOf("description"),
                    listOf("priority"),
                    listOf("dayPart"),
                    listOf("isComplex"),
                    listOf("isPrivate"),
                    listOf("dueAt"),
                ),
                actions.edits.map { it.touchedFields() },
            )
        }

    @Test
    fun `a priority the project already decides is neither applied nor queued`() =
        runTest {
            val presenter =
                open(task(1, title = "In the plan", priority = Priority.HIGH), priorityLockedByTroiki = true)

            presenter.setPriority(Priority.LOW)
            runCurrent()

            assertTrue(presenter.state.value.priorityLocked, "the screen has to say why the field is not offered")
            assertTrue(actions.edits.isEmpty(), "the server refuses this edit, so nothing may be queued")
            assertEquals(Priority.HIGH, presenter.state.value.task?.priority)
        }

    @Test
    fun `an editor handed the value the task already has sends nothing`() =
        runTest {
            val presenter =
                open(
                    task(
                        1,
                        title = "same",
                        description = "same too",
                        priority = Priority.HIGH,
                        dayPart = DayPart.EVENING,
                        isComplex = true,
                        isPrivate = true,
                    ),
                )

            presenter.rename("same")
            presenter.describe("same too")
            presenter.setPriority(Priority.HIGH)
            presenter.setDayPart(DayPart.EVENING)
            presenter.setComplex(true)
            presenter.setPrivate(true)
            presenter.setLabels(emptyList())
            runCurrent()

            assertTrue(actions.edits.isEmpty(), "nothing changed, so nothing should have been queued")
            assertTrue(actions.calls.isEmpty())
        }

    @Test
    fun `a title trimmed to nothing is refused rather than sent`() =
        runTest {
            val presenter = open(task(1, title = "Buy milk"))

            presenter.rename("   ")
            runCurrent()

            assertTrue(actions.edits.isEmpty())
        }

    @Test
    fun `labels are sent as the whole set, and only when the set changed`() =
        runTest {
            val urgent = Label(localId = 7, name = "urgent", createdAt = 0, updatedAt = 0)
            val presenter = open(task(1, labels = listOf(urgent)))

            presenter.setLabels(listOf("urgent"))
            runCurrent()
            assertTrue(actions.edits.isEmpty())

            presenter.setLabels(listOf("urgent", "home"))
            runCurrent()
            assertEquals(listOf("labels"), actions.edits.single().touchedFields())
            assertEquals(listOf("urgent", "home"), actions.edits.single().labels)
        }

    @Test
    fun `taking a tag off a subtask sends its other labels and nothing else`() =
        runTest {
            val presenter = open(task(1))
            val subtask =
                task(
                    2,
                    parentLocalId = 1,
                    labels = listOf(label(1, "money"), label(2, "health"), label(3, "work")),
                )

            presenter.removeLabel(subtask, label(2, "health"))
            runCurrent()

            val edit = actions.edits.single()
            assertEquals(listOf("labels"), edit.touchedFields())
            assertEquals(listOf("money", "work"), edit.labels)
        }

    @Test
    fun `planning is its own write, not a field edit`() =
        runTest {
            // The plan state carries the open work beneath the task with it, which
            // a patch of one column would not.
            val presenter = open(task(1))

            presenter.setPlanState(PlanState.BACKLOG)
            runCurrent()

            assertTrue(actions.edits.isEmpty())
            assertEquals(listOf("plan 1 backlog"), actions.calls)
        }

    @Test
    fun `ticking an open task completes it, and ticking a finished one puts it back`() =
        runTest {
            val presenter = open(task(1))
            presenter.toggleComplete()
            runCurrent()
            assertEquals(listOf("complete 1"), actions.calls)

            content.value = detail(task(1, status = TaskStatus.COMPLETED, completedAt = 5L))
            runCurrent()
            presenter.toggleComplete()
            runCurrent()
            assertEquals(listOf("complete 1", "uncomplete 1"), actions.calls)
        }

    @Test
    fun `a refused completion is reported as blocked rather than thrown`() =
        runTest {
            val presenter = open(task(1))
            val said = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { said += it } }
            actions.refuseWith = WriteRefused.TaskBlocked(listOf(2L))

            presenter.toggleComplete()
            runCurrent()

            assertEquals(listOf(TaskListMessage.BLOCKED), said)
        }

    @Test
    fun `an edit the Today lock refuses says so rather than failing silently`() =
        runTest {
            val presenter = open(task(1))
            val said = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { said += it } }
            actions.refuseWith = WriteRefused.TodayLocked(untilMillis = 0L)

            presenter.setDueDate(LocalDate.of(2026, 3, 12), zone)
            runCurrent()

            assertEquals(listOf(TaskListMessage.TODAY_LOCKED), said)
        }

    @Test
    fun `a completion the Today lock refuses is explained as finished work, not as scheduling`() =
        runTest {
            val presenter = open(task(1))
            val said = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { said += it } }
            actions.refuseWith = WriteRefused.TodayLocked(untilMillis = 0L)

            presenter.toggleComplete()
            runCurrent()

            assertEquals(listOf(TaskListMessage.TODAY_LOCKED_COMPLETE), said)
        }

    @Test
    fun `any other refusal says only that the change did not happen`() =
        runTest {
            val presenter = open(task(1))
            val said = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { said += it } }
            actions.refuseWith = WriteRefused.PinLimitReached(10)

            presenter.togglePin()
            runCurrent()

            assertEquals(listOf(TaskListMessage.FAILED), said)
        }

    @Test
    fun `a task with open blockers reads as blocked until it is finished`() =
        runTest {
            val presenter =
                open(task(1), blockers = listOf(BlockerRef(taskLocalId = 2, serverId = 2, title = "Order parts")))
            assertTrue(presenter.state.value.blocked)

            content.value =
                detail(
                    task(1, status = TaskStatus.COMPLETED),
                    blockers = listOf(BlockerRef(taskLocalId = 2, serverId = 2, title = "Order parts")),
                )
            runCurrent()

            assertFalse(presenter.state.value.blocked, "a finished task cannot be waiting on anything")
        }

    @Test
    fun `pinning and unpinning follow the state the task is in`() =
        runTest {
            val presenter = open(task(1, isPinned = true))
            presenter.togglePin()
            runCurrent()

            assertEquals(listOf("unpin 1"), actions.calls)
        }

    @Test
    fun `a task without a counter in its title is copied as it is`() =
        runTest {
            val presenter = open(task(1, title = "Read a chapter"))

            presenter.duplicate(LocalDate.of(2026, 3, 11), zone)
            runCurrent()

            assertEquals(listOf("duplicate 1"), actions.calls)
        }

    @Test
    fun `a task with a counter in its title is copied onto tomorrow at the same time`() =
        runTest {
            val today = LocalDate.of(2026, 3, 11)
            val dueToday = today.atTime(18, 30).atZone(zone).toInstant().toEpochMilli()
            val presenter = open(task(1, title = "Read a chapter (3)", dueAt = dueToday, dueHasTime = true))

            presenter.duplicate(today, zone)
            runCurrent()

            val evening = today.plusDays(1).atTime(18, 30).atZone(zone).toInstant().toEpochMilli()
            assertEquals(listOf("duplicateTo 1 $evening true"), actions.calls)
        }

    @Test
    fun `a counted task with no time is copied onto the start of tomorrow`() =
        runTest {
            val today = LocalDate.of(2026, 3, 11)
            val presenter = open(task(1, title = "Run (12)"))

            presenter.duplicate(today, zone)
            runCurrent()

            val midnight = today.plusDays(1).atStartOfDay(zone).toInstant().toEpochMilli()
            assertEquals(listOf("duplicateTo 1 $midnight false"), actions.calls)
        }

    @Test
    fun `deleting the task tells the screen to go back when it has no parent or project`() =
        runTest {
            val presenter = open(task(1, parentLocalId = null, projectLocalId = null))
            val destinations = mutableListOf<TaskDeletionDestination>()
            backgroundScope.launch { presenter.deleted.collect { destinations += it } }

            presenter.delete()
            runCurrent()

            assertEquals(listOf("delete 1"), actions.calls)
            assertEquals(listOf<TaskDeletionDestination>(TaskDeletionDestination.Back), destinations)
        }

    @Test
    fun `deleting a subtask redirects to its parent task even when inside a project`() =
        runTest {
            val presenter = open(task(1, parentLocalId = 42L, projectLocalId = 7L))
            val destinations = mutableListOf<TaskDeletionDestination>()
            backgroundScope.launch { presenter.deleted.collect { destinations += it } }

            presenter.delete()
            runCurrent()

            assertEquals(listOf("delete 1"), actions.calls)
            assertEquals(listOf<TaskDeletionDestination>(TaskDeletionDestination.ParentTask(42L)), destinations)
        }

    @Test
    fun `deleting a task inside a project redirects to its project`() =
        runTest {
            val presenter = open(task(1, parentLocalId = null, projectLocalId = 7L))
            val destinations = mutableListOf<TaskDeletionDestination>()
            backgroundScope.launch { presenter.deleted.collect { destinations += it } }

            presenter.delete()
            runCurrent()

            assertEquals(listOf("delete 1"), actions.calls)
            assertEquals(listOf<TaskDeletionDestination>(TaskDeletionDestination.Project(7L)), destinations)
        }

    @Test
    fun `a delete the write path refuses leaves the screen where it is`() =
        runTest {
            val presenter = open(task(1))
            val destinations = mutableListOf<TaskDeletionDestination>()
            backgroundScope.launch { presenter.deleted.collect { destinations += it } }
            actions.refuseWith = WriteRefused.RowMissing("task", 1)

            presenter.delete()
            runCurrent()

            assertTrue(destinations.isEmpty())
        }

    @Test
    fun `an empty subtask title is not written down`() =
        runTest {
            val presenter = open(task(1))

            presenter.addSubtask("  ")
            presenter.addSubtask(" Wash up ")
            runCurrent()

            assertEquals(listOf("subtask 1 Wash up"), actions.calls)
        }

    @Test
    fun `a new subtask loses the spaces and dots its title ends with`() =
        runTest {
            val presenter = open(task(1))

            presenter.addSubtask("Buy milk.")
            presenter.addSubtask("Wait... ")
            presenter.addSubtask("Read v1.2 notes . .")
            runCurrent()

            assertEquals(listOf("subtask 1 Buy milk", "subtask 1 Wait", "subtask 1 Read v1.2 notes"), actions.calls)
        }

    @Test
    fun `a subtask title made only of dots is not written down`() =
        runTest {
            val presenter = open(task(1))

            presenter.addSubtask(" ... ")
            runCurrent()

            assertEquals(emptyList(), actions.calls)
        }

    @Test
    fun `finished subtasks are kept apart from the open ones`() =
        runTest {
            val presenter =
                open(
                    task(1),
                    subtasks =
                        listOf(
                            task(2, parentLocalId = 1),
                            task(3, parentLocalId = 1, status = TaskStatus.COMPLETED),
                        ),
                )

            assertEquals(listOf(2L), presenter.state.value.openSubtasks.map { it.task.localId })
            assertEquals(listOf(3L), presenter.state.value.doneSubtasks.map { it.task.localId })
        }

    @Test
    fun `moving the task hands the destination straight to the write path`() =
        runTest {
            val presenter = open(task(1))

            presenter.move(TaskDestination.InSection(9))
            runCurrent()

            assertEquals(listOf("move 1 ${TaskDestination.InSection(9)}"), actions.calls)
        }

    @Test
    fun `every write is made without asking the sync engine for anything`() =
        runTest {
            val presenter = open(task(1))

            presenter.rename("changed")
            presenter.setPriority(Priority.HIGH)
            presenter.toggleComplete()
            presenter.duplicate(LocalDate.of(2026, 3, 11), zone)
            runCurrent()

            assertEquals(0, sync.requests, "the screen must work with no network at all")
        }

    @Test
    fun `pulling the screen down asks the sync engine to catch up`() =
        runTest {
            val presenter = open(task(1))

            presenter.refresh()
            runCurrent()

            assertEquals(1, sync.requests)
        }

    // --- links to other tasks ------------------------------------------

    @Test
    fun `the links the task carries reach the screen grouped by what they say`() =
        runTest {
            val presenter =
                open(
                    task(1),
                    relations =
                        listOf(
                            link(2, TaskRelationGroup.BLOCKED_BY),
                            link(3, TaskRelationGroup.BLOCKS, title = "Ship it"),
                            link(4, TaskRelationGroup.RELATED, title = "Read the spec"),
                        ),
                )

            val peersIn = { group: TaskRelationGroup ->
                presenter.state.value.relationsIn(group).map { it.peerLocalId }
            }
            assertEquals(listOf(2L), peersIn(TaskRelationGroup.BLOCKED_BY))
            assertEquals(listOf(3L), peersIn(TaskRelationGroup.BLOCKS))
            assertEquals(listOf(4L), peersIn(TaskRelationGroup.RELATED))
        }

    @Test
    fun `adding a link names the peer and what the link says`() =
        runTest {
            val presenter = open(task(1))

            presenter.addRelation(7, TaskRelationGroup.BLOCKED_BY)
            runCurrent()

            assertEquals(listOf("addRelation 1 7 BLOCKED_BY"), actions.calls)
        }

    @Test
    fun `the picker never offers the task itself or a task already linked`() =
        runTest {
            val presenter = open(task(1), relations = listOf(link(2)))
            relationSearch.answer = listOf(candidate(1), candidate(2), candidate(3, title = "Free"))

            presenter.searchRelationCandidates("or")
            runCurrent()

            // Both would be turned down by the write path, so neither is put in
            // front of the user in the first place.
            assertEquals(listOf(3L), presenter.state.value.relationCandidates.map { it.taskLocalId })
        }

    @Test
    fun `an empty search offers the recently opened tasks, minus the task and its links`() =
        runTest {
            val presenter = open(task(1), relations = listOf(link(2)))
            relationSearch.recents = listOf(candidate(3), candidate(4))

            presenter.searchRelationCandidates("")
            runCurrent()

            assertEquals(listOf(3L, 4L), presenter.state.value.relationCandidates.map { it.taskLocalId })
            assertEquals(setOf(1L, 2L), relationSearch.recentAsks.single().first)
            assertEquals(5, relationSearch.recentAsks.single().second)
        }

    @Test
    fun `an empty search asks the device nothing`() =
        runTest {
            val presenter = open(task(1))
            relationSearch.answer = listOf(candidate(3))
            presenter.searchRelationCandidates("or")
            runCurrent()

            presenter.searchRelationCandidates("  ")
            runCurrent()

            assertTrue(presenter.state.value.relationCandidates.isEmpty())
            assertEquals(listOf("or"), relationSearch.asked)
        }

    @Test
    fun `a link that was made empties the picker behind it`() =
        runTest {
            val presenter = open(task(1))
            relationSearch.answer = listOf(candidate(7))
            presenter.searchRelationCandidates("or")
            runCurrent()

            presenter.addRelation(7, TaskRelationGroup.RELATED)
            runCurrent()

            assertTrue(presenter.state.value.relationCandidates.isEmpty())
        }

    @Test
    fun `a link that is already there is reported as such rather than as a failure`() =
        runTest {
            val presenter = open(task(1))
            val said = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { said += it } }
            actions.refuseWith = WriteRefused.RelationExists(4)

            presenter.addRelation(7, TaskRelationGroup.RELATED)
            runCurrent()

            assertEquals(listOf(TaskListMessage.RELATION_EXISTS), said)
        }

    @Test
    fun `a link that would leave both tasks waiting is reported as such`() =
        runTest {
            val presenter = open(task(1))
            val said = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { said += it } }
            actions.refuseWith = WriteRefused.RelationCycle(blockerLocalId = 7, blockedLocalId = 1)

            presenter.addRelation(7, TaskRelationGroup.BLOCKED_BY)
            runCurrent()

            assertEquals(listOf(TaskListMessage.RELATION_CYCLE), said)
        }

    @Test
    fun `removing a link names the task it is being removed from`() =
        runTest {
            val presenter = open(task(1), relations = listOf(link(2)))

            presenter.removeRelation(2)
            runCurrent()

            assertEquals(listOf("removeRelation 1 2"), actions.calls)
        }

    @Test
    fun `linking asks the sync engine for nothing`() =
        runTest {
            val presenter = open(task(1))
            relationSearch.answer = listOf(candidate(7))

            presenter.searchRelationCandidates("or")
            presenter.addRelation(7, TaskRelationGroup.RELATED)
            presenter.removeRelation(2)
            runCurrent()

            assertEquals(0, sync.requests, "the whole of it is answered from the device")
        }

    @Test
    fun `splitting asks for the titles typed, trimmed, without stops and without blank lines`() =
        runTest {
            val presenter = open(task(1, title = "Draft outline"))

            presenter.decompose(listOf("  Review with team. ", "", "   ", "Publish..."))
            runCurrent()

            assertEquals(listOf("decompose 1 Review with team|Publish"), actions.calls)
        }

    @Test
    fun `an outline with nothing in it asks for nothing`() =
        runTest {
            val presenter = open(task(1, title = "Draft outline"))

            presenter.decompose(listOf("   ", ""))
            runCurrent()

            assertEquals(emptyList(), actions.calls, "a split into no tasks would only delete the task")
        }

    @Test
    fun `a split the device refuses is reported in the split's own words`() =
        runTest {
            val presenter = open(task(1, title = "Draft outline"))
            val said = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { said += it } }
            actions.refuseWith = WriteRefused.Invalid("a task with subtasks cannot be split")

            presenter.decompose(listOf("Review with team"))
            runCurrent()

            assertEquals(listOf(TaskListMessage.DECOMPOSE_FAILED), said)
        }

    @Test
    fun `cutting a template out of the task says so, because nothing on this screen changes`() =
        runTest {
            val capture = RecordingCapture()
            val presenter =
                TaskDetailPresenter(backgroundScope, content, actions, sync, relationSearch, capture)
            backgroundScope.launch { presenter.state.collect {} }
            val said = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { said += it } }
            content.value = detail(task(1, title = "Ship the site"))
            runCurrent()

            presenter.createTemplate()
            runCurrent()

            assertEquals(listOf(1L), capture.captured)
            assertEquals(listOf(TaskListMessage.TEMPLATE_CREATED), said)
        }

    @Test
    fun `a template that could not be cut says that instead`() =
        runTest {
            val capture = RecordingCapture().apply { refuseWith = WriteRefused.RowMissing("task", 1) }
            val presenter =
                TaskDetailPresenter(backgroundScope, content, actions, sync, relationSearch, capture)
            backgroundScope.launch { presenter.state.collect {} }
            val said = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { said += it } }
            content.value = detail(task(1, title = "Ship the site"))
            runCurrent()

            presenter.createTemplate()
            runCurrent()

            assertEquals(listOf(TaskListMessage.TEMPLATE_FAILED), said)
        }

    @Test
    fun `using a template nests its tree under the task, with nothing to say`() =
        runTest {
            val use = RecordingTemplateUse()
            val presenter =
                TaskDetailPresenter(backgroundScope, content, actions, sync, relationSearch, templateUse = use)
            backgroundScope.launch { presenter.state.collect {} }
            val said = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { said += it } }
            content.value = detail(task(1, title = "Ship the site"))
            runCurrent()

            presenter.useTemplate(7)
            runCurrent()

            assertEquals(listOf(7L to 1L), use.used)
            assertEquals(emptyList(), said, "the work appears on the screen, so there is nothing to report")
        }

    @Test
    fun `a template that could not be used says that`() =
        runTest {
            val use = RecordingTemplateUse().apply { refuseWith = WriteRefused.RowMissing("task", 1) }
            val presenter =
                TaskDetailPresenter(backgroundScope, content, actions, sync, relationSearch, templateUse = use)
            backgroundScope.launch { presenter.state.collect {} }
            val said = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { said += it } }
            content.value = detail(task(1, title = "Ship the site"))
            runCurrent()

            presenter.useTemplate(7)
            runCurrent()

            assertEquals(listOf(TaskListMessage.TEMPLATE_ADD_FAILED), said)
        }

    // --- dropping one subtask onto another ---------------------------------

    private val siblings =
        listOf(
            task(2, title = "Order the parts", parentLocalId = 1),
            task(3, title = "Assemble", parentLocalId = 1),
            task(4, title = "Unpack", parentLocalId = 3),
        )

    @Test
    fun `dropping a subtask on a sibling makes it wait for the sibling and offers an undo`() =
        runTest {
            val presenter = open(task(1), subtasks = siblings)
            val added = mutableListOf<DependencyAdded>()
            backgroundScope.launch { presenter.dependencyAdded.collect { added += it } }

            presenter.makeDependent(draggedLocalId = 3, targetLocalId = 2)
            runCurrent()

            assertEquals(listOf("addBlocker 3 2"), actions.calls)
            assertEquals(
                listOf(
                    DependencyAdded(
                        taskLocalId = 3,
                        relationLocalId = ADDED_RELATION_LOCAL_ID,
                        blockerTitle = "Order the parts",
                    ),
                ),
                added,
            )

            presenter.undoDependency(added.single())
            runCurrent()

            assertEquals("removeRelation 3 $ADDED_RELATION_LOCAL_ID", actions.calls.last())
        }

    @Test
    fun `the refusal is known while the finger is still over the target`() =
        runTest {
            val presenter =
                open(
                    task(1),
                    subtasks = siblings,
                    blockEdges = listOf(BlockEdge(blockerLocalId = 2, blockedLocalId = 3)),
                )
            val state = presenter.state.value

            assertEquals(DependencyDropRefusal.CYCLE, state.dependencyRefusal(draggedLocalId = 2, targetLocalId = 3))
            assertEquals(DependencyDropRefusal.EXISTS, state.dependencyRefusal(draggedLocalId = 3, targetLocalId = 2))
            assertEquals(DependencyDropRefusal.ANCESTOR, state.dependencyRefusal(draggedLocalId = 4, targetLocalId = 3))
            assertEquals(
                DependencyDropRefusal.DESCENDANT,
                state.dependencyRefusal(draggedLocalId = 3, targetLocalId = 4),
            )
            assertEquals(null, state.dependencyRefusal(draggedLocalId = 4, targetLocalId = 2))
        }

    @Test
    fun `a refused drop queues nothing`() =
        runTest {
            val presenter = open(task(1), subtasks = siblings)

            presenter.makeDependent(draggedLocalId = 4, targetLocalId = 3)
            runCurrent()

            assertEquals(emptyList(), actions.calls)
        }

    @Test
    fun `a drop the device turns down on write is reported like any other link`() =
        runTest {
            val presenter = open(task(1), subtasks = siblings)
            val said = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { said += it } }
            actions.refuseWith = WriteRefused.RelationCycle(blockerLocalId = 2, blockedLocalId = 3)

            presenter.makeDependent(draggedLocalId = 3, targetLocalId = 2)
            runCurrent()

            assertEquals(listOf(TaskListMessage.RELATION_CYCLE), said)
        }

    // --- nesting one subtask under another ----------------------------------

    @Test
    fun `dropping a subtask on a sibling's middle nests it there and offers an undo`() =
        runTest {
            val presenter = open(task(1), subtasks = siblings)
            val added = mutableListOf<NestAdded>()
            backgroundScope.launch { presenter.nestAdded.collect { added += it } }

            presenter.nestUnder(draggedLocalId = 3, targetLocalId = 2)
            runCurrent()

            assertEquals(listOf("move 3 SubtaskOf(parentTaskLocalId=2)"), actions.calls)
            assertEquals(
                listOf(NestAdded(taskLocalId = 3, previousParentLocalId = 1, newParentTitle = "Order the parts")),
                added,
            )

            presenter.undoNest(added.single())
            runCurrent()

            assertEquals("move 3 SubtaskOf(parentTaskLocalId=1)", actions.calls.last())
        }

    @Test
    fun `nesting refusal and no-op are known while the finger is still over the target`() =
        runTest {
            val presenter = open(task(1), subtasks = siblings)
            val state = presenter.state.value

            // 4 is already nested under 3: dropping it back onto 3 is a no-op, and
            // dropping 3 onto its own descendant 4 would close a cycle.
            assertEquals(NestDropRefusal.DESCENDANT, state.nestRefusal(draggedLocalId = 3, targetLocalId = 4))
            assertEquals(null, state.nestRefusal(draggedLocalId = 4, targetLocalId = 2))
            assertTrue(state.nestNoop(draggedLocalId = 4, targetLocalId = 3))
            assertFalse(state.nestNoop(draggedLocalId = 4, targetLocalId = 2))
        }

    @Test
    fun `a refused nest drop queues nothing`() =
        runTest {
            val presenter = open(task(1), subtasks = siblings)

            presenter.nestUnder(draggedLocalId = 3, targetLocalId = 4)
            runCurrent()

            assertEquals(emptyList(), actions.calls)
        }

    @Test
    fun `dropping a subtask back onto its own parent is a no-op`() =
        runTest {
            val presenter = open(task(1), subtasks = siblings)

            presenter.nestUnder(draggedLocalId = 2, targetLocalId = 1)
            runCurrent()

            assertEquals(emptyList(), actions.calls)
        }

    @Test
    fun `a nest the device turns down on write is reported like any other write`() =
        runTest {
            val presenter = open(task(1), subtasks = siblings)
            val said = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { said += it } }
            actions.refuseWith = WriteRefused.Invalid("a task in the inbox cannot have subtasks")

            presenter.nestUnder(draggedLocalId = 3, targetLocalId = 2)
            runCurrent()

            assertEquals(listOf(TaskListMessage.FAILED), said)
        }

    // --- lifting a subtask out to the top level -----------------------------

    @Test
    fun `dropping a subtask on the detach zone lifts it into its own section and offers an undo`() =
        runTest {
            val presenter =
                open(
                    task(1, contextLocalId = 6, projectLocalId = 7, sectionLocalId = 8),
                    subtasks =
                        listOf(
                            task(3, parentLocalId = 1, contextLocalId = 6, projectLocalId = 7, sectionLocalId = 8),
                            task(4, parentLocalId = 3, contextLocalId = 6, projectLocalId = 7, sectionLocalId = 8),
                        ),
                )
            val detached = mutableListOf<SubtaskDetached>()
            backgroundScope.launch { presenter.subtaskDetached.collect { detached += it } }

            presenter.detachSubtask(4)
            runCurrent()

            assertEquals(listOf("move 4 InSection(sectionLocalId=8)"), actions.calls)
            assertEquals(listOf(SubtaskDetached(taskLocalId = 4, previousParentLocalId = 3)), detached)

            presenter.undoDetach(detached.single())
            runCurrent()

            assertEquals("move 4 SubtaskOf(parentTaskLocalId=3)", actions.calls.last())
        }

    @Test
    fun `a subtask outside any section is lifted into its project, and one outside a project into its context`() =
        runTest {
            val presenter =
                open(
                    task(1, contextLocalId = 6, projectLocalId = 7),
                    subtasks =
                        listOf(
                            task(2, parentLocalId = 1, contextLocalId = 6, projectLocalId = 7),
                            task(3, parentLocalId = 1, contextLocalId = 6),
                        ),
                )

            presenter.detachSubtask(2)
            presenter.detachSubtask(3)
            runCurrent()

            assertEquals(
                listOf("move 2 InProject(projectLocalId=7)", "move 3 InContext(contextLocalId=6)"),
                actions.calls,
            )
        }

    @Test
    fun `a row the screen does not show as a subtask is never lifted`() =
        runTest {
            val presenter = open(task(1, contextLocalId = 6), subtasks = siblings)

            presenter.detachSubtask(1)
            presenter.detachSubtask(42)
            runCurrent()

            assertEquals(emptyList(), actions.calls)
        }

    @Test
    fun `a lift the device turns down is reported and offers nothing to undo`() =
        runTest {
            val presenter =
                open(task(1, contextLocalId = 6), subtasks = listOf(task(2, parentLocalId = 1, contextLocalId = 6)))
            val said = mutableListOf<TaskListMessage>()
            val detached = mutableListOf<SubtaskDetached>()
            backgroundScope.launch { presenter.messages.collect { said += it } }
            backgroundScope.launch { presenter.subtaskDetached.collect { detached += it } }
            actions.refuseWith = WriteRefused.Invalid("no")

            presenter.detachSubtask(2)
            runCurrent()

            assertEquals(listOf(TaskListMessage.FAILED), said)
            assertEquals(emptyList(), detached)
        }

    // --- the subtasks of finished work --------------------------------------

    @Test
    fun `every subtask of a finished task reads as finished, whatever its own status`() =
        runTest {
            val presenter = open(task(1, status = TaskStatus.COMPLETED), subtasks = siblings)
            val rows = presenter.state.value.openSubtasks + presenter.state.value.doneSubtasks

            assertEquals(listOf(2L, 3L, 4L), rows.map { it.task.localId }.sorted())
            assertTrue(rows.all { it.ancestorCompleted })
        }

    @Test
    fun `an open subtask under a finished one reads as finished, while its open neighbours do not`() =
        runTest {
            val presenter =
                open(
                    task(1),
                    subtasks =
                        listOf(
                            task(2, parentLocalId = 1),
                            task(3, parentLocalId = 1, status = TaskStatus.COMPLETED),
                            task(4, parentLocalId = 3),
                        ),
                )
            val rows = (presenter.state.value.openSubtasks + presenter.state.value.doneSubtasks)
            val finishedAbove = rows.filter { it.ancestorCompleted }.map { it.task.localId }

            assertEquals(listOf(4L), finishedAbove)
        }

    // --- recently applied labels --------------------------------------------

    @Test
    fun `labels added to the task are remembered as recent, labels taken off are not`() =
        runTest {
            val home = Label(localId = 10, name = "home", createdAt = 0, updatedAt = 0)
            val work = Label(localId = 11, name = "work", createdAt = 0, updatedAt = 0)
            val urgent = Label(localId = 12, name = "urgent", createdAt = 0, updatedAt = 0)
            val recent = RecordingRecentLabels()
            val presenter =
                TaskDetailPresenter(backgroundScope, content, actions, sync, relationSearch, recentLabels = recent)
            backgroundScope.launch { presenter.state.collect {} }
            content.value = detail(task(1, labels = listOf(home)), knownLabels = listOf(home, work, urgent))
            runCurrent()

            presenter.setLabels(listOf("work", "urgent"))
            runCurrent()

            assertEquals(listOf(11L, 12L), recent.remembered)
            assertEquals(listOf(12L, 11L), presenter.state.value.recentLabelOrder)
        }

    @Test
    fun `a typed label nobody has is made first and then put on the task`() =
        runTest {
            val home = Label(localId = 10, name = "home", createdAt = 0, updatedAt = 0)
            val recent = RecordingRecentLabels()
            val presenter =
                TaskDetailPresenter(backgroundScope, content, actions, sync, relationSearch, recentLabels = recent)
            backgroundScope.launch { presenter.state.collect {} }
            content.value = detail(task(1, labels = listOf(home)), knownLabels = listOf(home))
            runCurrent()

            presenter.createLabel("  errands ")
            runCurrent()

            assertEquals(listOf("createLabel errands", "edit 1"), actions.calls)
            assertEquals(listOf("home", "errands"), actions.edits.single().labels)
            assertEquals(listOf(CREATED_LABEL_LOCAL_ID), recent.remembered)
        }

    @Test
    fun `a typed name some label already has, in any case, applies that label instead of making a twin`() =
        runTest {
            val home = Label(localId = 10, name = "home", createdAt = 0, updatedAt = 0)
            val work = Label(localId = 11, name = "Work", createdAt = 0, updatedAt = 0)
            val presenter = open(task(1, labels = listOf(home)))
            content.value = detail(task(1, labels = listOf(home)), knownLabels = listOf(home, work))
            runCurrent()

            presenter.createLabel("work")
            runCurrent()

            assertEquals(listOf("edit 1"), actions.calls)
            assertEquals(listOf("home", "Work"), actions.edits.single().labels)
        }

    @Test
    fun `a label that could not be made is not put on the task`() =
        runTest {
            val presenter = open(task(1))
            actions.refuseWith = WriteRefused.RowMissing("label", 0)

            presenter.createLabel("errands")
            runCurrent()

            assertEquals(listOf("createLabel errands"), actions.calls)
            assertTrue(actions.edits.isEmpty())
        }

    // --- copying the task as JSON -------------------------------------------

    @Test
    fun `the task copies as JSON with its whole subtree, nested the way it is on screen`() =
        runTest {
            val presenter = open(task(1, title = "Trip", description = "Summer"), subtasks = siblings)

            val json = presenter.taskJson()

            assertEquals(
                """
                {
                  "title": "Trip",
                  "description": "Summer",
                  "labels": [],
                  "subtasks": [
                    {
                      "title": "Order the parts",
                      "description": "",
                      "labels": []
                    },
                    {
                      "title": "Assemble",
                      "description": "",
                      "labels": [],
                      "subtasks": [
                        {
                          "title": "Unpack",
                          "description": "",
                          "labels": []
                        }
                      ]
                    }
                  ],
                  "labelGlossary": []
                }
                """.trimIndent(),
                json,
            )
        }

    @Test
    fun `the JSON names each task's labels and describes every label once at the root`() =
        runTest {
            val urgent =
                Label(localId = 10, name = "urgent", description = "Must ship today", createdAt = 0, updatedAt = 0)
            val backend = Label(localId = 11, name = "Backend", createdAt = 0, updatedAt = 0)
            val presenter =
                open(
                    task(1, title = "Fix", labels = listOf(urgent)),
                    subtasks = listOf(task(2, title = "Repro", parentLocalId = 1, labels = listOf(backend, urgent))),
                )

            val json = presenter.taskJson()

            assertEquals(
                """
                {
                  "title": "Fix",
                  "description": "",
                  "labels": [
                    "urgent"
                  ],
                  "subtasks": [
                    {
                      "title": "Repro",
                      "description": "",
                      "labels": [
                        "Backend",
                        "urgent"
                      ]
                    }
                  ],
                  "labelGlossary": [
                    {
                      "name": "Backend",
                      "description": ""
                    },
                    {
                      "name": "urgent",
                      "description": "Must ship today"
                    }
                  ]
                }
                """.trimIndent(),
                json,
            )
        }

    /** The device's memory of recently applied labels, kept in a list. */
    private class RecordingRecentLabels : RecentLabels {
        val remembered = mutableListOf<Long>()
        private val order = MutableStateFlow<List<Long>>(emptyList())

        override fun observe() = order

        override suspend fun remember(labelLocalId: Long) {
            remembered += labelLocalId
            order.value = withRecentLabel(order.value, labelLocalId)
        }

        override suspend fun clear() {
            order.value = emptyList()
        }
    }

    /** Cutting a template out of a task, remembered rather than performed. */
    private class RecordingCapture : TemplateCapture {
        val captured = mutableListOf<Long>()
        var refuseWith: WriteRefused? = null

        override suspend fun captureFromTask(taskLocalId: Long) {
            refuseWith?.let { throw it }
            captured += taskLocalId
        }
    }

    private class RecordingTemplateUse : TemplateUse {
        val used = mutableListOf<Pair<Long, Long>>()
        var refuseWith: WriteRefused? = null

        override suspend fun instantiateUnder(
            templateLocalId: Long,
            parentLocalId: Long,
        ): Long {
            refuseWith?.let { throw it }
            used += templateLocalId to parentLocalId
            return 1L
        }
    }

    /** Builds a presenter, starts watching it, and points it at one task. */
    private fun kotlinx.coroutines.test.TestScope.open(
        task: Task,
        subtasks: List<Task> = emptyList(),
        blockers: List<BlockerRef> = emptyList(),
        relations: List<TaskRelationRef> = emptyList(),
        priorityLockedByTroiki: Boolean = false,
        blockEdges: List<BlockEdge> = emptyList(),
    ): TaskDetailPresenter {
        val presenter = TaskDetailPresenter(backgroundScope, content, actions, sync, relationSearch)
        backgroundScope.launch { presenter.state.collect {} }
        content.value =
            detail(
                task,
                subtasks = subtasks,
                blockers = blockers,
                relations = relations,
                priorityLockedByTroiki = priorityLockedByTroiki,
                blockEdges = blockEdges,
            )
        runCurrent()
        return presenter
    }
}

/** The relation id the recording actions hand back for a new blocker. */
private const val ADDED_RELATION_LOCAL_ID = 99L
private const val CREATED_LABEL_LOCAL_ID = 77L
