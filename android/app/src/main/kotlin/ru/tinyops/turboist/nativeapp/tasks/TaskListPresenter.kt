package ru.tinyops.turboist.nativeapp.tasks

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import ru.tinyops.turboist.core.model.DayPart
import ru.tinyops.turboist.core.model.Label
import ru.tinyops.turboist.core.model.PlanState
import ru.tinyops.turboist.core.model.Priority
import ru.tinyops.turboist.core.model.Task
import ru.tinyops.turboist.core.model.TaskStatus
import ru.tinyops.turboist.core.model.diagnostics.Faults
import ru.tinyops.turboist.core.model.view.WeekPlanStats
import ru.tinyops.turboist.core.sync.write.TaskDestination
import ru.tinyops.turboist.core.sync.write.TaskEdit
import ru.tinyops.turboist.core.sync.write.WriteRefused
import ru.tinyops.turboist.nativeapp.quickadd.pickRecent
import ru.tinyops.turboist.nativeapp.sync.SyncScheduler
import java.time.LocalDate
import java.time.ZoneId

/** Everything a task list screen renders. */
data class TaskListUiState(
    val loading: Boolean = true,
    val sections: List<TaskListSection> = emptyList(),
    val announcement: String? = null,
    /**
     * What the week being planned is made of, on the planning screen only, and
     * `null` everywhere else.
     */
    val planStats: PlanStatsHeader? = null,
    val refreshing: Boolean = false,
    val selectionMode: Boolean = false,
    val selected: Set<Long> = emptySet(),
    /**
     * When the calendar entries on screen were read, and `null` while they are
     * current. Non-null is the whole of what a screen says about a calendar the
     * app could not reach: the tasks are unaffected, so there is nothing to warn
     * about — only the age of the appointments beside them to be honest about.
     */
    val calendarAsOf: Long? = null,
) {
    /**
     * True once the list is known to hold nothing, as opposed to not being known
     * yet. A day with no tasks but an appointment on it is not empty: there is
     * something on screen, and saying "nothing to do" above it would be wrong.
     */
    val isEmpty: Boolean
        get() = !loading && sections.all { it.rows.isEmpty() && it.events.isEmpty() }
}

/**
 * The summary the planning screen leads with.
 *
 * [showTroiki] travels with the counters because the daily plan is optional:
 * a workspace that keeps none has nothing to be "taken from", and saying
 * "0 of 12" would read as a shortfall.
 */
data class PlanStatsHeader(
    val stats: WeekPlanStats,
    val showTroiki: Boolean,
)

/**
 * Something a list has to say back to the user after an action.
 *
 * Carried as a value rather than as words so the presenter stays free of
 * resources and of a language; the screen turns it into a sentence.
 */
enum class TaskListMessage {
    /** The task cannot be completed while something still stands in its way. */
    BLOCKED,

    /** The Today focus lock keeps the task out of the day: another day, or one of today's projects. */
    TODAY_LOCKED,

    /**
     * The Today focus lock keeps the task out of the finished work: only the work
     * of the projects already on Today may be ticked off.
     */
    TODAY_LOCKED_COMPLETE,

    /** The weekly focus lock keeps the task out of the current week or week plan. */
    WEEK_LOCKED,

    /** The weekly focus lock keeps the task from being completed. */
    WEEK_LOCKED_COMPLETE,

    /** A project work lock keeps the task from being scheduled or week-planned. */
    PROJECT_LOCKED,

    /** A project work lock keeps the task from being completed. */
    PROJECT_LOCKED_COMPLETE,

    /** The two tasks are already linked that way, so there is nothing to add. */
    RELATION_EXISTS,

    /** The link would leave the tasks waiting on each other, and none could ever be finished. */
    RELATION_CYCLE,

    /** The task was made into a reusable template, which happened out of sight. */
    TEMPLATE_CREATED,

    /** The template was not made, and the user is not expected to know why. */
    TEMPLATE_FAILED,

    /** The template's tasks were not added under the task, and the user is not expected to know why. */
    TEMPLATE_ADD_FAILED,

    /** The task was not split — most often because there is already work under it. */
    DECOMPOSE_FAILED,

    /** The week already holds as many top-level tasks as the installation allows. */
    WEEK_LIMIT_REACHED,

