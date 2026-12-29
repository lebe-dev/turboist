package ru.tinyops.turboist.nativeapp.tasks

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.mapLatest
import kotlinx.coroutines.flow.onStart
import kotlinx.coroutines.flow.shareIn
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import ru.tinyops.turboist.core.model.DayPart
import ru.tinyops.turboist.core.model.Label
import ru.tinyops.turboist.core.model.PlanState
import ru.tinyops.turboist.core.model.Priority
import ru.tinyops.turboist.core.model.Task
import ru.tinyops.turboist.core.model.TaskStatus
import ru.tinyops.turboist.core.model.TaskTemplate
import ru.tinyops.turboist.core.model.asTaskTitle
import ru.tinyops.turboist.core.model.diagnostics.Faults
import ru.tinyops.turboist.core.model.labelsuggest.LabelSuggestionRecipe
import ru.tinyops.turboist.core.model.view.BlockEdge
import ru.tinyops.turboist.core.model.view.DependencyDropRefusal
import ru.tinyops.turboist.core.model.view.NestDropRefusal
import ru.tinyops.turboist.core.model.view.TaskNode
import ru.tinyops.turboist.core.model.view.TaskRelationGroup
import ru.tinyops.turboist.core.model.view.buildTaskTree
import ru.tinyops.turboist.core.model.view.dependencyDropRefusal
import ru.tinyops.turboist.core.model.view.isNestNoop
import ru.tinyops.turboist.core.model.view.nestDropRefusal
import ru.tinyops.turboist.core.model.view.splitForSubtaskDisplay
import ru.tinyops.turboist.core.model.withoutTitleTail
import ru.tinyops.turboist.core.sync.write.TaskDestination
import ru.tinyops.turboist.core.sync.write.TaskEdit
import ru.tinyops.turboist.core.sync.write.WriteRefused
import ru.tinyops.turboist.nativeapp.labels.RecentLabels
import ru.tinyops.turboist.nativeapp.labelsuggest.LabelSuggestions
import ru.tinyops.turboist.nativeapp.labelsuggest.SuggestionRequest
import ru.tinyops.turboist.nativeapp.labelsuggest.SuggestionSurface
import ru.tinyops.turboist.nativeapp.sync.SyncScheduler
import ru.tinyops.turboist.nativeapp.templates.TemplateCapture
import ru.tinyops.turboist.nativeapp.templates.TemplateUse
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId

/**
 * Where the task detail screen goes once the task it was showing is deleted.
 *
 * A subtask belongs under its parent task, and a top-level project task belongs
 * in its project. Anything else leaves by going back where the user came from.
 */
sealed interface TaskDeletionDestination {
    /** Return to the parent task. */
    data class ParentTask(val taskLocalId: Long) : TaskDeletionDestination

    /** Return to the project. */
    data class Project(val projectLocalId: Long) : TaskDeletionDestination

    /** Return to the previous screen. */
    data object Back : TaskDeletionDestination
}

