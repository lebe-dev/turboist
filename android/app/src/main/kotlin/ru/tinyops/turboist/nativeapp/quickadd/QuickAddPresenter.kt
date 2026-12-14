package ru.tinyops.turboist.nativeapp.quickadd

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.FlowPreview
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.debounce
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.mapLatest
import kotlinx.coroutines.flow.onStart
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import ru.tinyops.turboist.core.model.DayPart
import ru.tinyops.turboist.core.model.Label
import ru.tinyops.turboist.core.model.LinkCleanup
import ru.tinyops.turboist.core.model.PlanState
import ru.tinyops.turboist.core.model.Priority
import ru.tinyops.turboist.core.model.Project
import ru.tinyops.turboist.core.model.ProjectLock
import ru.tinyops.turboist.core.model.ProjectType
import ru.tinyops.turboist.core.model.TodayLock
import ru.tinyops.turboist.core.model.WeekLock
import ru.tinyops.turboist.core.model.diagnostics.Faults
import ru.tinyops.turboist.core.model.labelsuggest.LabelSuggestionRecipe
import ru.tinyops.turboist.core.model.labelsuggest.ProjectSuggestionRecipe
import ru.tinyops.turboist.core.sync.write.NewTask
import ru.tinyops.turboist.core.sync.write.TaskDestination
import ru.tinyops.turboist.core.sync.write.WriteRefused
import ru.tinyops.turboist.nativeapp.labels.RecentLabels
import ru.tinyops.turboist.nativeapp.labelsuggest.LabelSuggestions
import ru.tinyops.turboist.nativeapp.labelsuggest.ProjectSuggestionRequest
import ru.tinyops.turboist.nativeapp.labelsuggest.ProjectSuggestions
import ru.tinyops.turboist.nativeapp.labelsuggest.SuggestionRequest
import ru.tinyops.turboist.nativeapp.labelsuggest.SuggestionSurface
import ru.tinyops.turboist.nativeapp.search.matchesSearchQuery
import ru.tinyops.turboist.nativeapp.tasks.DayPartSchedule
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId

/**
 * The one write capture makes.
 *
 * A narrow port onto the write path, so the sheet depends on the single thing it
 * does rather than on the whole catalogue of task mutations — and so a check
 * about the sheet needs no database.
 */
interface QuickAddActions {
    /**
     * Writes [task] down and answers with the local id the replica holds it
     * under, so a caller can point at what it has just created.
     */
    suspend fun create(
        destination: TaskDestination,
        task: NewTask,
    ): Long
}

