package ru.tinyops.turboist.nativeapp.projects

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import ru.tinyops.turboist.core.model.Label
import ru.tinyops.turboist.core.model.Project
import ru.tinyops.turboist.core.model.ProjectStatus
import ru.tinyops.turboist.core.model.ProjectType
import ru.tinyops.turboist.core.model.Task
import ru.tinyops.turboist.core.model.TaskStatus
import ru.tinyops.turboist.core.model.TroikiCategory
import ru.tinyops.turboist.core.model.view.BlockEdge
import ru.tinyops.turboist.core.model.view.DependencyDropRefusal
import ru.tinyops.turboist.core.model.view.NestDropRefusal
import ru.tinyops.turboist.core.model.view.dependencyDropRefusal
import ru.tinyops.turboist.core.model.view.isNestNoop
import ru.tinyops.turboist.core.model.view.nestDropRefusal
import ru.tinyops.turboist.core.sync.write.ProjectEdit
import ru.tinyops.turboist.core.sync.write.ProjectStatusAction
import ru.tinyops.turboist.core.sync.write.TaskDestination
import ru.tinyops.turboist.core.sync.write.TaskEdit
import ru.tinyops.turboist.nativeapp.sync.SyncScheduler
import ru.tinyops.turboist.nativeapp.tasks.DependencyAdded
import ru.tinyops.turboist.nativeapp.tasks.TaskListActions
import ru.tinyops.turboist.nativeapp.tasks.labelRemovalEdit
import java.time.LocalDate

/** Everything the project board renders. */
data class ProjectBoardUiState(
    val loading: Boolean = true,
    val project: Project? = null,
    val contextName: String? = null,
    /** The project's own column first, then the board's columns left to right. */
    val columns: List<BoardColumn> = emptyList(),
    /**
     * Whether the daily plan is part of this installation's product. With it off
     * the plan does not exist for this user, so the screen neither says the
     * project stands in one nor offers to put it there.
     */
    val dailyPlanEnabled: Boolean = false,
    val refreshing: Boolean = false,
    /** Every task on the board, flat — what the drag rules are read against. */
    val tasks: List<Task> = emptyList(),
    val blockEdges: List<BlockEdge> = emptyList(),
) {
    /** True once the project is known not to be here, as opposed to not being known yet. */
    val missing: Boolean get() = !loading && project == null

    /** True once the whole board is known to hold no work at all. */
    val isEmpty: Boolean get() = !loading && project != null && columns.all { it.isEmpty }

    /**
     * True while the project can take a place in the daily plan. Only open work
     * can: a finished project holding a slot would occupy a place nobody could
     * use, and the server refuses it for the same reason. A user who does not
     * keep a daily plan is not offered one either.
     */
    val canJoinDailyPlan: Boolean get() = dailyPlanEnabled && project?.status == ProjectStatus.OPEN

    private val parentOf: Map<Long, Long> by lazy {
        tasks.mapNotNull { task -> task.parentLocalId?.let { task.localId to it } }.toMap()
    }

    /**
     * Why dropping one task onto another's edge — "the dragged one waits for the
     * target" — would be refused, or `null` when it may go ahead. The same rules
     * as the subtask card, applied to the whole board.
     */
    fun dependencyRefusal(
        draggedLocalId: Long,
        targetLocalId: Long,
    ): DependencyDropRefusal? {
        val target = tasks.firstOrNull { it.localId == targetLocalId } ?: return null
        return dependencyDropRefusal(
            draggedLocalId = draggedLocalId,
            targetLocalId = targetLocalId,
            parentOf = parentOf,
            targetOpen = target.status == TaskStatus.OPEN,
            blockEdges = blockEdges,
        )
    }

    /** Why nesting the dragged task under the target would be refused, or `null`. */
    fun nestRefusal(
        draggedLocalId: Long,
        targetLocalId: Long,
    ): NestDropRefusal? {
        val target = tasks.firstOrNull { it.localId == targetLocalId } ?: return null
        return nestDropRefusal(
            draggedLocalId = draggedLocalId,
            targetLocalId = targetLocalId,
            parentOf = parentOf,
            targetOpen = target.status == TaskStatus.OPEN,
        )
    }

    /** Whether nesting the dragged task under the target would change nothing. */
    fun nestNoop(
        draggedLocalId: Long,
        targetLocalId: Long,
    ): Boolean = isNestNoop(draggedLocalId, targetLocalId, parentOf)

    /** Whether the task is a subtask, and so has a top level to be lifted to. */
    fun canDetach(taskLocalId: Long): Boolean = taskLocalId in parentOf
}

/**
 * The behaviour of the screen showing one project.
 *
 * A plain object driven by a scope rather than a view model, so all of it can be
 * exercised without Compose and without the platform.
 *
 * Everything here is optimistic and deliberately so: the write path applies each
 * change to the replica inside the same transaction that queues it for the
 * server, and the board is a standing query over that replica, so a column
 * added, renamed or moved is on screen before the device has spoken to anything.
 * Moving a column renumbers the whole board exactly as the server will, so the
 * board settles once rather than twice.
 */