/** Everything the task detail screen renders. */
data class TaskDetailUiState(
    val loading: Boolean = true,
    val task: Task? = null,
    val placement: TaskPlacement = TaskPlacement(),
    val blockers: List<BlockerRef> = emptyList(),
    val relations: List<TaskRelationRef> = emptyList(),
    val relationCandidates: List<TaskRelationCandidate> = emptyList(),
    val openSubtasks: List<TaskListRow> = emptyList(),
    val doneSubtasks: List<TaskListRow> = emptyList(),
    val knownLabels: List<Label> = emptyList(),
    val priorityLocked: Boolean = false,
    val projectWorkLockedUntil: Long? = null,
    val refreshing: Boolean = false,
    val blockEdges: List<BlockEdge> = emptyList(),
    /** The labels this device applied lately, most recent first — what the label picker leads with. */
    val recentLabelOrder: List<Long> = emptyList(),
    /** The labels the on-device model ranks highest for this task, best first; none of them already on it. */
    val suggestedLabels: List<Label> = emptyList(),
    /** The templates this task can be given as a subtree. */
    val templates: List<TaskTemplate> = emptyList(),
) {
    /** True once the task is known not to be here, as opposed to not being known yet. */
    val missing: Boolean get() = !loading && task == null

    /** True while something still open stands in the way of finishing this task. */
    val blocked: Boolean get() = blockers.isNotEmpty() && task?.status != TaskStatus.COMPLETED

    /** The links under each of the three headings, in the order they were made. */
    fun relationsIn(group: TaskRelationGroup): List<TaskRelationRef> = relations.filter { it.group == group }

    /**
     * Why dropping one subtask onto another — "the dragged one waits for the
     * target" — would be refused, or `null` when it may go ahead. Answered from
     * the replica alone, so the screen can say it while the finger is still down.
     */
    fun dependencyRefusal(
        draggedLocalId: Long,
        targetLocalId: Long,
    ): DependencyDropRefusal? {
        val subtasks = (openSubtasks + doneSubtasks).map { it.task }
        val target = subtasks.firstOrNull { it.localId == targetLocalId } ?: return null
        val parentOf = subtasks.mapNotNull { t -> t.parentLocalId?.let { t.localId to it } }.toMap()
        return dependencyDropRefusal(
            draggedLocalId = draggedLocalId,
            targetLocalId = targetLocalId,
            parentOf = parentOf,
            targetOpen = target.status == TaskStatus.OPEN,
            blockEdges = blockEdges,
        )
    }

    /**
     * Why dropping one subtask onto another's middle band — "the dragged one
     * becomes the target's subtask" — would be refused, or `null` when it may go
     * ahead (see [nestNoop] for the no-op case, checked separately).
     */
    fun nestRefusal(
        draggedLocalId: Long,
        targetLocalId: Long,
    ): NestDropRefusal? {
        val subtasks = (openSubtasks + doneSubtasks).map { it.task }
        val target = subtasks.firstOrNull { it.localId == targetLocalId } ?: return null
        val parentOf = subtasks.mapNotNull { t -> t.parentLocalId?.let { t.localId to it } }.toMap()
        return nestDropRefusal(
            draggedLocalId = draggedLocalId,
            targetLocalId = targetLocalId,
            parentOf = parentOf,
            targetOpen = target.status == TaskStatus.OPEN,
        )
    }

    /** Whether nesting draggedLocalId under targetLocalId would change nothing. */
    fun nestNoop(
        draggedLocalId: Long,
        targetLocalId: Long,
    ): Boolean {
        val subtasks = (openSubtasks + doneSubtasks).map { it.task }
        val parentOf = subtasks.mapNotNull { t -> t.parentLocalId?.let { t.localId to it } }.toMap()
        return isNestNoop(draggedLocalId, targetLocalId, parentOf)
    }
}

/**
 * A subtask was just made to wait for another by dropping it there. Carries what
 * the confirmation names and what its undo removes.
 */
data class DependencyAdded(
    val taskLocalId: Long,
    val relationLocalId: Long,
    val blockerTitle: String,
)

/**
 * A subtask was just nested under another by dropping it there. Carries what
 * the confirmation names and what its undo moves back to.
 */
data class NestAdded(
    val taskLocalId: Long,
    val previousParentLocalId: Long,
    val newParentTitle: String,
)

/**
 * A subtask was just lifted out to the top level by dropping it on the detach
 * zone. Carries what its undo moves it back under.
 */
data class SubtaskDetached(
    val taskLocalId: Long,
    val previousParentLocalId: Long,
)

/**
 * The writes the task detail screen can make.
 *
 * It is the list screens' port plus everything a screen showing one whole task
 * can do to it, rather than a second port beside it: the detail screen embeds a
 * list of subtasks and ticks them off exactly as a list does, and two ports that
 * both meant "complete this task" would be one rule with two implementations.
 *
 * The two planning writes a list makes are stated here in terms of the general
 * one, so a screen offering "park" and a screen offering a plan state cannot
 * disagree about what either does.
 */
interface TaskDetailActions : TaskListActions {
    /** Closes a task without claiming it was finished. */
    suspend fun cancel(taskLocalId: Long)

    suspend fun pin(taskLocalId: Long)

    suspend fun unpin(taskLocalId: Long)

    suspend fun duplicate(taskLocalId: Long)

    /**
     * Splits a task into the several it turned out to be.
     *
     * The pieces replace it: they inherit where it sat and everything about it
     * except its wording, and the task they were cut from stops being one. A task
     * with work already under it cannot be split, and refuses.
     */
    suspend fun decompose(
        taskLocalId: Long,
        titles: List<String>,
    )

    suspend fun plan(
        taskLocalId: Long,
        state: PlanState,
    )

    suspend fun move(
        taskLocalId: Long,
        destination: TaskDestination,
    )

    suspend fun delete(taskLocalId: Long)

    suspend fun createSubtask(
        parentTaskLocalId: Long,
        title: String,
    )

    /**
     * Links this task to another one.
     *
     * [group] carries both halves of what the user said — which kind of link, and
     * which way round it runs — because the two are one choice on screen and
     * splitting them here would let a caller make a combination the picker never
     * offers.
     */
    suspend fun addRelation(
        taskLocalId: Long,
        peerTaskLocalId: Long,
        group: TaskRelationGroup,
    )

    /**
     * Makes [taskLocalId] wait for [blockerLocalId], and answers the id of the
     * new link so it can be taken back.
     */
    suspend fun addBlocker(
        taskLocalId: Long,
        blockerLocalId: Long,
    ): Long