/** Everything the capture sheet renders. */
data class QuickAddUiState(
    val visible: Boolean = false,
    val draft: QuickAddDraft = QuickAddDraft(),
    val submitting: Boolean = false,
    /** True while the sheet is showing the list of places instead of the fields. */
    val pickingProject: Boolean = false,
    val projectQuery: String = "",
    /** The places this device filed work into lately, leading the picker. */
    val recentProjects: List<Project> = emptyList(),
    /** Everything else the picker offers, with the recent ones lifted out. */
    val otherProjects: List<Project> = emptyList(),
    /**
     * Offered for the typed title, never applied: first the ones a title rule
     * names, then — while the draft is headed for the inbox and project
     * suggestions are on — the ones the on-device model thinks it belongs in.
     */
    val suggestedProjects: List<Project> = emptyList(),
    /**
     * The projects holding today's tasks, offered one tap away under the destination:
     * when the sheet was opened from Today, and whenever the focus lock is on and
     * the draft is dated today, since those are then the only places it can go.
     */
    val todayProjects: List<Project> = emptyList(),
    /** True while the Today focus lock is on. */
    val todayLockActive: Boolean = false,
    /** The projects holding today's tasks, by local id: what the focus lock lets into the day. */
    val todayPlanIds: Set<Long> = emptySet(),
    /** The projects the focus lock lets today's work into: today's plan plus the projects marked as exempt. */
    val lockAllowedIds: Set<Long> = emptySet(),
    /** True while the Today focus lock would refuse the draft as it stands: dated today, outside today's projects. */
    val todayLockConflict: Boolean = false,
    /** True while the weekly focus lock is on. */
    val weekLockActive: Boolean = false,
    /** True while the weekly focus lock would refuse the draft as it stands. */
    val weekLockConflict: Boolean = false,
    /** Unlock date of the chosen project if its work lock is active, or `null`. */
    val projectLockUntil: LocalDate? = null,
    /** True while the chosen project's work lock would refuse the dated draft. */
    val projectLockConflict: Boolean = false,
    /** True when choosing a project outside today's plan moved the draft's date from today to tomorrow. */
    val dueShiftedByLock: Boolean = false,
    /** Will be attached on save unless taken off. */
    val autoLabels: List<String> = emptyList(),
    val knownLabels: List<Label> = emptyList(),
    /** The labels the bug shortcut applies; the shortcut is hidden while this is empty. */
    val bugLabelNames: List<String> = emptyList(),
    /** True while every bug label is on the draft. */
    val bugActive: Boolean = false,
    /** True when a dedicated bug button should sit beside the capture button. */
    val bugButtonEnabled: Boolean = false,
    /** The labels this device applied lately, most recent first — what the label row leads with. */
    val recentLabelOrder: List<Long> = emptyList(),
    /**
     * Labels the on-device model thinks the title calls for, best first — offered,
     * never applied. Empty unless suggestions are turned on.
     */
    val suggestedLabels: List<Label> = emptyList(),
    /**
     * The project the previous capture was filed into, offered one tap away beside the
     * destination. `null` when there is none, or when it is already the destination.
     */
    val lastProject: Project? = null,
    /** The chosen project's title, or `null` while the draft is headed for the inbox. */
    val projectTitle: String? = null,
    /** True when closing the sheet would lose something the user put here. */
    val holdsInput: Boolean = false,
    /** True while the sheet is asking whether what it holds may be thrown away. */
    val confirmingDiscard: Boolean = false,
) {
    /** True when Today, Week, or project work lock would refuse the draft. */
    val lockConflict: Boolean get() = todayLockConflict || weekLockConflict || projectLockConflict
}

/**
 * Something the capture sheet has to say back after a save.
 *
 * Carried as a value rather than as words, so the presenter stays free of
 * resources and of a language; the screen turns it into a sentence.
 */
enum class QuickAddMessage {
    /** Written down in the inbox. */
    ADDED_TO_INBOX,

    /** Written down in the project the user picked. */
    ADDED_TO_PROJECT,

    /** Nothing was written down, and the sheet still holds what was typed. */
    FAILED,

    /**
     * The Today focus lock kept the task out of the day; the sheet still holds
     * what was typed, ready for another day or one of today's projects.
     */
    TODAY_LOCKED,

    /**
     * The weekly focus lock kept the task out of the current week; the sheet
     * still holds what was typed, ready for next week or an allowed project.
     */
    WEEK_LOCKED,

    /**
     * A project work lock refused the dated task; the sheet still holds what
     * was typed, ready to clear the date or choose another project.
     */
    PROJECT_LOCKED,
}

/**
 * The capture surface: what it holds, and what happens when it is saved.
 *
 * Written as a plain object driven by a scope rather than as a view model, so
 * the whole of it can be exercised without Compose and without the platform.
 *
 * Saving is optimistic like every other write in the app: the task is inserted
 * into the replica and queued for the server in one transaction, so it appears
 * in the inbox — and anywhere else it belongs — before the device has spoken to
 * anything. The sheet closes on that, not on a response.
 *
 * The installation's two title rules are both read here and they behave
 * differently on purpose: the labels a title earns are attached, and shown
 * beforehand so they can be taken off; the projects a title suggests are only
 * offered, and the task goes to the inbox unless somebody taps one. What the
 * on-device model thinks of, labels and projects alike, is only ever offered.
 */
