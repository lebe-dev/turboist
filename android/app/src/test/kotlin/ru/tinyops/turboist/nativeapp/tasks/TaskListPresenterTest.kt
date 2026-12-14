package ru.tinyops.turboist.nativeapp.tasks

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import ru.tinyops.turboist.core.model.DayPart
import ru.tinyops.turboist.core.model.PlanState
import ru.tinyops.turboist.core.model.Task
import ru.tinyops.turboist.core.model.TaskStatus
import ru.tinyops.turboist.core.network.Clearable
import ru.tinyops.turboist.core.sync.write.TaskEdit
import ru.tinyops.turboist.core.sync.write.WriteRefused
import ru.tinyops.turboist.nativeapp.sync.SyncScheduler
import java.time.LocalDate
import java.time.ZoneId
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/**
 * What a list screen does when the user touches it.
 *
 * Every check here runs without Compose, without a database and without a
 * server, which is the point: a tick on a row is a write against the replica and
 * a sentence back if it was refused, and neither of those is a drawing concern.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class TaskListPresenterTest {
    private val sections = MutableStateFlow<List<TaskListSection>>(emptyList())
    private val actions = RecordingActions()
    private val sync = CountingScheduler()
    private val zone: ZoneId = ZoneId.of("Europe/Moscow")
    private val today: LocalDate = LocalDate.of(2026, 3, 12)

    /** Every write the list can make, remembered rather than performed. */
    private class RecordingActions : TaskListActions {
        val calls = mutableListOf<String>()
        var refuseWith: WriteRefused? = null
        var failWith: RuntimeException? = null

        private fun record(call: String) {
            calls += call
            refuseWith?.let { throw it }
            failWith?.let { throw it }
        }

        override suspend fun complete(
            taskLocalId: Long,
            completedAt: Long?,
        ) = record("complete $taskLocalId" + (completedAt?.let { " at $it" } ?: ""))

        override suspend fun uncomplete(taskLocalId: Long) = record("uncomplete $taskLocalId")

        override suspend fun park(taskLocalId: Long) = record("park $taskLocalId")

        override suspend fun planForWeek(taskLocalId: Long) = record("plan $taskLocalId")

        override suspend fun edit(
            taskLocalId: Long,
            edit: TaskEdit,
        ) = record("edit $taskLocalId $edit")

        override suspend fun duplicateTo(
            taskLocalId: Long,
            dueAt: Long,
            dueHasTime: Boolean,
        ) = record("duplicateTo $taskLocalId $dueAt $dueHasTime")
    }

    /** A sync engine that counts requests and can be held open mid-cycle. */
    private class CountingScheduler : SyncScheduler {
        var requests = 0
        var holdUntil: CompletableDeferred<Unit>? = null

        override suspend fun requestSyncNow() {
            requests++
            holdUntil?.await()
        }
    }

    @Test
    fun `the state carries the blocks it was given, and is no longer loading`() =
        runTest {
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)
            backgroundScope.launch { presenter.state.collect {} }
            sections.value = listOf(plainSection("all", listOf(task(1)), emptyMap()))
            runCurrent()

            assertFalse(presenter.state.value.loading)
            assertEquals(listOf(1L), presenter.state.value.sections.single().rows.map { it.task.localId })
            assertFalse(presenter.state.value.isEmpty)
        }

    @Test
    fun `a list known to hold nothing is empty, an unknown one is not`() =
        runTest {
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)
            assertFalse(presenter.state.value.isEmpty, "nothing has been read yet, so nothing is known to be empty")

            backgroundScope.launch { presenter.state.collect {} }
            sections.value = listOf(plainSection("all", emptyList(), emptyMap()))
            runCurrent()

            assertTrue(presenter.state.value.isEmpty)
        }

    @Test
    fun `a completion says when it happened when the screen asks for the day`() =
        runTest {
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)

            presenter.completeAt(task(1), 1_772_000_000_000L)
            runCurrent()

            assertContentEquals(listOf("complete 1 at 1772000000000"), actions.calls)
        }

    @Test
    fun `ticking an open task completes it, and ticking a finished one puts it back`() =
        runTest {
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)

            presenter.toggleComplete(task(1))
            presenter.toggleComplete(task(2, status = TaskStatus.COMPLETED))
            runCurrent()

            assertContentEquals(listOf("complete 1", "uncomplete 2"), actions.calls)
        }

    @Test
    fun `a task something still blocks says so instead of queueing a doomed write`() =
        runTest {
            actions.refuseWith = WriteRefused.TaskBlocked(listOf(9))
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)
            val heard = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { heard += it } }
            runCurrent()

            presenter.toggleComplete(task(1))
            runCurrent()

            assertContentEquals(listOf(TaskListMessage.BLOCKED), heard)
        }

    @Test
    fun `a completion the Today lock refuses is explained as finished work, not as scheduling`() =
        runTest {
            actions.refuseWith = WriteRefused.TodayLocked(untilMillis = 0L)
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)
            val heard = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { heard += it } }
            runCurrent()

            presenter.toggleComplete(task(1))
            runCurrent()

            assertContentEquals(listOf(TaskListMessage.TODAY_LOCKED_COMPLETE), heard)
        }

    @Test
    fun `reopening a task the Today lock refuses keeps the scheduling sentence`() =
        runTest {
            actions.refuseWith = WriteRefused.TodayLocked(untilMillis = 0L)
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)
            val heard = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { heard += it } }
            runCurrent()

            presenter.toggleComplete(task(1, status = TaskStatus.COMPLETED))
            runCurrent()

            assertContentEquals(listOf(TaskListMessage.TODAY_LOCKED), heard)
        }

    @Test
    fun `a spent planning budget is explained as the budget it was`() =
        runTest {
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)
            val heard = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { heard += it } }
            runCurrent()

            actions.refuseWith = WriteRefused.PlanLimitReached(PlanState.BACKLOG, limit = 30)
            presenter.park(task(1))
            runCurrent()

            actions.refuseWith = WriteRefused.PlanLimitReached(PlanState.WEEK, limit = 7)
            presenter.planForWeek(task(2))
            runCurrent()

            assertContentEquals(
                listOf(TaskListMessage.BACKLOG_LIMIT_REACHED, TaskListMessage.WEEK_LIMIT_REACHED),
                heard,
                "the week and the backlog are two budgets, and one sentence for both would mislead",
            )
        }

    @Test
    fun `any other refusal, and any failure, says only that the change did not happen`() =
        runTest {
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)
            val heard = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { heard += it } }
            runCurrent()

            actions.refuseWith = WriteRefused.Placement("a subtask cannot live in the inbox")
            presenter.park(task(1))
            runCurrent()

            actions.refuseWith = null
            actions.failWith = IllegalStateException("the database is gone")
            presenter.planForWeek(task(2))
            runCurrent()

            assertContentEquals(listOf(TaskListMessage.FAILED, TaskListMessage.FAILED), heard)
        }

    @Test
    fun `taking a tag off a task queues the rest of its labels and nothing else`() =
        runTest {
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)
            val money = label(1, "money")
            val health = label(2, "health")
            val work = label(3, "work")

            presenter.removeLabel(task(1, labels = listOf(money, health, work)), health)
            runCurrent()

            // The auto-label bookkeeping this removal needs is the sync layer's,
            // so the queued edit is the plain label set and nothing more.
            val expected = TaskEdit(labels = listOf("money", "work"))
            assertContentEquals(listOf("edit 1 $expected"), actions.calls)
        }

    @Test
    fun `a tag the task no longer carries queues no write`() =
        runTest {
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)

            presenter.removeLabel(task(1, labels = listOf(label(1, "money"))), label(2, "health"))
            runCurrent()

            assertTrue(actions.calls.isEmpty())
        }

    @Test
    fun `parking and planning go through the write path untouched`() =
        runTest {
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)

            presenter.park(task(1))
            presenter.planForWeek(task(2))
            runCurrent()

            assertContentEquals(listOf("park 1", "plan 2"), actions.calls)
        }

    @Test
    fun `moving a task to a day keeps the time it is due at, and a task already there is left alone`() =
        runTest {
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)
            val zone = ZoneId.of("Europe/Moscow")
            val today = LocalDate.of(2026, 3, 12)
            val dueToday = today.atTime(18, 30).atZone(zone).toInstant().toEpochMilli()
            val tomorrow = today.plusDays(1)

            presenter.moveToDay(task(1, dueAt = dueToday, dueHasTime = true), tomorrow, zone)
            presenter.moveToDay(task(2, dueAt = tomorrow.atStartOfDay(zone).toInstant().toEpochMilli()), tomorrow, zone)
            runCurrent()

            val tomorrowEvening = tomorrow.atTime(18, 30).atZone(zone).toInstant().toEpochMilli()
            val expected = TaskEdit(dueAt = Clearable.Set(tomorrowEvening))
            assertContentEquals(listOf("edit 1 $expected"), actions.calls)
        }

    @Test
    fun `duplicating to a day copies the task onto it, keeping the time of day`() =
        runTest {
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)
            val zone = ZoneId.of("Europe/Moscow")
            val today = LocalDate.of(2026, 3, 12)
            val dueToday = today.atTime(18, 30).atZone(zone).toInstant().toEpochMilli()
            val tomorrow = today.plusDays(1)

            presenter.duplicateToDay(task(1, dueAt = dueToday, dueHasTime = true), tomorrow, zone)
            presenter.duplicateToDay(task(2), tomorrow, zone)
            runCurrent()

            val evening = tomorrow.atTime(18, 30).atZone(zone).toInstant().toEpochMilli()
            val midnight = tomorrow.atStartOfDay(zone).toInstant().toEpochMilli()
            assertContentEquals(
                listOf("duplicateTo 1 $evening true", "duplicateTo 2 $midnight false"),
                actions.calls,
            )
        }

    @Test
    fun `dropping a task onto another phase moves it there, and onto its own phase does nothing`() =
        runTest {
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)

            presenter.moveToDayPart(task(1, dayPart = DayPart.MORNING), DayPart.EVENING, zone, today)
            presenter.moveToDayPart(task(2, dayPart = DayPart.AFTERNOON), DayPart.AFTERNOON, zone, today)
            runCurrent()

            assertContentEquals(listOf("edit 1 ${TaskEdit(dayPart = DayPart.EVENING)}"), actions.calls)
        }

    @Test
    fun `carrying a parent to another phase takes its open subtasks along, wherever they are listed`() =
        runTest {
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)
            backgroundScope.launch { presenter.state.collect {} }
            val parent = task(1, dayPart = DayPart.MORNING)
            val sameBlock = task(2, parentLocalId = 1, dayPart = DayPart.MORNING)
            val otherBlock = task(3, parentLocalId = 2, dayPart = DayPart.AFTERNOON)
            val alreadyThere = task(4, parentLocalId = 1, dayPart = DayPart.EVENING)
            val done = task(5, parentLocalId = 1, dayPart = DayPart.MORNING, status = TaskStatus.COMPLETED)
            val stranger = task(6, dayPart = DayPart.MORNING)
            sections.value =
                listOf(
                    phaseSection(DayPart.MORNING, parent, sameBlock, done, stranger),
                    phaseSection(DayPart.AFTERNOON, otherBlock),
                    phaseSection(DayPart.EVENING, alreadyThere),
                )
            runCurrent()

            presenter.moveToDayPart(parent, DayPart.EVENING, zone, today)
            runCurrent()

            val evening = TaskEdit(dayPart = DayPart.EVENING)
            assertEquals(setOf("edit 1 $evening", "edit 2 $evening", "edit 3 $evening"), actions.calls.toSet())
        }

    @Test
    fun `a refused phase move says the change did not happen`() =
        runTest {
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)
            val said = mutableListOf<TaskListMessage>()
            backgroundScope.launch { presenter.messages.collect { said += it } }
            runCurrent()
            actions.failWith = IllegalStateException("replica is gone")

            presenter.moveToDayPart(task(1, dayPart = DayPart.MORNING), DayPart.EVENING, zone, today)
            runCurrent()

            assertEquals(listOf(TaskListMessage.FAILED), said)
        }

    @Test
    fun `pulling the list down asks the engine to catch up, and the spinner lasts as long as it does`() =
        runTest {
            val cycle = CompletableDeferred<Unit>()
            sync.holdUntil = cycle
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)
            backgroundScope.launch { presenter.state.collect {} }
            sections.value = listOf(plainSection("all", emptyList(), emptyMap()))
            runCurrent()

            presenter.refresh()
            runCurrent()
            assertEquals(1, sync.requests)
            assertTrue(presenter.state.value.refreshing, "the gesture is still being answered")

            cycle.complete(Unit)
            runCurrent()
            assertFalse(presenter.state.value.refreshing)
        }

    @Test
    fun `picking tasks starts with the one that was long-pressed and ends when the last is dropped`() =
        runTest {
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)
            backgroundScope.launch { presenter.state.collect {} }
            sections.value = listOf(plainSection("all", listOf(task(1), task(2)), emptyMap()))
            runCurrent()

            presenter.startSelection(1)
            runCurrent()
            assertTrue(presenter.state.value.selectionMode)
            assertEquals(setOf(1L), presenter.state.value.selected)

            presenter.toggleSelection(2)
            runCurrent()
            assertEquals(setOf(1L, 2L), presenter.state.value.selected)

            presenter.toggleSelection(1)
            presenter.toggleSelection(2)
            runCurrent()
            assertFalse(presenter.state.value.selectionMode, "an empty selection leaves the mode behind")
            assertEquals(emptySet(), presenter.state.value.selected)
        }

    @Test
    fun `leaving selection mode picks nothing`() =
        runTest {
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)
            backgroundScope.launch { presenter.state.collect {} }
            sections.value = emptyList()
            presenter.startSelection(1)
            runCurrent()

            presenter.clearSelection()
            runCurrent()

            assertFalse(presenter.state.value.selectionMode)
            assertEquals(emptySet(), presenter.state.value.selected)
        }

    @Test
    fun `selection can start with nothing picked and fills as rows are tapped`() =
        runTest {
            val sections = MutableStateFlow(emptyList<TaskListSection>())
            val presenter = TaskListPresenter(backgroundScope, sections, actions, sync)
            backgroundScope.launch { presenter.state.collect {} }
            sections.value = listOf(plainSection("all", listOf(task(1), task(2)), emptyMap()))
            runCurrent()

            presenter.beginSelection()
            runCurrent()
            assertTrue(presenter.state.value.selectionMode)
            assertEquals(emptySet(), presenter.state.value.selected)

            presenter.toggleSelection(2)
            runCurrent()
            assertEquals(setOf(2L), presenter.state.value.selected)
        }

    private fun phaseSection(
        part: DayPart,
        vararg tasks: Task,
    ) = TaskListSection(
        key = "phase-" + part.name,
        heading = SectionHeading.Phase(part, active = false),
        rows = taskListRows(tasks.toList(), emptyMap()),
    )
}