    /** Takes a link off, from the side the user is looking at. */
    suspend fun removeRelation(
        taskLocalId: Long,
        relationLocalId: Long,
    )

    /**
     * Makes a new label from the task screen's picker, and answers its id. The
     * label is not put on anything here: tagging stays a field edit.
     */
    suspend fun createLabel(name: String): Long

    override suspend fun park(taskLocalId: Long) {
        plan(taskLocalId, PlanState.BACKLOG)
    }

    override suspend fun planForWeek(taskLocalId: Long) {
        plan(taskLocalId, PlanState.WEEK)
    }
}

/**
 * The behaviour of the task detail screen.
 *
 * Written as a plain object driven by a scope, like the list presenter, so the
 * whole of it runs without Compose and without the platform.
 *
 * Every field editor here goes through [apply], which drops an edit that changes
 * nothing and otherwise sends exactly the fields that did change. That is the
 * single rule the screen depends on: a queued write must never carry a field the
 * user did not touch, because a write that carries the whole task would undo
 * another device's edit to a different field the moment it drained.
 */
class TaskDetailPresenter(
    private val scope: CoroutineScope,
    content: Flow<TaskDetailContent?>,
    private val actions: TaskDetailActions,
    private val sync: SyncScheduler,
    private val relationSearch: TaskRelationSearch = TaskRelationSearch.None,
    private val templates: TemplateCapture = TemplateCapture.Unavailable,
    private val recentLabels: RecentLabels = RecentLabels.None,
    private val labelSuggestions: LabelSuggestions = LabelSuggestions.None,
    private val templateUse: TemplateUse = TemplateUse.Unavailable,
    templateOptions: Flow<List<TaskTemplate>> = flowOf(emptyList()),
) {
    /** One read of the task for both the screen and the label suggestions asked about it. */
    private val detail = content.shareIn(scope, SharingStarted.WhileSubscribed(STOP_TIMEOUT_MILLIS), replay = 1)
    private val refreshing = MutableStateFlow(false)
    private val candidates = MutableStateFlow<List<TaskRelationCandidate>>(emptyList())
    private var searching: Job? = null
    private val outgoing = MutableSharedFlow<TaskListMessage>(extraBufferCapacity = 4)
    private val removals = MutableSharedFlow<TaskDeletionDestination>(extraBufferCapacity = 1)
    private val dependencies = MutableSharedFlow<DependencyAdded>(extraBufferCapacity = 1)
    private val nests = MutableSharedFlow<NestAdded>(extraBufferCapacity = 1)
    private val detachments = MutableSharedFlow<SubtaskDetached>(extraBufferCapacity = 1)

    /** What the screen renders. */
    val state: StateFlow<TaskDetailUiState> =
        combine(detail, refreshing, candidates, recentLabels.observe(), suggestedLabelIds(detail)) {
                current,
                isRefreshing,
                offered,
                recent,
                suggested,
            ->
            render(current, isRefreshing, offered).copy(recentLabelOrder = recent).withSuggestedLabels(suggested)
        }.combine(templateOptions) { rendered, available -> rendered.copy(templates = available) }
            .stateIn(scope, SharingStarted.WhileSubscribed(STOP_TIMEOUT_MILLIS), TaskDetailUiState())

    /**
     * The model's ranking for the task's title in its project, asked again only
     * when one of those two changes — labels come and go on the task without a
     * new question, and are filtered out when the state is drawn.
     */
    @OptIn(ExperimentalCoroutinesApi::class)
    private fun suggestedLabelIds(content: Flow<TaskDetailContent?>): Flow<List<Long>> =
        content
            .map { shown -> shown?.task?.let { Triple(it.localId, it.title, it.projectLocalId) } }
            .distinctUntilChanged()
            .mapLatest { asked ->
                if (asked == null) return@mapLatest emptyList()
                val (localId, title, projectLocalId) = asked
                try {
                    labelSuggestions.suggest(
                        SuggestionRequest(
                            title = title,
                            projectLocalId = projectLocalId,
                            taskLocalId = localId,
                            surface = SuggestionSurface.PICKER,
                            limit = SUGGESTION_CANDIDATES,
                        ),
                    )
                } catch (cancelled: CancellationException) {
                    throw cancelled
                } catch (
                    @Suppress("TooGenericExceptionCaught") failure: RuntimeException,
                ) {
                    Faults.report("taskdetail", "Suggesting labels for a task failed", failure)
                    emptyList()
                }
            }.onStart { emit(emptyList()) }

    private fun TaskDetailUiState.withSuggestedLabels(ids: List<Long>): TaskDetailUiState {
        val task = task ?: return this
        if (ids.isEmpty()) return this
        val on = task.labels.mapTo(HashSet()) { it.name }
        val byId = knownLabels.associateBy { it.localId }
        return copy(
            suggestedLabels =
                ids.mapNotNull { byId[it] }.filter { it.name !in on }.take(LabelSuggestionRecipe.MAX_SUGGESTIONS),
        )
    }

    /** What the screen says back, once each. */
    val messages: SharedFlow<TaskListMessage> = outgoing.asSharedFlow()

    /** Fires once the task this screen was showing has been deleted, with where the screen should go next. */
    val deleted: SharedFlow<TaskDeletionDestination> = removals.asSharedFlow()

    /** Fires when a dropped subtask was made to wait for another, so the screen can offer an undo. */
    val dependencyAdded: SharedFlow<DependencyAdded> = dependencies.asSharedFlow()

    /** Fires when a dropped subtask was nested under another, so the screen can offer an undo. */
    val nestAdded: SharedFlow<NestAdded> = nests.asSharedFlow()

    /** Fires when a dropped subtask was lifted out to the top level, so the screen can offer an undo. */
    val subtaskDetached: SharedFlow<SubtaskDetached> = detachments.asSharedFlow()

    /** Asks the sync engine to catch up. The screen itself is a query and needs no reload. */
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

    // --- field editors -------------------------------------------------

    fun rename(title: String) {
        val named = title.asTaskTitle()
        // An empty title would leave the task with nothing to identify it by, and
        // the server refuses one. The screen keeps the text it has instead.
        if (named.isEmpty()) return
        apply { task -> TaskEdit(title = named.takeIf { it != task.title }) }
    }

    fun describe(description: String) {
        apply { task -> TaskEdit(description = description.takeIf { it != task.description }) }
    }

    /**
     * Sets the priority, unless the project the task sits in already decides it.
     *
     * A project standing in the daily plan fixes the priority of its work and the
     * server turns a direct edit down, so nothing is applied and nothing is
     * queued: an edit made here would be shown, sent, refused and taken away
     * again. The picker is shown locked for the same reason.
     */
    fun setPriority(priority: Priority) {
        if (state.value.priorityLocked) return
        apply { task -> TaskEdit(priority = priority.takeIf { it != task.priority }) }
    }

    fun setDayPart(dayPart: DayPart) {
        apply { task -> TaskEdit(dayPart = dayPart.takeIf { it != task.dayPart }) }
    }

    fun setPlanState(planState: PlanState) {
        // Planning is its own write rather than a field edit: it carries the open
        // work beneath the task with it, which a field edit alone would not.
        val task = state.value.task ?: return
        scope.launch { report { actions.plan(task.localId, planState) } }
    }

    fun setDueDate(
        date: LocalDate?,
        zone: ZoneId,
    ) {
        apply { task -> dueDateEdit(task, date, zone) }
    }

    fun setDueTime(
        time: LocalTime?,
        zone: ZoneId,
    ) {
        apply { task -> dueTimeEdit(task, time, zone) }
    }

    fun setDeadlineDate(
        date: LocalDate?,
        zone: ZoneId,
    ) {
        apply { task -> deadlineDateEdit(task, date, zone) }
    }

    fun setDeadlineTime(
        time: LocalTime?,
        zone: ZoneId,
    ) {
        apply { task -> deadlineTimeEdit(task, time, zone) }
    }

    /** Sets the rule the task repeats by, or stops it repeating. */
    fun setRecurrence(rule: String?) {
        apply { task -> recurrenceEdit(task, rule) }
    }

    /**
     * Replaces the task's labels with exactly [names].
     *
     * Sent as the whole set rather than as an add or a remove, because that is
     * what the field is: the endpoint reads a list of names and the replica
     * stores the resulting edges. It is still one field.
     */
    fun setLabels(names: List<String>) {
        val current = state.value
        val task = current.task ?: return
        val had = task.labels.mapTo(HashSet()) { it.name }
        val added = current.knownLabels.filter { it.name in names && it.name !in had }
        apply { TaskEdit(labels = names.takeIf { it != task.labels.map { label -> label.name } }) }
        // Only a label put on counts as reaching for it; taking one off says nothing.
        if (added.isNotEmpty()) scope.launch { added.forEach { recentLabels.remember(it.localId) } }
    }

    /**
     * Takes one tag off a task shown on this screen, a subtask as a rule.
     *
     * The edit carries the labels that stay, so the rest of the task's tags are
     * untouched; an automatic label removed this way is recorded by the sync
     * layer, as it is for any other edit of the field.
     */
    fun removeLabel(
        task: Task,
        label: Label,
    ) {
        val edit = labelRemovalEdit(task, label)
        if (edit == TaskEdit()) return
        scope.launch { report { actions.edit(task.localId, edit) } }
    }

    /**
     * Puts a label on the task by name, making the label first when no label
     * carries that name yet.
     *
     * The two writes are queued in that order, so the server knows the label by
     * the time the task names it. A name some label already has — in any case —
     * is that label, not a second one.
     */
    fun createLabel(name: String) {
        val current = state.value
        val task = current.task ?: return
        val trimmed = name.trim()
        if (trimmed.isEmpty()) return
        val names = task.labels.map { it.name }
        val existing = current.knownLabels.firstOrNull { it.name.equals(trimmed, ignoreCase = true) }
        if (existing != null) {
            if (existing.name !in names) setLabels(names + existing.name)
            return
        }
        scope.launch {
            var created = 0L
            if (!report { created = actions.createLabel(trimmed) }) return@launch
            if (!report { actions.edit(task.localId, TaskEdit(labels = names + trimmed)) }) return@launch
            recentLabels.remember(created)
        }
    }

    fun setComplex(isComplex: Boolean) {
        apply { task -> TaskEdit(isComplex = isComplex.takeIf { it != task.isComplex }) }
    }

    fun setPrivate(isPrivate: Boolean) {
        apply { task -> TaskEdit(isPrivate = isPrivate.takeIf { it != task.isPrivate }) }
    }

    // --- actions -------------------------------------------------------

    /** Ticks the task off, or puts it back. Refused while anything still blocks it. */
    fun toggleComplete() {
        val task = state.value.task ?: return
        val completing = task.status != TaskStatus.COMPLETED
        scope.launch {
            report(
                todayLocked = if (completing) TaskListMessage.TODAY_LOCKED_COMPLETE else TaskListMessage.TODAY_LOCKED,
                weekLocked = if (completing) TaskListMessage.WEEK_LOCKED_COMPLETE else TaskListMessage.WEEK_LOCKED,
                projectLocked =
                    if (completing) TaskListMessage.PROJECT_LOCKED_COMPLETE else TaskListMessage.PROJECT_LOCKED,
            ) {
                if (completing) {
                    actions.complete(task.localId)
                } else {
                    actions.uncomplete(task.localId)
                }
            }
        }
    }

    fun cancel() {
        val task = state.value.task ?: return
        scope.launch { report { actions.cancel(task.localId) } }
    }

    fun togglePin() {
        val task = state.value.task ?: return
        scope.launch {
            report { if (task.isPinned) actions.unpin(task.localId) else actions.pin(task.localId) }
        }
    }

    /**
     * Copies the task. One whose title ends in a counter is a routine, so its copy
     * goes to the day after [today]; any other copy stays where the original is.
     */
    fun duplicate(
        today: LocalDate,
        zone: ZoneId,
    ) {
        val task = state.value.task ?: return
        if (!task.hasTitleCounter()) {
            scope.launch { report { actions.duplicate(task.localId) } }
            return
        }
        val at = task.copyDueAt(today.plusDays(1), zone)
        scope.launch { report { actions.duplicateTo(task.localId, at, task.dueHasTime) } }
    }

    /**
     * Splits the task into the several it turned out to be.
     *
     * The pieces are written and the task they came from stops being one, so the
     * screen is left showing the first piece rather than something that no longer
     * exists. A blank outline asks for nothing and is ignored, as an empty title
     * would be.
     */
    fun decompose(titles: List<String>) {
        val task = state.value.task ?: return
        val named = titles.map { it.asTaskTitle() }.filter { it.isNotEmpty() }
        if (named.isEmpty()) return
        scope.launch { report(TaskListMessage.DECOMPOSE_FAILED) { actions.decompose(task.localId, named) } }
    }

    /**
     * Saves the task and its subtree as a reusable template.
     *
     * It is worth saying out loud when it works, unlike every other action here:
     * the template it makes is kept somewhere the user is not looking, so nothing
     * on this screen would otherwise change.
     */
    fun createTemplate() {
        val task = state.value.task ?: return
        scope.launch {
            if (report(TaskListMessage.TEMPLATE_FAILED) { templates.captureFromTask(task.localId) }) {
                outgoing.emit(TaskListMessage.TEMPLATE_CREATED)
            }
        }
    }

    /**
     * Adds a template's tree under this task.
     *
     * The work appears under the task on screen, so unlike [createTemplate] the
     * result is visible without saying anything.
     */
    fun useTemplate(templateLocalId: Long) {
        val task = state.value.task ?: return
        scope.launch {
            report(TaskListMessage.TEMPLATE_ADD_FAILED) {
                templateUse.instantiateUnder(templateLocalId, task.localId)
            }
        }
    }

    fun move(destination: TaskDestination) {
        val task = state.value.task ?: return
        scope.launch { report { actions.move(task.localId, destination) } }
    }

    /** Removes the task and, on success, tells the screen where to go next. */
    fun delete() {
        val task = state.value.task ?: return
        val parentLocalId = task.parentLocalId
        val projectLocalId = task.projectLocalId
        val destination =
            when {
                parentLocalId != null -> TaskDeletionDestination.ParentTask(parentLocalId)
                projectLocalId != null -> TaskDeletionDestination.Project(projectLocalId)
                else -> TaskDeletionDestination.Back
            }
        scope.launch {
            val removed = report { actions.delete(task.localId) }
            if (removed) removals.emit(destination)
        }
    }

    // --- subtasks ------------------------------------------------------

    fun addSubtask(title: String) {
        val parent = state.value.task ?: return
        val cleaned = title.withoutTitleTail()
        if (cleaned.isEmpty()) return
        scope.launch { report { actions.createSubtask(parent.localId, cleaned) } }
    }

    fun toggleSubtaskComplete(task: Task) {
        val completing = task.status != TaskStatus.COMPLETED
        scope.launch {
            report(
                todayLocked = if (completing) TaskListMessage.TODAY_LOCKED_COMPLETE else TaskListMessage.TODAY_LOCKED,
                weekLocked = if (completing) TaskListMessage.WEEK_LOCKED_COMPLETE else TaskListMessage.WEEK_LOCKED,
                projectLocked =
                    if (completing) TaskListMessage.PROJECT_LOCKED_COMPLETE else TaskListMessage.PROJECT_LOCKED,
            ) {
                if (completing) {
                    actions.complete(task.localId)
                } else {
                    actions.uncomplete(task.localId)
                }
            }
        }
    }

    // --- relations -----------------------------------------------------

    /**
     * Offers the tasks that match what has been typed into the picker.
     *
     * The search runs against the device, so it is cheap enough to run on every
     * keystroke and needs no waiting period before it starts. What it does need
     * is for an older answer never to land after a newer one, so each run
     * replaces the one before it.
     */
    fun searchRelationCandidates(typed: String) {
        searching?.cancel()
        if (typed.isBlank()) {
            searching = scope.launch { candidates.value = recentRelationCandidates() }
            return
        }
        searching = scope.launch { candidates.value = relationSearch.candidates(typed) }
    }

    /**
     * The tasks opened lately, offered before anything is typed.
     *
     * The task itself and the ones it is already linked to are left out before
     * the cut, so the picker still shows [RECENT_RELATION_CANDIDATES] of them.
     */
    private suspend fun recentRelationCandidates(): List<TaskRelationCandidate> {
        val current = state.value
        val excluded = current.relations.map { it.peerLocalId }.toMutableSet()
        current.task?.let { excluded += it.localId }
        return relationSearch.recent(excluded, RECENT_RELATION_CANDIDATES)
    }

    /** Empties the picker, so reopening it does not start on the last search. */
    fun clearRelationCandidates() {
        searching?.cancel()
        candidates.value = emptyList()
    }

    /** Links this task to another one, and empties the picker once it is done. */
    fun addRelation(
        peerTaskLocalId: Long,
        group: TaskRelationGroup,
    ) {
        val task = state.value.task ?: return
        scope.launch {
            if (report { actions.addRelation(task.localId, peerTaskLocalId, group) }) {
                clearRelationCandidates()
            }
        }
    }

    fun removeRelation(relationLocalId: Long) {
        val task = state.value.task ?: return
        scope.launch { report { actions.removeRelation(task.localId, relationLocalId) } }
    }

    /**
     * Makes the dropped subtask wait for the one it was dropped on.
     *
     * A drop the screen already showed as refused queues nothing: the finger was
     * lifted over a "no", and taking it as a "yes" would be the one outcome the
     * user was told would not happen.
     */
    fun makeDependent(
        draggedLocalId: Long,
        targetLocalId: Long,
    ) {
        val current = state.value
        if (draggedLocalId == targetLocalId) return
        if (current.dependencyRefusal(draggedLocalId, targetLocalId) != null) return
        val blockerTitle =
            (current.openSubtasks + current.doneSubtasks)
                .firstOrNull { it.task.localId == targetLocalId }
                ?.task
                ?.title ?: return
        scope.launch {
            report {
                val relationLocalId = actions.addBlocker(draggedLocalId, targetLocalId)
                dependencies.emit(DependencyAdded(draggedLocalId, relationLocalId, blockerTitle))
            }
        }
    }

    /** Takes back a wait added by a drop. */
    fun undoDependency(added: DependencyAdded) {
        scope.launch { report { actions.removeRelation(added.taskLocalId, added.relationLocalId) } }
    }

    /**
     * Nests the dropped subtask under the one it was dropped on.
     *
     * Refused exactly as [makeDependent]: a drop already shown as refused queues
     * nothing, and dropping onto the row that is already its parent does nothing
     * either, since there would be nothing to undo.
     */
    fun nestUnder(
        draggedLocalId: Long,
        targetLocalId: Long,
    ) {
        val current = state.value
        if (draggedLocalId == targetLocalId) return
        if (current.nestNoop(draggedLocalId, targetLocalId)) return
        if (current.nestRefusal(draggedLocalId, targetLocalId) != null) return
        val subtasks = current.openSubtasks + current.doneSubtasks
        val dragged = subtasks.firstOrNull { it.task.localId == draggedLocalId }?.task ?: return
        val target = subtasks.firstOrNull { it.task.localId == targetLocalId }?.task ?: return
        val previousParentLocalId = dragged.parentLocalId ?: current.task?.localId ?: return
        scope.launch {
            if (report { actions.move(draggedLocalId, TaskDestination.SubtaskOf(targetLocalId)) }) {
                nests.emit(NestAdded(draggedLocalId, previousParentLocalId, target.title))
            }
        }
    }

    /** Takes back a nesting added by a drop, moving the subtask back to its previous parent. */
    fun undoNest(added: NestAdded) {
        scope.launch {
            report { actions.move(added.taskLocalId, TaskDestination.SubtaskOf(added.previousParentLocalId)) }
        }
    }

    /**
     * Lifts a dropped subtask out to the top level, where it keeps the place it
     * already had: its section, else its project, else its context. Only a row
     * this screen shows as a subtask can be lifted.
     */
    fun detachSubtask(draggedLocalId: Long) {
        val current = state.value
        val dragged =
            (current.openSubtasks + current.doneSubtasks).firstOrNull { it.task.localId == draggedLocalId }?.task
                ?: return
        val previousParentLocalId = dragged.parentLocalId ?: return
        val destination =
            dragged.sectionLocalId?.let(TaskDestination::InSection)
                ?: dragged.projectLocalId?.let(TaskDestination::InProject)
                ?: dragged.contextLocalId?.let(TaskDestination::InContext)
                ?: return
        scope.launch {
            if (report { actions.move(draggedLocalId, destination) }) {
                detachments.emit(SubtaskDetached(draggedLocalId, previousParentLocalId))
            }
        }
    }

    /** Takes back a lift added by a drop, moving the task back under its previous parent. */
    fun undoDetach(detached: SubtaskDetached) {
        scope.launch {
            report { actions.move(detached.taskLocalId, TaskDestination.SubtaskOf(detached.previousParentLocalId)) }
        }
    }

    // --- copying -------------------------------------------------------

    /**
     * The task and everything under it as JSON — the title, the description, the
     * label names and the subtasks, nested — for pasting into whatever the user
     * plans with outside the app. The root also carries a glossary describing
     * every label used anywhere in the tree once, so a reader such as an AI agent
     * learns what a label means without the text repeated on every task. Read
     * from what the screen holds, so it needs no network.
     */
    fun taskJson(): String? {
        val current = state.value
        val task = current.task ?: return null
        val subtree = (current.openSubtasks + current.doneSubtasks).map { it.task }
        val root = buildTaskTree(listOf(task) + subtree).firstOrNull { it.task.localId == task.localId } ?: return null
        val glossary = LinkedHashMap<String, String>()
        val tree = jsonOf(root, glossary)
        val document =
            buildJsonObject {
                tree.forEach { (key, value) -> put(key, value) }
                put("labelGlossary", glossaryJson(glossary))
            }
        return TASK_JSON.encodeToString(JsonObject.serializer(), document)
    }

    private fun jsonOf(
        node: TaskNode,
        glossary: MutableMap<String, String>,
    ): JsonObject =
        buildJsonObject {
            put("title", JsonPrimitive(node.task.title))
            put("description", JsonPrimitive(node.task.description))
            node.task.labels.forEach { glossary[it.name] = it.description }
            put("labels", JsonArray(node.task.labels.map { JsonPrimitive(it.name) }))
            if (node.children.isNotEmpty()) {
                put("subtasks", JsonArray(node.children.map { jsonOf(it, glossary) }))
            }
        }

    private fun glossaryJson(glossary: Map<String, String>): JsonArray =
        JsonArray(
            glossary.entries
                .sortedWith(compareBy(String.CASE_INSENSITIVE_ORDER) { it.key })
                .map { (name, description) ->
                    buildJsonObject {
                        put("name", JsonPrimitive(name))
                        put("description", JsonPrimitive(description))
                    }
                },
        )

    // --- internals -----------------------------------------------------

    private fun render(
        detail: TaskDetailContent?,
        isRefreshing: Boolean,
        offered: List<TaskRelationCandidate>,
    ): TaskDetailUiState {
        if (detail == null) return TaskDetailUiState(loading = false, refreshing = isRefreshing)
        // A completed subtask is pulled out of the open list only when its own
        // topmost ancestor inside this subtree is finished, so a finished child
        // of an open parent stays where the reader expects it.
        val split = splitForSubtaskDisplay(detail.subtasks)
        return TaskDetailUiState(
            loading = false,
            task = detail.task,
            placement = detail.placement,
            blockers = detail.blockers,
            relations = detail.relations,
            // A task cannot be linked to itself, and a pair already linked would
            // only be turned down — so neither is offered rather than being
            // offered and then refused.
            relationCandidates =
                offered.filterNot { candidate ->
                    candidate.taskLocalId == detail.task.localId ||
                        detail.relations.any { it.peerLocalId == candidate.taskLocalId }
                },
            openSubtasks = withFinishedAncestors(taskListRows(split.open, detail.projectTitles), detail),
            doneSubtasks = withFinishedAncestors(taskListRows(split.done, detail.projectTitles), detail),
            knownLabels = detail.knownLabels,
            priorityLocked = detail.priorityLockedByTroiki,
            projectWorkLockedUntil = detail.projectWorkLockedUntil,
            refreshing = isRefreshing,
            blockEdges = detail.blockEdges,
        )
    }

    /**
     * Marks the rows that sit under finished work: every one of them when the task
     * itself is finished, otherwise those with a finished subtask above them.
     */
    private fun withFinishedAncestors(
        rows: List<TaskListRow>,
        detail: TaskDetailContent,
    ): List<TaskListRow> {
        val byLocalId = detail.subtasks.associateBy { it.localId }
        val rootFinished = detail.task.status == TaskStatus.COMPLETED
        val parentOf = { task: Task -> task.parentLocalId?.let(byLocalId::get) }
        return rows.map { row ->
            val finishedAbove =
                rootFinished ||
                    generateSequence(parentOf(row.task), parentOf)
                        // A damaged circle of parent links must still end.
                        .take(byLocalId.size)
                        .any { it.status == TaskStatus.COMPLETED }
            if (finishedAbove) row.copy(ancestorCompleted = true) else row
        }
    }

    /**
     * Builds an edit from the task as it stands and sends it, unless it turns out
     * to change nothing.
     *
     * The "unless" is the whole reason this exists. Screens re-emit values freely
     * — a text field reports its content when it loses focus whether or not it
     * was touched, a picker reports the option that was already chosen — and each
     * of those would otherwise become a queued write, a request, and a change
     * notification to every other device.
     */
    private fun apply(build: (Task) -> TaskEdit) {
        val task = state.value.task ?: return
        val edit = build(task)
        if (edit.touchedFields().isEmpty()) return
        scope.launch { report { actions.edit(task.localId, edit) } }
    }

    /**
     * Runs a write and turns a refusal into something the user can read.
     *
     * The refusals told apart are the ones the user can act on: work that has to
     * happen first, a link that is already there, and a link that would leave two
     * tasks waiting on each other. Each of those is a sentence with something to
     * do in it. The Today lock's sentence is the caller's to choose: finishing a
     * task is refused for a different reason than scheduling one. Everything else
     * says only that the change did not happen, which is all that is honestly
     * known.
     */
    private suspend fun report(
        onFailure: TaskListMessage = TaskListMessage.FAILED,
        todayLocked: TaskListMessage = TaskListMessage.TODAY_LOCKED,
        weekLocked: TaskListMessage = TaskListMessage.WEEK_LOCKED,
        projectLocked: TaskListMessage = TaskListMessage.PROJECT_LOCKED,
        write: suspend () -> Unit,
    ): Boolean {
        try {
            write()
            return true
        } catch (refusal: WriteRefused) {
            outgoing.emit(
                when (refusal) {
                    is WriteRefused.TaskBlocked -> TaskListMessage.BLOCKED
                    is WriteRefused.TodayLocked -> todayLocked
                    is WriteRefused.WeekLocked -> weekLocked
                    is WriteRefused.ProjectLocked -> projectLocked
                    is WriteRefused.RelationExists -> TaskListMessage.RELATION_EXISTS
                    is WriteRefused.RelationCycle -> TaskListMessage.RELATION_CYCLE
                    is WriteRefused.PlanLimitReached -> refusal.planMessage()
                    else -> onFailure
                },
            )
        } catch (failure: RuntimeException) {
            Faults.report("tasks", "A change to a task failed", failure)
            outgoing.emit(onFailure)
        }
        return false
    }

    private companion object {
        /** Matches the list presenter, so a screen and the queries behind it stop together. */
        const val STOP_TIMEOUT_MILLIS = 5_000L

        /** How many recently opened tasks the link picker offers before anything is typed. */
        const val RECENT_RELATION_CANDIDATES = 5

        /** More than the picker shows, since some of them may already be on the task. */
        const val SUGGESTION_CANDIDATES = 8

        /** Two-space indentation, the way the web client copies the same tree. */
        @OptIn(ExperimentalSerializationApi::class)
        val TASK_JSON =
            Json {
                prettyPrint = true
                prettyPrintIndent = "  "
            }
    }
}