    /** The backlog already holds as many top-level tasks as the installation allows. */
    BACKLOG_LIMIT_REACHED,

    /** The change did not happen, and the user is not expected to know why. */
    FAILED,
}

/**
 * The sentence a spent planning budget gets, whichever screen asked for the plan.
 *
 * The week and the backlog are two different budgets, and "the week is full" is
 * not what a person who tried to park something needs to read.
 */
internal fun WriteRefused.PlanLimitReached.planMessage(): TaskListMessage =
    when (planState) {
        PlanState.WEEK -> TaskListMessage.WEEK_LIMIT_REACHED
        else -> TaskListMessage.BACKLOG_LIMIT_REACHED
    }

/**
 * What a change to a whole selection did, in the words a screen needs to report it.
 *
 * The count travels with the action because a selection action is the one place
 * a list has something to say when nothing went wrong: the tasks it changed have
 * usually left the screen, so without the sentence there is no evidence the
 * gesture landed at all.
 */
data class BulkOutcome(
    val action: BulkAction,
    val changed: Int,
    val leftBlocked: Int = 0,
    val leftLocked: Int = 0,
    val leftCapped: Int = 0,
)

/**
 * Where a selection can be sent.
 *
 * [recent] leads the picker with the projects this device files work into, and
 * those are lifted out of [others] so nothing is offered twice. Both are empty
 * on a list wired without destinations, which is what a screen that offers no
 * selection actions gets.
 */
data class BulkDestinations(
    val recent: List<MoveProject> = emptyList(),
    val others: List<MoveProject> = emptyList(),
) {
    /** True while there is nowhere at all to send a selection. */
    val isEmpty: Boolean get() = recent.isEmpty() && others.isEmpty()
}

/**
 * The writes a task list can make.
 *
 * A narrow port onto the write path, so a list screen depends on the few things
 * it actually does rather than on the whole catalogue of task mutations — and so
 * a test of a screen needs no database.
 */
interface TaskListActions {
    suspend fun complete(
        taskLocalId: Long,
        completedAt: Long? = null,
    )

    suspend fun uncomplete(taskLocalId: Long)

    /** Parks a task out of the current week. */
    suspend fun park(taskLocalId: Long)

    /** Commits a task to the current week. */
    suspend fun planForWeek(taskLocalId: Long)

    /**
     * Copies a task and gives the copy its own due date; the source keeps its
     * own. Only a list that offers the swipe action calls it.
     */
    suspend fun duplicateTo(
        taskLocalId: Long,
        dueAt: Long,
        dueHasTime: Boolean,
    ) = Unit

    /** Applies a field edit. The edit carries only the fields that changed. */
    suspend fun edit(
        taskLocalId: Long,
        edit: TaskEdit,
    )
}

/**
 * The behaviour every task list screen shares.
 *
 * Written as a plain object driven by a scope rather than as a view model, so
 * the four screens differ only in the query behind them, and so the whole of it
 * can be exercised without Compose and without the platform.
 *
 * Every action here is optimistic, and deliberately so: the write path applies
 * the change to the replica inside the same transaction that queues it for the
 * server, and the list is a standing query over that replica, so a ticked task
 * leaves every list it was on before the device has spoken to anything. The one
 * thing that is not optimistic is a refusal — a task something still blocks
 * cannot be completed, and saying so immediately is the whole reason the rule is
 * repeated on the device at all.
 */