class QuickAddPresenter(
    private val scope: CoroutineScope,
    workspace: Flow<QuickAddWorkspace>,
    private val recent: RecentProjects,
    private val actions: QuickAddActions,
    private val zone: ZoneId,
    private val recentLabels: RecentLabels = RecentLabels.None,
    private val now: () -> Instant = Instant::now,
    private val schedule: DayPartSchedule = DayPartSchedule.Default,
    private val activity: ProjectActivity = ProjectActivity.None,
    private val labelSuggestions: LabelSuggestions = LabelSuggestions.None,
    private val projectSuggestions: ProjectSuggestions = ProjectSuggestions.None,
) {
    private val editing = MutableStateFlow(Editing())

    /**
     * The model's labels for the first line being typed and the place it is
     * headed, asked once typing pauses. A newer question cancels the one in
     * flight, so a slow answer never lands on top of a newer title.
     */
    @OptIn(FlowPreview::class, ExperimentalCoroutinesApi::class)
    private val suggestedLabelIds: Flow<List<Long>> =
        editing
            .map { SuggestionAsk(it.visible, it.draft.titleLines.firstOrNull().orEmpty(), it.draft.projectLocalId) }
            .distinctUntilChanged()
            .debounce(SUGGESTION_PAUSE_MILLIS)
            .mapLatest(::askForLabels)
            // The sheet renders at once; suggestions join it when they have something to say.
            .onStart { emit(emptyList()) }

    /**
     * The model's projects for the first line, asked only while the draft is
     * headed for the inbox: a project the user already chose is their decision,
     * and a suggestion against it would only distract.
     */
    @OptIn(FlowPreview::class, ExperimentalCoroutinesApi::class)
    private val suggestedProjectIds: Flow<List<Long>> =
        editing
            .map { ProjectAsk(it.visible && it.draft.isInbox, it.draft.titleLines.firstOrNull().orEmpty()) }
            .distinctUntilChanged()
            .debounce(SUGGESTION_PAUSE_MILLIS)
            .mapLatest(::askForProjects)
            .onStart { emit(emptyList()) }

    /** The projects new work can go into, as last read, to turn suggested ids back into projects. */
    @Volatile private var offeredProjects: List<Project> = emptyList()

    /** Each project's labels as last read, so a save settles them even with nothing watching. */
    @Volatile private var projectLabels: Map<Long, List<String>> = emptyMap()
    private val outgoing = MutableSharedFlow<QuickAddMessage>(extraBufferCapacity = 4)

    /** What the sheet renders. */
    val state: StateFlow<QuickAddUiState> =
        combine(
            editing,
            workspace,
            recent.observe(),
            recentLabels.observe(),
            activity.observe(),
        ) { edit, space, order, labelOrder, touched ->
            projectLabels = space.projectLabelNames
            offeredProjects = space.projects
            // The destination's labels follow the destination; settling them here
            // rather than when the project is chosen means a sheet opened before
            // the replica answered still gets them once it does.
            val settled = edit.withProjectLabels(space.projectLabelNames)
            if (settled != edit) editing.compareAndSet(edit, settled)
            render(settled, space, order, touched).copy(recentLabelOrder = labelOrder)
        }.combine(suggestedLabelIds, ::withSuggestedLabels)
            .combine(suggestedProjectIds, ::withSuggestedProjects)
            .stateIn(scope, SharingStarted.WhileSubscribed(STOP_TIMEOUT_MILLIS), QuickAddUiState())

    /** What the sheet says back, once each. */
    val messages: SharedFlow<QuickAddMessage> = outgoing.asSharedFlow()

    /**
     * Opens the sheet on a fresh draft, prefilled with whatever asked for it.
     *
     * Opening always starts from the request rather than from what was left
     * behind, so a share never lands on top of a half-written task from an hour
     * ago. A save that failed is the one thing that survives, because it is
     * still open.
     */
    fun open(request: QuickAddRequest = QuickAddRequest()) {
        val draft = QuickAddDraft.from(request)
        val bugNames = state.value.bugLabelNames
        // The bug shortcut files a report into the Android project when the
        // workspace offers it, unless the request already names a place. With no
        // match the draft stays in the inbox, since a general project would be
        // the wrong destination for a report about this app.
        val placed =
            if (request.bug) {
                draft.copy(projectLocalId = draft.projectLocalId ?: bugProjectId())
            } else {
                draft
            }
        val prefilled =
            if (request.bug && bugNames.isNotEmpty()) {
                placed.copy(labelNames = (placed.labelNames + bugNames).distinct(), priority = Priority.HIGH)
            } else {
                placed
            }
        editing.value =
            Editing(
                visible = true,
                draft = prefilled,
                opened = prefilled,
                offerTodayProjects = request.todayProjects,
                priorityBeforeBug = if (request.bug && bugNames.isNotEmpty()) placed.priority else null,
            ).withDayPartGuess()
    }

    /** The id of the offered project the bug shortcut files into, or `null` when none carries its title. */
    private fun bugProjectId(): Long? =
        offeredProjects.firstOrNull { it.title.trim().equals(BUG_PROJECT_TITLE, ignoreCase = true) }?.localId

    /**
     * Answers every way of closing the sheet by accident — a swipe, a tap outside,
     * the back gesture, the cancel button: an empty sheet just closes, one holding
     * something asks first.
     */
    fun requestDismiss() {
        val current = editing.value
        if (current.draft.holdsInput(current.opened)) {
            editing.value = current.copy(confirmingDiscard = true)
            return
        }
        dismiss()
    }

    /** Goes back to the draft from the question [requestDismiss] asked. */
    fun keepEditing() {
        editing.update { it.copy(confirmingDiscard = false) }
    }

    /** Closes the sheet and forgets the draft. */
    fun dismiss() {
        editing.value = Editing()
    }

    fun setTitles(text: String) = edit { it.copy(titles = LinkCleanup.afterEdit(it.titles, text)) }

    fun setDescription(text: String) = edit { it.copy(description = LinkCleanup.afterEdit(it.description, text)) }

    /**
     * Exchanges the title and the description.
     *
     * A thought is often written into the name box before it turns out to be the
     * longer of the two, and retyping it to move it down would be the work the
     * sheet exists to avoid. The text moves exactly as it stands — nothing is
     * trimmed, and a description holding several lines is saved as several tasks,
     * exactly as typing those lines into the title would be — so pressing the
     * button again puts everything back where it was.
     */
    fun swapFields() = edit { it.copy(titles = it.description, description = it.titles) }

    fun setPriority(priority: Priority) = edit { it.copy(priority = priority) }

    /**
     * The bug shortcut: tags the draft with the bug labels and sets the highest
     * priority, and a second tap takes both back, restoring the priority it
     * replaced.
     */
    fun toggleBug() {
        val names = state.value.bugLabelNames
        if (names.isEmpty()) return
        editing.update { current ->
            val draft = current.draft
            if (draft.labelNames.containsAll(names)) {
                val restored = current.priorityBeforeBug
                current.copy(
                    draft =
                        draft.copy(
                            labelNames = draft.labelNames - names.toSet(),
                            priority =
                                if (draft.priority == Priority.HIGH && restored != null) restored else draft.priority,
                        ),
                    priorityBeforeBug = null,
                )
            } else {
                val before = draft.priority.takeIf { it != Priority.HIGH }
                current.copy(
                    draft =
                        draft.copy(
                            labelNames = (draft.labelNames + names).distinct(),
                            priority = Priority.HIGH,
                            rejectedAutoLabels = draft.rejectedAutoLabels - names.toSet(),
                        ),
                    priorityBeforeBug = before,
                )
            }.withDayPartGuess()
        }
    }

    /** A part of the day the user picked is theirs: no guess replaces it afterwards. */
    fun setDayPart(dayPart: DayPart) {
        editing.update { it.copy(draft = it.draft.copy(dayPart = dayPart), dayPartGuessed = false) }
    }

    /** Sets or clears the due date. Tapping the day already set clears it. */
    fun setDueDate(date: LocalDate?) {
        editing.update { current ->
            val draft = current.draft
            current.copy(
                draft = draft.copy(dueDate = if (draft.dueDate == date) null else date),
                dueShiftedByLock = false,
            ).withDayPartGuess()
        }
    }

    /**
     * Replaces the labels the user chose by hand.
     *
     * Choosing a label also un-rejects it: the user has just asked for it,
     * whatever they did to the same suggestion a moment earlier.
     */
    fun setLabels(names: List<String>) =
        edit { draft ->
            draft.copy(labelNames = names, rejectedAutoLabels = draft.rejectedAutoLabels - names.toSet())
        }

    /**
     * Takes a label the title earned back off.
     *
     * The rejection travels with the write, so the server does not re-attach
     * what the user has just removed.
     */
    fun rejectAutoLabel(name: String) =
        edit { draft ->
            if (name in draft.rejectedAutoLabels) {
                draft
            } else {
                draft.copy(rejectedAutoLabels = draft.rejectedAutoLabels + name)
            }
        }

    /**
     * Files the draft into a project, or into the inbox when given `null`.
     *
     * While the focus lock is on, a draft dated today that is moved to a project
     * outside today's plan would only be refused on save. Rather than leave the
     * user facing that, the date moves on to tomorrow and the sheet says so: the
     * project was the deliberate choice, the date most likely the default.
     */
    fun chooseProject(projectLocalId: Long?) {
        val rendered = state.value
        val today = now().atZone(zone).toLocalDate()
        editing.update { current ->
            val shift =
                projectLocalId != null &&
                    rendered.todayLockActive &&
                    current.draft.dueDate == today &&
                    projectLocalId !in rendered.lockAllowedIds
            current.copy(
                // A project and a column of one are the same decision, so picking
                // a project drops whichever column was chosen before it.
                draft =
                    current.draft.copy(
                        projectLocalId = projectLocalId,
                        sectionLocalId = null,
                        dueDate = if (shift) today.plusDays(1) else current.draft.dueDate,
                    ),
                pickingProject = false,
                projectQuery = "",
                dueShiftedByLock = shift,
            ).withDayPartGuess()
        }
    }

    /** Shows or hides the list of places, clearing whatever was typed into its search box. */
    fun setPickingProject(picking: Boolean) {
        editing.update { it.copy(pickingProject = picking, projectQuery = "") }
    }

    fun setProjectQuery(query: String) {
        editing.update { it.copy(projectQuery = query) }
    }

    /**
     * Writes the draft down: one task per typed line, all of them in the same
     * place and carrying the same fields.
     *
     * A line that was created stays created. If the fifth of five fails, the four
     * before it are already in the replica and queued, so the sheet stays open
     * holding only what is left — resubmitting cannot write the first four twice.
     */
    fun submit() {
        val current = editing.value.withProjectLabels(projectLabels)
        if (current.submitting || !current.draft.canSubmit) return
        editing.value = current.copy(submitting = true)
        scope.launch {
            val draft = current.draft
            val destination = draft.destination()
            val pending = draft.tasks(zone)
            var written = 0
            try {
                for (task in pending) {
                    actions.create(destination, task)
                    written += 1
                }
            } catch (_: WriteRefused.TodayLocked) {
                stopAfter(draft, pending, written, QuickAddMessage.TODAY_LOCKED)
                return@launch
            } catch (_: WriteRefused.WeekLocked) {
                stopAfter(draft, pending, written, QuickAddMessage.WEEK_LOCKED)
                return@launch
            } catch (_: WriteRefused.ProjectLocked) {
                stopAfter(draft, pending, written, QuickAddMessage.PROJECT_LOCKED)
                return@launch
            } catch (_: WriteRefused) {
                stopAfter(draft, pending, written)
                return@launch
            } catch (failure: RuntimeException) {
                Faults.report("quickadd", "Adding a task from the capture sheet failed", failure)
                stopAfter(draft, pending, written)
                return@launch
            }
            draft.projectLocalId?.let {
                recent.remember(it)
                activity.touch(it, now().toEpochMilli())
            }
            // Only the labels picked by hand: the ones a title earned were never a choice.
            state.value.knownLabels
                .filter { it.name in draft.labelNames }
                .forEach { recentLabels.remember(it.localId) }
            editing.value = Editing()
            outgoing.emit(
                if (draft.isInbox) QuickAddMessage.ADDED_TO_INBOX else QuickAddMessage.ADDED_TO_PROJECT,
            )
        }
    }

    /** Leaves the sheet holding the lines that were not written down, and says so. */
    private suspend fun stopAfter(
        draft: QuickAddDraft,
        pending: List<NewTask>,
        written: Int,
        message: QuickAddMessage = QuickAddMessage.FAILED,
    ) {
        val remaining = pending.drop(written).joinToString("\n") { it.title }
        val before = editing.value
        editing.value =
            Editing(
                visible = true,
                draft = draft.copy(titles = remaining),
                opened = draft,
                offerTodayProjects = before.offerTodayProjects,
                labelsSettled = true,
                labelsFor = draft.projectLocalId,
                projectLabels = before.projectLabels,
            )
        outgoing.emit(message)
    }

    private fun edit(change: (QuickAddDraft) -> QuickAddDraft) {
        editing.update { it.copy(draft = change(it.draft)).withDayPartGuess() }
    }

    /**
     * Fills in the part of the day for a task headed for a project today, so the
     * user does not have to: written in the evening, it is an evening task.
     *
     * Only an empty part is filled, and only a guess is taken back — when the
     * draft stops being "a project, today" — so a choice the user made by hand
     * is never overwritten either way.
     */
    private fun Editing.withDayPartGuess(): Editing {
        val today = now().atZone(zone).toLocalDate()
        val forTodayInProject = !draft.isInbox && draft.dueDate == today
        return when {
            forTodayInProject && draft.dayPart == DayPart.NONE -> {
                val guess = schedule.nearestAt(now(), zone) ?: return this
                copy(draft = draft.copy(dayPart = guess), dayPartGuessed = true)
            }

            !forTodayInProject && dayPartGuessed ->
                copy(draft = draft.copy(dayPart = DayPart.NONE), dayPartGuessed = false)

            else -> this
        }
    }

    /**
     * Puts the destination's labels on the draft, the way the web client does:
     * the labels the previous project brought are taken off, the new project's
     * added, and whatever the user picked by hand stays. The first time, on the
     * place the sheet was opened on, they count as part of how it opened rather
     * than as something the user put there.
     */
    private fun Editing.withProjectLabels(byProject: Map<Long, List<String>>): Editing {
        val target = draft.projectLocalId
        if (labelsSettled && labelsFor == target) return this
        val incoming = target?.let { byProject[it] }.orEmpty()
        val labels = ((draft.labelNames - projectLabels.toSet()) + incoming).distinct()
        val openedHere = !labelsSettled && target == opened.projectLocalId
        return copy(
            draft = draft.copy(labelNames = labels),
            opened = if (openedHere) opened.copy(labelNames = labels) else opened,
            labelsSettled = true,
            labelsFor = target,
            projectLabels = incoming,
        )
    }

    private fun render(
        edit: Editing,
        space: QuickAddWorkspace,
        order: List<Long>,
        touched: Map<Long, Long>,
    ): QuickAddUiState {
        val query = edit.projectQuery.trim()
        val bugActive =
            space.bugLabelNames.isNotEmpty() && edit.draft.labelNames.containsAll(space.bugLabelNames)
        // A bug is filed against something written in software, so the bug shortcut
        // narrows what the sheet offers to software projects. A project already
        // chosen stays: the destination is the user's decision, not a suggestion.
        val offerable =
            if (bugActive) space.projects.filter { it.type == ProjectType.SOFTWARE } else space.projects
        val offered =
            if (query.isEmpty()) {
                offerable
            } else {
                offerable.filter { it.title.matchesSearchQuery(query) }
            }
        val leading = pickRecent(order, offered, Project::localId)
        val lifted = leading.mapTo(HashSet()) { it.localId }
        val chosen = edit.draft.projectLocalId
        val chosenProject = space.projects.firstOrNull { it.localId == chosen }
        val nowMillis = now().toEpochMilli()
        val lockActive = space.todayLockUntil?.let { it > nowMillis } == true
        val weekLockActive = WeekLock.isActive(space.weekLockUntil, nowMillis)
        val projectLockUntilMillis = chosenProject?.workLockedUntil?.takeIf { ProjectLock.isActive(it, nowMillis) }
        val projectLockUntil = projectLockUntilMillis?.let { Instant.ofEpochMilli(it).atZone(zone).toLocalDate() }
        val projectLockConflict = projectLockUntilMillis != null && !edit.draft.isInbox && edit.draft.dueDate != null
        // Everything already spoken for is kept out of the suggestions: the
        // project the draft points at, and every label already on it or already
        // rejected.
        val spokenFor = edit.draft.labelNames.toSet() + edit.draft.rejectedAutoLabels
        return QuickAddUiState(
            visible = edit.visible,
            draft = edit.draft,
            submitting = edit.submitting,
            pickingProject = edit.pickingProject,
            projectQuery = edit.projectQuery,
            recentProjects = leading,
            otherProjects = offered.filterNot { it.localId in lifted },
            suggestedProjects =
                space.appSettings.suggestedProjects(edit.draft.titles, offerable, setOfNotNull(chosen)),
            todayProjects =
                todayProjectsFor(edit, space, offerable, touched, lockActive),
            todayLockActive = lockActive,
            todayPlanIds = space.todayProjectLocalIds.toSet(),
            lockAllowedIds = lockAllowedIds(space),
            todayLockConflict = todayLockConflict(edit.draft, space),
            weekLockActive = weekLockActive,
            weekLockConflict = weekLockConflict(edit.draft, space),
            projectLockUntil = projectLockUntil,
            projectLockConflict = projectLockConflict,
            dueShiftedByLock = edit.dueShiftedByLock,
            autoLabels = space.appSettings.autoLabelNames(edit.draft.titles, space.labels, spokenFor),
            knownLabels = space.labels,
            bugLabelNames = space.bugLabelNames,
            bugActive = bugActive,
            bugButtonEnabled = space.bugButtonEnabled && space.bugLabelNames.isNotEmpty(),
            lastProject =
                order.firstNotNullOfOrNull { id -> offerable.firstOrNull { it.localId == id } }
                    ?.takeIf { it.localId != chosen },
            projectTitle = chosenProject?.title,
            holdsInput = edit.draft.holdsInput(edit.opened),
            confirmingDiscard = edit.confirmingDiscard,
        )
    }

    /**
     * Whether the Today focus lock would refuse the draft as it stands. Advisory:
     * saving stays possible and the write has the last word, exactly as on the web.
     */
    private fun todayLockConflict(
        draft: QuickAddDraft,
        space: QuickAddWorkspace,
    ): Boolean {
        val dueAt = draft.dueDate.takeUnless { draft.isInbox }?.atStartOfDay(zone)?.toInstant()?.toEpochMilli()
        return TodayLock.refuses(
            until = space.todayLockUntil,
            now = now().toEpochMilli(),
            before = null,
            after = TodayLock.Placement(draft.projectLocalId, dueAt, open = true),
            todayProjects = { lockAllowedIds(space) },
        )
    }

    /** Whether the weekly focus lock would refuse the draft as it stands. */
    private fun weekLockConflict(
        draft: QuickAddDraft,
        space: QuickAddWorkspace,
    ): Boolean {
        val dueAt = draft.dueDate.takeUnless { draft.isInbox }?.atStartOfDay(zone)?.toInstant()?.toEpochMilli()
        return WeekLock.refuses(
            until = space.weekLockUntil,
            now = now().toEpochMilli(),
            before = null,
            after = WeekLock.Placement(draft.projectLocalId, dueAt, open = true, planState = PlanState.NONE),
            weekProjects = { space.weekAllowedProjectIds },
        )
    }

    private fun todayProjectsFor(
        edit: Editing,
        space: QuickAddWorkspace,
        offerable: List<Project>,
        touched: Map<Long, Long>,
        lockActive: Boolean,
    ): List<Project> {
        val today = now().atZone(zone).toLocalDate()
        val lockedToday = lockActive && !edit.draft.isInbox && edit.draft.dueDate == today
        if (!edit.offerTodayProjects && !lockedToday) return emptyList()
        return byRecentActivity(
            space.todayProjectLocalIds.mapNotNull { id -> offerable.firstOrNull { it.localId == id } },
            touched,
            Project::localId,
        )
    }

    /** Today's plan plus every project marked as exempt from the focus lock. */
    private fun lockAllowedIds(space: QuickAddWorkspace): Set<Long> =
        space.todayProjectLocalIds.toSet() + space.projects.filter { it.todayLockExempt }.map { it.localId }

    @Suppress("TooGenericExceptionCaught")
    private suspend fun askForLabels(ask: SuggestionAsk): List<Long> {
        if (!ask.visible || ask.title.isBlank()) return emptyList()
        return try {
            labelSuggestions.suggest(
                SuggestionRequest(
                    title = ask.title,
                    projectLocalId = ask.projectLocalId,
                    surface = SuggestionSurface.CAPTURE,
                    // Some of the answer may already be on the draft; ask for enough to fill the row anyway.
                    limit = SUGGESTION_CANDIDATES,
                ),
            )
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (failure: RuntimeException) {
            Faults.report("quickadd", "Suggesting labels for a title failed", failure)
            emptyList()
        }
    }

    /**
     * Keeps out of the suggestions every label the sheet already shows another
     * way: chosen, brought by the project, earned by a title rule, or taken off.
     */
    private fun withSuggestedLabels(
        state: QuickAddUiState,
        ids: List<Long>,
    ): QuickAddUiState {
        if (ids.isEmpty() || !state.visible || state.draft.titleLines.isEmpty()) return state
        val shown = state.draft.labelNames.toSet() + state.autoLabels + state.draft.rejectedAutoLabels
        val byId = state.knownLabels.associateBy { it.localId }
        val offered =
            ids.mapNotNull { byId[it] }
                .filter { it.name !in shown }
                .take(LabelSuggestionRecipe.MAX_SUGGESTIONS)
        return state.copy(suggestedLabels = offered)
    }

    @Suppress("TooGenericExceptionCaught")
    private suspend fun askForProjects(ask: ProjectAsk): List<Long> {
        if (!ask.inbox || ask.title.isBlank()) return emptyList()
        return try {
            projectSuggestions.suggest(
                // Some of the answer may already be offered by a title rule; ask for enough to fill the row anyway.
                ProjectSuggestionRequest(title = ask.title, limit = SUGGESTION_CANDIDATES),
            )
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (failure: RuntimeException) {
            Faults.report("quickadd", "Suggesting projects for a title failed", failure)
            emptyList()
        }
    }

    /**
     * Appends the model's projects to the ones a title rule offers, each once,
     * and only while the draft is still headed for the inbox — the answer may
     * have been asked before a project was chosen.
     */
    private fun withSuggestedProjects(
        state: QuickAddUiState,
        ids: List<Long>,
    ): QuickAddUiState {
        val stillAsked = state.visible && state.draft.isInbox && state.draft.titleLines.isNotEmpty()
        if (ids.isEmpty() || !stillAsked) return state
        val shown = state.suggestedProjects.mapTo(HashSet()) { it.localId }
        val byId = offeredProjects.associateBy { it.localId }
        val offered =
            ids.mapNotNull { byId[it] }
                .filter { !state.bugActive || it.type == ProjectType.SOFTWARE }
                .filter { it.localId !in shown }
                .take(ProjectSuggestionRecipe.MAX_SUGGESTIONS)
        if (offered.isEmpty()) return state
        return state.copy(suggestedProjects = state.suggestedProjects + offered)
    }

    /** What a project suggestion is asked about: the first line, while the draft is headed for the inbox. */
    private data class ProjectAsk(
        val inbox: Boolean,
        val title: String,
    )

    /** What a label suggestion is asked about: the first line, and where it is going. */
    private data class SuggestionAsk(
        val visible: Boolean,
        val title: String,
        val projectLocalId: Long?,
    )

    /** The part of the sheet's state the user is changing, as one value. */
    private data class Editing(
        val visible: Boolean = false,
        val draft: QuickAddDraft = QuickAddDraft(),
        /** The draft as the sheet opened on it, before the user touched anything. */
        val opened: QuickAddDraft = QuickAddDraft(),
        val confirmingDiscard: Boolean = false,
        val submitting: Boolean = false,
        val pickingProject: Boolean = false,
        val projectQuery: String = "",
        /** True while the draft's part of the day is the presenter's guess rather than the user's pick. */
        val dayPartGuessed: Boolean = false,
        /** The priority the bug shortcut replaced, to be put back when it is switched off. */
        val priorityBeforeBug: Priority? = null,
        /** True when the sheet was opened from the Today screen. */
        val offerTodayProjects: Boolean = false,
        /** True when the last project chosen moved the date from today to tomorrow under the focus lock. */
        val dueShiftedByLock: Boolean = false,
        /** True once the labels of [labelsFor] have been put on the draft. */
        val labelsSettled: Boolean = false,
        /** The project whose labels are on the draft; `null` is the inbox. */
        val labelsFor: Long? = null,
        /** The labels that project brought, taken off again when the destination changes. */
        val projectLabels: List<String> = emptyList(),
    )

    private companion object {
        /**
         * How long the queries behind the picker stay open after the surface
         * stops being watched. Matches the lists', so everything on screen stops
         * observing the replica together.
         */
        const val STOP_TIMEOUT_MILLIS = 5_000L

        /** How long typing has to pause before the title is put to the model. */
        const val SUGGESTION_PAUSE_MILLIS = 300L

        const val SUGGESTION_CANDIDATES = 8

        /** The title of the project the bug shortcut files into when the request names no place. */
        const val BUG_PROJECT_TITLE = "Turboist - Android"
    }
}