class ProjectBoardPresenter(
    private val scope: CoroutineScope,
    content: Flow<ProjectBoardContent?>,
    dailyPlanEnabled: Flow<Boolean>,
    private val actions: ProjectActions,
    private val taskActions: TaskListActions,
    private val sync: SyncScheduler,
) {
    private val refreshing = MutableStateFlow(false)
    private val outgoing = MutableSharedFlow<ProjectMessage>(extraBufferCapacity = 1)
    private val dependencies = MutableSharedFlow<DependencyAdded>(extraBufferCapacity = 1)

    /** What the screen renders. */
    val state: StateFlow<ProjectBoardUiState> =
        combine(content, refreshing, dailyPlanEnabled) { board, isRefreshing, planEnabled ->
            ProjectBoardUiState(
                loading = false,
                project = board?.project,
                contextName = board?.contextName,
                columns = board?.let { boardColumns(it.sections, it.tasks) }.orEmpty(),
                dailyPlanEnabled = planEnabled,
                refreshing = isRefreshing,
                tasks = board?.tasks.orEmpty(),
                blockEdges = board?.blockEdges.orEmpty(),
            )
        }.stateIn(scope, SharingStarted.WhileSubscribed(STOP_TIMEOUT_MILLIS), ProjectBoardUiState())

    /** What the screen says back, once each. */
    val messages: SharedFlow<ProjectMessage> = outgoing.asSharedFlow()

    /** Fires when a dropped task was made to wait for another, so the screen can offer an undo. */
    val dependencyAdded: SharedFlow<DependencyAdded> = dependencies.asSharedFlow()

    /** Asks the sync engine to catch up; the board changes when it writes to the replica. */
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

    // --- the work on the board -----------------------------------------------

    /** Ticks a task off, or puts it back, depending on where it stands now. */
    fun toggleComplete(task: Task) {
        val completing = task.status != TaskStatus.COMPLETED
        queue(
            locked = if (completing) ProjectMessage.TodayLockedCompletion else ProjectMessage.TodayLocked,
            weekLocked = if (completing) ProjectMessage.WeekLockedCompletion else ProjectMessage.WeekLocked,
            projectLocked = if (completing) ProjectMessage.ProjectLockedCompletion else ProjectMessage.ProjectLocked,
        ) {
            if (completing) {
                taskActions.complete(task.localId)
            } else {
                taskActions.uncomplete(task.localId)
            }
        }
    }

    /** Parks a task out of the current week, taking the open work under it along. */
    fun park(task: Task) = queue { taskActions.park(task.localId) }

    /** Commits a task to the current week, taking the open work under it along. */
    fun planForWeek(task: Task) = queue { taskActions.planForWeek(task.localId) }

    /** Takes one tag off a task on the board, leaving its other tags on it. */
    fun removeLabel(
        task: Task,
        label: Label,
    ) {
        val edit = labelRemovalEdit(task, label)
        if (edit == TaskEdit()) return
        queue { taskActions.edit(task.localId, edit) }
    }

    /** Writes down a task in one column, or in the project itself when [sectionLocalId] is null. */
    fun addTask(
        sectionLocalId: Long?,
        title: String,
    ) {
        val named = title.trim()
        val projectLocalId = state.value.project?.localId ?: return
        if (named.isEmpty()) return
        queue { actions.addTask(destination(projectLocalId, sectionLocalId), named) }
    }

    /**
     * Moves a task to another column of this board, or out of every column.
     *
     * The open work under it follows, here as on the server: a subtask filed in
     * a different column from its parent would be work nobody could find.
     */
    fun moveTask(
        taskLocalId: Long,
        sectionLocalId: Long?,
    ) {
        val projectLocalId = state.value.project?.localId ?: return
        queue { actions.moveTask(taskLocalId, destination(projectLocalId, sectionLocalId)) }
    }

    // --- dropping one task onto another --------------------------------------

    /**
     * Makes the dropped task wait for the one it was dropped on. A drop the board
     * already showed as refused queues nothing.
     */
    fun makeDependent(
        draggedLocalId: Long,
        targetLocalId: Long,
    ) {
        val current = state.value
        if (draggedLocalId == targetLocalId) return
        if (current.dependencyRefusal(draggedLocalId, targetLocalId) != null) return
        val blockerTitle = current.tasks.firstOrNull { it.localId == targetLocalId }?.title ?: return
        queue {
            val relationLocalId = actions.addBlocker(draggedLocalId, targetLocalId)
            dependencies.emit(DependencyAdded(draggedLocalId, relationLocalId, blockerTitle))
        }
    }

    /** Takes back a wait added by a drop. */
    fun undoDependency(added: DependencyAdded) =
        queue { actions.removeRelation(added.taskLocalId, added.relationLocalId) }

    /**
     * Nests the dropped task under the one it was dropped on, in the target's
     * column. Refused, or a no-op, exactly as the board showed it.
     */
    fun nestUnder(
        draggedLocalId: Long,
        targetLocalId: Long,
    ) {
        val current = state.value
        if (draggedLocalId == targetLocalId) return
        if (current.nestNoop(draggedLocalId, targetLocalId)) return
        if (current.nestRefusal(draggedLocalId, targetLocalId) != null) return
        queue { actions.moveTask(draggedLocalId, TaskDestination.SubtaskOf(targetLocalId)) }
    }

    /** Lifts a dropped subtask out to the top level of the column it is already in. */
    fun detach(taskLocalId: Long) {
        val task = state.value.tasks.firstOrNull { it.localId == taskLocalId } ?: return
        if (task.parentLocalId == null) return
        moveTask(taskLocalId, task.sectionLocalId)
    }

    // --- the columns ---------------------------------------------------------

    fun createSection(title: String) {
        val named = title.trim()
        val projectLocalId = state.value.project?.localId ?: return
        if (named.isEmpty()) return
        queue { actions.createSection(projectLocalId, named) }
    }

    fun renameSection(
        sectionLocalId: Long,
        title: String,
    ) {
        val named = title.trim()
        if (named.isEmpty()) return
        queue { actions.renameSection(sectionLocalId, named) }
    }

    /**
     * Removes a column. The tasks filed in it stay in the project and become
     * unfiled, which is what the server does too — deleting a heading must not
     * delete the work under it.
     */
    fun deleteSection(sectionLocalId: Long) = queue { actions.deleteSection(sectionLocalId) }

    /** Moves a column one place towards the front of the board. */
    fun moveSectionEarlier(sectionLocalId: Long) = moveSection(sectionLocalId, -1)

    /** Moves a column one place towards the back of the board. */
    fun moveSectionLater(sectionLocalId: Long) = moveSection(sectionLocalId, +1)

    private fun moveSection(
        sectionLocalId: Long,
        by: Int,
    ) {
        val column = state.value.columns.firstOrNull { it.sectionLocalId == sectionLocalId } ?: return
        val position = column.position ?: return
        queue { actions.reorderSection(sectionLocalId, position + by) }
    }

    // --- the project itself --------------------------------------------------

    fun rename(title: String) {
        val named = title.trim()
        if (named.isEmpty()) return
        edit(ProjectEdit(title = named))
    }

    fun describe(description: String) = edit(ProjectEdit(description = description))

    fun setColor(color: String) = edit(ProjectEdit(color = color))

    fun setType(type: ProjectType) = edit(ProjectEdit(type = type))

    fun setPrivate(isPrivate: Boolean) = edit(ProjectEdit(isPrivate = isPrivate))

    /** Finishes, reopens, abandons, files away or brings back the project. */
    fun setStatus(action: ProjectStatusAction) {
        val projectLocalId = state.value.project?.localId ?: return
        queue { actions.setProjectStatus(projectLocalId, action) }
    }

    fun togglePin() {
        val project = state.value.project ?: return
        queue { if (project.isPinned) actions.unpinProject(project.localId) else actions.pinProject(project.localId) }
    }

    /** Puts the project into one of the daily slots, or takes it out of all of them. */
    fun setTroikiCategory(category: TroikiCategory?) {
        val projectLocalId = state.value.project?.localId ?: return
        queue { actions.setTroikiCategory(projectLocalId, category) }
    }

    /**
     * Removes the project, and with it its columns and everything filed under
     * them — the same cascade the server performs, because a hard delete is the
     * only kind this product has on either side.
     */
    fun delete() {
        val projectLocalId = state.value.project?.localId ?: return
        queue { actions.deleteProject(projectLocalId) }
    }

    /** Activates or extends an irreversible work lock on this project until 00:00 of [untilDate]. */
    fun lockWork(untilDate: LocalDate) {
        val projectLocalId = state.value.project?.localId ?: return
        queue { actions.lockProjectWork(projectLocalId, untilDate) }
    }

    private fun edit(change: ProjectEdit) {
        val projectLocalId = state.value.project?.localId ?: return
        queue { actions.editProject(projectLocalId, change) }
    }

    private fun destination(
        projectLocalId: Long,
        sectionLocalId: Long?,
    ): TaskDestination =
        if (sectionLocalId == null) {
            TaskDestination.InProject(projectLocalId)
        } else {
            TaskDestination.InSection(sectionLocalId)
        }

    private fun queue(
        locked: ProjectMessage = ProjectMessage.TodayLocked,
        weekLocked: ProjectMessage = ProjectMessage.WeekLocked,
        projectLocked: ProjectMessage = ProjectMessage.ProjectLocked,
        write: suspend () -> Unit,
    ) {
        scope.launch { outgoing.reporting(locked, weekLocked, projectLocked, write) }
    }

    private companion object {
        /** Matches the other screens' grace period, so all of them stop watching together. */
        const val STOP_TIMEOUT_MILLIS = 5_000L
    }
}