class TaskListPresenter(
    private val scope: CoroutineScope,
    sections: Flow<List<TaskListSection>>,
    private val actions: TaskListActions,
    private val sync: SyncScheduler,
    announcement: Flow<String?> = flowOf(null),
    calendarAsOf: Flow<Long?> = flowOf(null),
    private val bulk: BulkTaskActions? = null,
    moveOptions: Flow<List<MoveProject>> = flowOf(emptyList()),
    recentProjects: Flow<List<Long>> = flowOf(emptyList()),
    planStats: Flow<PlanStatsHeader?> = flowOf(null),
) {
    private val refreshing = MutableStateFlow(false)
    private val selection = MutableStateFlow(Selection())
    private val outgoing = MutableSharedFlow<TaskListMessage>(extraBufferCapacity = 4)
    private val bulkOutgoing = MutableSharedFlow<BulkOutcome>(extraBufferCapacity = 4)

    /** What the screen renders. */
    val state: StateFlow<TaskListUiState> =
        combine(
            sections,
            combine(announcement, planStats, ::Pair),
            refreshing,
            selection,
            calendarAsOf,
        ) { blocks, (banner, stats), isRefreshing, picked, asOf ->
            TaskListUiState(
                loading = false,
                sections = blocks,
                announcement = banner,
                planStats = stats,
                refreshing = isRefreshing,
                selectionMode = picked.active,
                selected = picked.ids,
                calendarAsOf = asOf,
            )
        }.stateIn(scope, SharingStarted.WhileSubscribed(STOP_TIMEOUT_MILLIS), TaskListUiState())

    /** What the screen says back, once each. */
    val messages: SharedFlow<TaskListMessage> = outgoing.asSharedFlow()

    /** What each selection action did, once each. */
    val bulkOutcomes: SharedFlow<BulkOutcome> = bulkOutgoing.asSharedFlow()

    /** True while this list has the selection actions wired in at all. */
    val offersBulkActions: Boolean = bulk != null

    /**
     * Where a selection can be sent, with the projects this device uses first.
     *
     * Built here rather than in the screen because the recent row is a
     * subtraction from the full list — a project offered at the top is taken out
     * of the body — and the two halves have to be worked out together or a
     * project appears twice.
     */
    val destinations: StateFlow<BulkDestinations> =
        combine(moveOptions, recentProjects) { projects, order ->
            val leading = pickRecent(order, projects, MoveProject::projectLocalId)
            val lifted = leading.mapTo(HashSet()) { it.projectLocalId }
            BulkDestinations(leading, projects.filterNot { it.projectLocalId in lifted })
        }.stateIn(scope, SharingStarted.WhileSubscribed(STOP_TIMEOUT_MILLIS), BulkDestinations())

    /**
     * Asks the sync engine to catch up.
     *
     * The list is not refetched — it cannot be, it is a query — so what the
     * gesture asks for is a catch-up, and the rows change because the catch-up
     * wrote to the replica underneath them. The spinner is up for as long as the
     * catch-up lasts: it is the only thing on screen that says the gesture was
     * received, and hiding it before the answer arrives would say the opposite.
     */
    fun refresh() {
        scope.launch {
            refreshing.value = true
            try {
                sync.requestSyncNow()
            } finally {
                refreshing.value = false
            }
        }
    }

    /** Ticks a task off, or puts it back, depending on where it stands now. */
    fun toggleComplete(task: Task) {
        val completing = task.status != TaskStatus.COMPLETED
        scope.launch {
            report(
                todayLocked = if (completing) TaskListMessage.TODAY_LOCKED_COMPLETE else TaskListMessage.TODAY_LOCKED,
                weekLocked = if (completing) TaskListMessage.WEEK_LOCKED_COMPLETE else TaskListMessage.WEEK_LOCKED,
                projectLocked =
                    if (completing) TaskListMessage.PROJECT_LOCKED_COMPLETE else TaskListMessage.PROJECT_LOCKED,
            ) {
                if (completing) actions.complete(task.localId) else actions.uncomplete(task.localId)
            }
        }
    }

    /**
     * Ticks a task off and records the moment it was actually finished, which is
     * the day the user picked for late work rather than the moment it was ticked.
     */
    fun completeAt(
        task: Task,
        completedAt: Long,
    ) {
        scope.launch {
            report(
                todayLocked = TaskListMessage.TODAY_LOCKED_COMPLETE,
                weekLocked = TaskListMessage.WEEK_LOCKED_COMPLETE,
                projectLocked = TaskListMessage.PROJECT_LOCKED_COMPLETE,
            ) {
                actions.complete(task.localId, completedAt)
            }
        }
    }

    /** Parks a task out of the current week, taking the open work under it along. */
    fun park(task: Task) {
        scope.launch { report { actions.park(task.localId) } }
    }

    /** Commits a task to the current week, taking the open work under it along. */
    fun planForWeek(task: Task) {
        scope.launch { report { actions.planForWeek(task.localId) } }
    }

    /**
     * Puts a task on [day], keeping the time of day it is due at, if any — the
     * one-tap "tomorrow" a swiped row offers.
     */
    fun moveToDay(
        task: Task,
        day: LocalDate,
        zone: ZoneId,
    ) {
        val edit = dueDateEdit(task, day, zone)
        if (edit == TaskEdit()) return
        scope.launch { report { actions.edit(task.localId, edit) } }
    }

    /**
     * Copies a task onto the given day, keeping its time of day. The source stays
     * where it is, so an undated task gets a dated copy.
     */
    fun duplicateToDay(
        task: Task,
        day: LocalDate,
        zone: ZoneId,
    ) {
        val at = task.copyDueAt(day, zone)
        scope.launch { report { actions.duplicateTo(task.localId, at, task.dueHasTime) } }
    }

    /**
     * Moves a task to another phase of the day — what a row carried onto another phase's block asks for.
     * The task's open subtasks go with it, so a piece of work is never split across phases.
     *
     * Late work is put on today as it is moved: a phase is a decision about the
     * day the user is working on, and leaving the task on the day it missed would
     * keep it in the overdue block they just carried it out of.
     */
    fun moveToDayPart(
        task: Task,
        part: DayPart,
        zone: ZoneId,
        today: LocalDate,
    ) {
        val edit = dayPartEdit(task, part, zone, today)
        val followers = subtasksToRepart(state.value.sections, task, part)
        if (edit == TaskEdit() && followers.isEmpty()) return
        scope.launch {
            report {
                if (edit != TaskEdit()) actions.edit(task.localId, edit)
                for (sub in followers) actions.edit(sub.localId, dayPartEdit(sub, part))
            }
        }
    }

    /**
     * Takes one tag off a task.
     *
     * The edit carries the labels that stay, which is how the field is written;
     * recording an automatic label as deliberately removed is the sync layer's
     * job, so an offline removal is retried exactly like any other write.
     */
    fun removeLabel(
        task: Task,
        label: Label,
    ) {
        val edit = labelRemovalEdit(task, label)
        if (edit == TaskEdit()) return
        scope.launch { report { actions.edit(task.localId, edit) } }
    }

    /** Starts picking tasks, with the one that was long-pressed already picked. */
    fun startSelection(taskLocalId: Long) {
        selection.value = Selection(active = true, ids = setOf(taskLocalId))
    }

    /** Enters selection mode with nothing picked yet — the top bar's "select" button. */
    fun beginSelection() {
        selection.value = Selection(active = true)
    }

    /**
     * Adds or removes a task from the picked set. Un-picking the last one leaves
     * selection mode, so the bar cannot linger over an empty selection.
     */
    fun toggleSelection(taskLocalId: Long) {
        val current = selection.value
        val next = if (taskLocalId in current.ids) current.ids - taskLocalId else current.ids + taskLocalId
        selection.value = if (next.isEmpty()) Selection() else Selection(active = true, ids = next)
    }

    /** Leaves selection mode, picking nothing. */
    fun clearSelection() {
        selection.value = Selection()
    }

    /**
     * Picks, or un-picks, every task of one block at once.
     *
     * The block hands over the tasks it is drawing rather than being named, so
     * the gesture picks exactly what is on screen under that heading — including
     * nothing at all, on a block that has been emptied since it was drawn.
     *
     * Tapping it again with the whole block already picked un-picks it, which is
     * the only way to undo the gesture without losing the rest of the selection.
     */
    fun toggleSelectAll(taskLocalIds: Collection<Long>) {
        if (taskLocalIds.isEmpty()) return
        val current = selection.value
        val next =
            if (taskLocalIds.all { it in current.ids }) {
                current.ids - taskLocalIds.toSet()
            } else {
                current.ids + taskLocalIds
            }
        selection.value = if (next.isEmpty()) Selection() else Selection(active = true, ids = next)
    }

    /** Ticks off the selection, leaving out whatever is still waiting on something. */
    fun completeSelected() = runOnSelection(BulkAction.COMPLETED) { bulk, ids -> bulk.complete(ids) }

    /** Sends the selection somewhere else. */
    fun moveSelected(destination: TaskDestination) =
        runOnSelection(BulkAction.MOVED) { bulk, ids -> bulk.move(ids, destination) }

    /**
     * Gives the selection one priority, leaving out the tasks whose project
     * already decides theirs.
     */
    fun prioritiseSelected(priority: Priority) =
        runOnSelection(BulkAction.PRIORITISED) { bulk, ids -> bulk.prioritise(ids, priority) }

    /**
     * Commits the selection to the week, or parks it out of the week.
     *
     * Reported as two different outcomes, because "parked 6 tasks" and "planned
     * 6 tasks" are opposite decisions and one sentence for both would leave the
     * user unsure which they had just made.
     */
    fun planSelected(state: PlanState) {
        val action = if (state == PlanState.BACKLOG) BulkAction.PARKED else BulkAction.PLANNED
        runOnSelection(action) { bulk, ids -> bulk.plan(ids, state) }
    }

    /** Deletes the selection, and with it whatever hangs under it. */
    fun deleteSelected() = runOnSelection(BulkAction.DELETED) { bulk, ids -> bulk.delete(ids) }

    /** Gathers the selection under a task created for the purpose. */
    fun groupSelected(
        title: String,
        destination: TaskDestination,
    ) = runOnSelection(BulkAction.GROUPED) { bulk, ids -> bulk.group(title, ids, destination) }

    /**
     * Runs one selection action and clears the selection behind it.
     *
     * The ids are taken before the write and the mode is left as soon as it
     * returns: the tasks that were picked have usually left the list by then, and
     * a bar still counting them would be counting rows that are no longer there.
     *
     * The order the ids are taken in is the order they were picked, which is the
     * order they reach the server. Nothing depends on it, but a stable one makes
     * a queued request the same every time it is looked at.
     */
    private fun runOnSelection(
        action: BulkAction,
        write: suspend (BulkTaskActions, List<Long>) -> BulkChange,
    ) {
        val port = bulk ?: return
        val ids = selection.value.ids.toList()
        if (ids.isEmpty()) return
        scope.launch {
            report {
                val change = write(port, ids)
                clearSelection()
                bulkOutgoing.emit(
                    BulkOutcome(action, change.changed, change.leftBlocked, change.leftLocked, change.leftCapped),
                )
            }
        }
    }

    /**
     * Runs a write and turns whatever it refuses with into something the user can
     * read. A refusal is expected traffic — the device repeats the server's rules
     * precisely so the user meets them here — so it is reported, not thrown.
     *
     * Only the blocked-task and the Today-lock refusals are told apart, because
     * they are the ones a list can provoke that the user can act on: something
     * else has to be finished first, or the task belongs to another day. A
     * completion says its own sentence for the lock, since "not today's work" and
     * "not today's project" refuse two different gestures. Every other refusal,
     * and every unexpected failure, says the same thing to the user — the change
     * did not happen — and inventing a different sentence for each would be noise
     * rather than help.
     */
    private suspend fun report(
        todayLocked: TaskListMessage = TaskListMessage.TODAY_LOCKED,
        weekLocked: TaskListMessage = TaskListMessage.WEEK_LOCKED,
        projectLocked: TaskListMessage = TaskListMessage.PROJECT_LOCKED,
        write: suspend () -> Unit,
    ) {
        try {
            write()
        } catch (refusal: WriteRefused) {
            outgoing.emit(
                when (refusal) {
                    is WriteRefused.TaskBlocked -> TaskListMessage.BLOCKED
                    is WriteRefused.TodayLocked -> todayLocked
                    is WriteRefused.WeekLocked -> weekLocked
                    is WriteRefused.ProjectLocked -> projectLocked
                    is WriteRefused.PlanLimitReached -> refusal.planMessage()
                    else -> TaskListMessage.FAILED
                },
            )
        } catch (failure: RuntimeException) {
            Faults.report("tasks", "A change to a task list failed", failure)
            outgoing.emit(TaskListMessage.FAILED)
        }
    }

    private data class Selection(
        val active: Boolean = false,
        val ids: Set<Long> = emptySet(),
    )

    private companion object {
        /**
         * How long the queries behind a list stay open after the screen stops
         * being watched. Long enough to survive a rotation, short enough that a
         * screen left behind stops observing the replica.
         */
        const val STOP_TIMEOUT_MILLIS = 5_000L
    }
}
