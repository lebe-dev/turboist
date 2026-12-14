package ru.tinyops.turboist.nativeapp.projects.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Lock
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.SnackbarDuration
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.SnackbarResult
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.emptyFlow
import ru.tinyops.turboist.core.model.Label
import ru.tinyops.turboist.core.model.ProjectStatus
import ru.tinyops.turboist.core.model.Task
import ru.tinyops.turboist.core.model.TaskStatus
import ru.tinyops.turboist.core.model.TroikiCategory
import ru.tinyops.turboist.core.sync.write.ProjectStatusAction
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.projects.BoardColumn
import ru.tinyops.turboist.nativeapp.projects.ProjectBoardUiState
import ru.tinyops.turboist.nativeapp.projects.ProjectBoardViewModel
import ru.tinyops.turboist.nativeapp.projects.ProjectMessage
import ru.tinyops.turboist.nativeapp.tasks.DependencyAdded
import ru.tinyops.turboist.nativeapp.tasks.TaskListRow
import ru.tinyops.turboist.nativeapp.tasks.ui.CompletedToggle
import ru.tinyops.turboist.nativeapp.tasks.ui.ListPlacement
import ru.tinyops.turboist.nativeapp.tasks.ui.SubtaskDependencies
import ru.tinyops.turboist.nativeapp.tasks.ui.SubtaskDragMarks
import ru.tinyops.turboist.nativeapp.tasks.ui.SubtaskDragPanel
import ru.tinyops.turboist.nativeapp.tasks.ui.SubtaskDragState
import ru.tinyops.turboist.nativeapp.tasks.ui.TaskRow
import ru.tinyops.turboist.nativeapp.tasks.ui.subtaskDragFade
import ru.tinyops.turboist.nativeapp.tasks.ui.subtaskDragSource
import ru.tinyops.turboist.nativeapp.ui.ListRowType
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId

/** What the project board can be asked to do. */
data class ProjectBoardCallbacks(
    val onRefresh: () -> Unit,
    val onOpenTask: (Task) -> Unit,
    val onToggleComplete: (Task) -> Unit,
    val onMoveTask: (taskLocalId: Long, sectionLocalId: Long?) -> Unit,
    val onAddTask: (sectionLocalId: Long?, title: String) -> Unit,
    val onCreateSection: (String) -> Unit,
    val onRenameSection: (sectionLocalId: Long, title: String) -> Unit,
    val onDeleteSection: (sectionLocalId: Long) -> Unit,
    val onMoveSectionEarlier: (sectionLocalId: Long) -> Unit,
    val onMoveSectionLater: (sectionLocalId: Long) -> Unit,
    val onRename: (String) -> Unit,
    val onSetStatus: (ProjectStatusAction) -> Unit,
    val onTogglePin: () -> Unit,
    val onSetTroiki: (TroikiCategory?) -> Unit,
    val onSetPrivate: (Boolean) -> Unit,
    val onDelete: () -> Unit,
    /** Activates or extends an irreversible work lock on this project. */
    val onLockWork: (LocalDate) -> Unit = {},
    /** A task was dropped onto another's edge: the first now waits for the second. */
    val onMakeDependent: (draggedLocalId: Long, targetLocalId: Long) -> Unit = { _, _ -> },
    /** Takes back a wait a drop just added. */
    val onUndoDependency: (DependencyAdded) -> Unit = {},
    /** A task was dropped onto another's middle: the first is now the second's subtask. */
    val onNestUnder: (draggedLocalId: Long, targetLocalId: Long) -> Unit = { _, _ -> },
    /** A subtask was dropped onto the detach zone: it moves to the top of its column. */
    val onDetach: (taskLocalId: Long) -> Unit = {},
    /**
     * Takes one tag off a task on the board, which is what a tapped tag offers.
     * `null` leaves the tags static.
     */
    val onRemoveLabel: ((Task, Label) -> Unit)? = null,
)

/**
 * One project and its board.
 *
 * The board is drawn as a column of columns rather than side by side: a phone is
 * a tall screen, and reading a board sideways would put every column but one out
 * of sight. The project's own column leads — the work that is in the project but
 * in none of its columns — and the named columns follow in board order.
 *
 * Everything here is applied to the replica the moment it is asked for, so the
 * whole screen works with no connection. Moving a column renumbers the board the
 * way the server will renumber it, so what the user sees after a move is what
 * they will still see after the phone reconnects.
 *
 * A long press on an open task picks it up. Dropped onto the edge of another
 * task it makes the carried one wait for that one; dropped onto its middle it
 * becomes that task's subtask; a subtask dropped onto the zone at the foot of the
 * screen goes back to the top of its column. Lifting the finger without having
 * moved asks which column the task should go to instead — the board's older
 * long-press gesture, kept as a direct way to choose any column and as an
 * accessibility action because a drag never reaches anyone driving the screen
 * with an assistive reader.
 */
@Composable
fun ProjectScreen(
    state: ProjectBoardUiState,
    zone: ZoneId,
    today: LocalDate,
    messages: Flow<ProjectMessage>,
    callbacks: ProjectBoardCallbacks,
    modifier: Modifier = Modifier,
    dependencyAdded: Flow<DependencyAdded> = emptyFlow(),
) {
    val snackbars = remember { SnackbarHostState() }
    MessageHost(messages, snackbars)
    val context = LocalContext.current
    val undo = stringResource(R.string.view_undo)
    // A drop leaves no trace but a padlock, so it is confirmed in words and can be
    // taken back: a drop onto the wrong row is an easy slip.
    LaunchedEffect(dependencyAdded, undo) {
        dependencyAdded.collect { added ->
            val result =
                snackbars.showSnackbar(
                    message = context.getString(R.string.page_task_dependencyDrag_added, added.blockerTitle),
                    actionLabel = undo,
                    duration = SnackbarDuration.Short,
                )
            if (result == SnackbarResult.ActionPerformed) callbacks.onUndoDependency(added)
        }
    }

    var addingTo by remember { mutableStateOf<BoardColumn?>(null) }
    var renaming by remember { mutableStateOf<BoardColumn?>(null) }
    var deleting by remember { mutableStateOf<BoardColumn?>(null) }
    var moving by remember { mutableStateOf<Task?>(null) }
    var addingSection by remember { mutableStateOf(false) }
    var renamingProject by remember { mutableStateOf(false) }
    var deletingProject by remember { mutableStateOf(false) }
    var lockingProject by remember { mutableStateOf(false) }

    val activeLockDate =
        state.project?.workLockedUntil?.let { untilMillis ->
            Instant.ofEpochMilli(untilMillis).atZone(zone).toLocalDate().takeIf { it.isAfter(today) }
        }

    Box(modifier = modifier.fillMaxSize()) {
        val project = state.project
        when {
            state.missing ->
                EmptyMessage(
                    title = stringResource(R.string.page_project_notFound),
                    description = stringResource(R.string.page_project_emptyDescription),
                )

            project != null ->
                Column(modifier = Modifier.fillMaxSize()) {
                    ProjectHeader(
                        state = state,
                        activeLockDate = activeLockDate,
                        onRename = { renamingProject = true },
                        onAddTask = { state.columns.firstOrNull { it.sectionLocalId == null }?.let { addingTo = it } },
                        onAddSection = { addingSection = true },
                        onLockWork = { lockingProject = true },
                        onDelete = { deletingProject = true },
                        callbacks = callbacks,
                    )
                    BoardBody(
                        state = state,
                        zone = zone,
                        today = today,
                        callbacks = callbacks,
                        onAddTo = { addingTo = it },
                        onRename = { renaming = it },
                        onDelete = { deleting = it },
                        onMoveTask = { moving = it },
                    )
                }
        }
        SnackbarHost(hostState = snackbars, modifier = Modifier.align(Alignment.BottomCenter))
    }

    BoardDialogs(
        state = state,
        today = today,
        activeLockDate = activeLockDate,
        addingTo = addingTo,
        renaming = renaming,
        deleting = deleting,
        moving = moving,
        addingSection = addingSection,
        renamingProject = renamingProject,
        deletingProject = deletingProject,
        lockingProject = lockingProject,
        dismissAll = {
            addingTo = null
            renaming = null
            deleting = null
            moving = null
            addingSection = false
            renamingProject = false
            deletingProject = false
            lockingProject = false
        },
        callbacks = callbacks,
    )
}

/**
 * The same screen, driven by a view model.
 *
 * The stateless form above is the one that is exercised in tests; this is the
 * wiring the app uses, and it holds nothing of its own so the two cannot drift.
 */
@Composable
fun ProjectScreen(
    projectLocalId: Long,
    onOpenTask: (Task) -> Unit,
    onLeave: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: ProjectBoardViewModel = hiltViewModel(),
) {
    val presenter = viewModel.presenter
    val state by presenter.state.collectAsStateWithLifecycle()
    val today by viewModel.today.collectAsStateWithLifecycle()
    LaunchedEffect(projectLocalId) { viewModel.open(projectLocalId) }

    ProjectScreen(
        state = state,
        zone = viewModel.zone,
        today = today,
        messages = presenter.messages,
        dependencyAdded = presenter.dependencyAdded,
        callbacks =
            remember(presenter, onOpenTask, onLeave) {
                ProjectBoardCallbacks(
                    onRefresh = presenter::refresh,
                    onOpenTask = onOpenTask,
                    onToggleComplete = presenter::toggleComplete,
                    onMoveTask = presenter::moveTask,
                    onAddTask = presenter::addTask,
                    onCreateSection = presenter::createSection,
                    onRenameSection = presenter::renameSection,
                    onDeleteSection = presenter::deleteSection,
                    onMoveSectionEarlier = presenter::moveSectionEarlier,
                    onMoveSectionLater = presenter::moveSectionLater,
                    onRename = presenter::rename,
                    onSetStatus = presenter::setStatus,
                    onTogglePin = presenter::togglePin,
                    onSetTroiki = presenter::setTroikiCategory,
                    onSetPrivate = presenter::setPrivate,
                    // Deleting the project takes the screen with it: what it was
                    // showing no longer exists anywhere.
                    onDelete = {
                        presenter.delete()
                        onLeave()
                    },
                    onLockWork = presenter::lockWork,
                    onMakeDependent = presenter::makeDependent,
                    onUndoDependency = presenter::undoDependency,
                    onNestUnder = presenter::nestUnder,
                    onDetach = presenter::detach,
                    onRemoveLabel = presenter::removeLabel,
                )
            },
        modifier = modifier,
    )
}

/** The project itself: what it is called, where it stands, and everything that can be done to it. */
@Composable
private fun ProjectHeader(
    state: ProjectBoardUiState,
    activeLockDate: LocalDate?,
    onRename: () -> Unit,
    onAddTask: () -> Unit,
    onAddSection: () -> Unit,
    onLockWork: () -> Unit,
    onDelete: () -> Unit,
    callbacks: ProjectBoardCallbacks,
) {
    val project = state.project ?: return
    var open by remember { mutableStateOf(false) }
    // The project's name is the screen's heading; the bar above only says, in
    // small type, that this is a project.
    Row(
        modifier = Modifier.fillMaxWidth().padding(start = 16.dp, top = 4.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Icon(
            imageVector = Icons.Outlined.Folder,
            contentDescription = null,
            tint = projectTint(project.color) ?: MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.size(28.dp),
        )
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = project.title,
                style = MaterialTheme.typography.headlineMedium,
                fontWeight = FontWeight.SemiBold,
                color = MaterialTheme.colorScheme.onSurface,
            )
            val status = statusLabel(project.status)
            val note =
                listOfNotNull(
                    state.contextName,
                    status?.takeIf { project.status != ProjectStatus.OPEN }?.let { stringResource(it) },
                ).joinToString(" · ")
            if (note.isNotEmpty()) {
                Text(
                    text = note,
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            if (activeLockDate != null) {
                Row(
                    modifier = Modifier.padding(top = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Lock,
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.tertiary,
                        modifier = Modifier.size(14.dp),
                    )
                    Text(
                        text = stringResource(R.string.native_projectLock_badge, formatProjectLockDate(activeLockDate)),
                        style = MaterialTheme.typography.labelMedium,
                        color = MaterialTheme.colorScheme.tertiary,
                    )
                }
            }
        }
        Box {
            IconButton(onClick = { open = true }) {
                Icon(
                    imageVector = Icons.Filled.MoreVert,
                    contentDescription = stringResource(R.string.project_actionsAriaLabel),
                )
            }
            ProjectActionsMenu(
                expanded = open,
                state = state,
                activeLockDate = activeLockDate,
                onDismiss = { open = false },
                onRename = onRename,
                onAddTask = onAddTask,
                onAddSection = onAddSection,
                onLockWork = onLockWork,
                onDelete = onDelete,
                callbacks = callbacks,
            )
        }
    }
    HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
}

/**
 * Everything that can be done to the project.
 *
 * Which entries appear depends on where the project stands: an open project can
 * be finished, a finished one reopened, and only an open one can take a place in
 * the daily plan — the server refuses the rest, and offering an action that will
 * be refused is worse than not offering it.
 */
@Composable
private fun ProjectActionsMenu(
    expanded: Boolean,
    state: ProjectBoardUiState,
    activeLockDate: LocalDate?,
    onDismiss: () -> Unit,
    onRename: () -> Unit,
    onAddTask: () -> Unit,
    onAddSection: () -> Unit,
    onLockWork: () -> Unit,
    onDelete: () -> Unit,
    callbacks: ProjectBoardCallbacks,
) {
    val project = state.project ?: return
    DropdownMenu(expanded = expanded, onDismissRequest = onDismiss) {
        MenuItem(stringResource(R.string.dialog_project_editTitle)) {
            onDismiss()
            onRename()
        }
        MenuItem(stringResource(R.string.task_addTask)) {
            onDismiss()
            onAddTask()
        }
        MenuItem(stringResource(R.string.project_addSection)) {
            onDismiss()
            onAddSection()
        }
        MenuItem(stringResource(if (project.isPinned) R.string.project_unpin else R.string.project_pin)) {
            onDismiss()
            callbacks.onTogglePin()
        }
        MenuItem(
            stringResource(
                if (project.isPrivate) R.string.common_unmarkPrivate else R.string.common_markPrivate,
            ),
        ) {
            onDismiss()
            callbacks.onSetPrivate(!project.isPrivate)
        }
        HorizontalDivider()
        if (project.status == ProjectStatus.OPEN) {
            val lockLabelRes =
                if (activeLockDate != null) R.string.native_projectLock_extendMenu else R.string.native_projectLock_menu
            MenuItem(stringResource(lockLabelRes)) {
                onDismiss()
                onLockWork()
            }
            MenuItem(stringResource(R.string.project_complete)) {
                onDismiss()
                callbacks.onSetStatus(ProjectStatusAction.COMPLETE)
            }
            MenuItem(stringResource(R.string.project_cancel)) {
                onDismiss()
                callbacks.onSetStatus(ProjectStatusAction.CANCEL)
            }
            MenuItem(stringResource(R.string.project_archive)) {
                onDismiss()
                callbacks.onSetStatus(ProjectStatusAction.ARCHIVE)
            }
        } else {
            MenuItem(stringResource(R.string.project_reopen)) {
                onDismiss()
                callbacks.onSetStatus(ProjectStatusAction.UNCOMPLETE)
            }
            if (project.status == ProjectStatus.ARCHIVED) {
                MenuItem(stringResource(R.string.project_unarchive)) {
                    onDismiss()
                    callbacks.onSetStatus(ProjectStatusAction.UNARCHIVE)
                }
            }
        }
        HorizontalDivider()
        if (state.canJoinDailyPlan) {
            for (category in listOf(TroikiCategory.IMPORTANT, TroikiCategory.MEDIUM, TroikiCategory.REST)) {
                val name = troikiLabel(category)?.let { stringResource(it) } ?: continue
                MenuItem(stringResource(R.string.project_assignToTroiki) + ": " + name) {
                    onDismiss()
                    callbacks.onSetTroiki(category)
                }
            }
        }
        if (state.dailyPlanEnabled && project.troikiCategory != null) {
            MenuItem(stringResource(R.string.project_removeFromTroiki)) {
                onDismiss()
                callbacks.onSetTroiki(null)
            }
        }
        HorizontalDivider()
        MenuItem(stringResource(R.string.common_delete)) {
            onDismiss()
            onDelete()
        }
    }
}

@Composable
private fun MenuItem(
    text: String,
    onClick: () -> Unit,
) {
    DropdownMenuItem(text = { Text(text) }, onClick = onClick)
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun BoardBody(
    state: ProjectBoardUiState,
    zone: ZoneId,
    today: LocalDate,
    callbacks: ProjectBoardCallbacks,
    onAddTo: (BoardColumn) -> Unit,
    onRename: (BoardColumn) -> Unit,
    onDelete: (BoardColumn) -> Unit,
    onMoveTask: (Task) -> Unit,
) {
    val drag = remember { SubtaskDragState() }
    BackHandler(enabled = drag.draggedLocalId != null) { drag.reset() }
    val placement = remember { ListPlacement() }
    val listState = rememberLazyListState()
    val dependencies =
        SubtaskDependencies(
            enabled = true,
            dependencyRefusal = state::dependencyRefusal,
            nestRefusal = state::nestRefusal,
            nestNoop = state::nestNoop,
            onDependencyDrop = callbacks.onMakeDependent,
            onNestDrop = callbacks.onNestUnder,
            onDetachDrop = callbacks.onDetach,
        )
    val rows = state.columns.flatMap { it.open + it.done }
    // Which columns have their finished work unfolded; every column starts folded.
    val shownDone = remember { mutableStateMapOf<String, Boolean>() }
    PullToRefreshBox(
        isRefreshing = state.refreshing,
        onRefresh = callbacks.onRefresh,
        modifier = Modifier.fillMaxSize().onPlaced { placement.coordinates = it },
    ) {
        LazyColumn(state = listState, modifier = Modifier.fillMaxSize()) {
            for (column in state.columns) {
                // The project's own column has no heading: it is just where work
                // goes when no column was chosen, and adding to it is the project
                // menu's job.
                if (column.sectionLocalId != null) {
                    item(key = "heading-" + column.key, contentType = ListRowType.HEADING) {
                        ColumnHeading(
                            column = column,
                            onAdd = { onAddTo(column) },
                            onRename = { onRename(column) },
                            onDelete = { onDelete(column) },
                            onMoveEarlier = { column.sectionLocalId?.let(callbacks.onMoveSectionEarlier) },
                            onMoveLater = { column.sectionLocalId?.let(callbacks.onMoveSectionLater) },
                        )
                    }
                }
                if (column.isEmpty && (column.sectionLocalId != null || state.isEmpty)) {
                    item(key = "empty-" + column.key, contentType = ListRowType.NOTE) {
                        ColumnNote(stringResource(R.string.section_noTasks))
                    }
                }
                items(column.open, key = { "task-" + it.task.localId }, contentType = { ListRowType.TASK }) { row ->
                    BoardTaskRow(row, zone, today, callbacks, onMoveTask, drag, dependencies)
                }
                if (column.done.isNotEmpty()) {
                    val expanded = shownDone[column.key] == true
                    item(key = "done-" + column.key, contentType = ListRowType.TOGGLE) {
                        CompletedToggle(
                            text = stringResource(R.string.native_project_finished),
                            count = column.done.size,
                            expanded = expanded,
                            onToggle = { shownDone[column.key] = !expanded },
                        )
                    }
                    if (expanded) {
                        items(
                            column.done,
                            key = { "done-task-" + it.task.localId },
                            contentType = { ListRowType.TASK },
                        ) { row ->
                            BoardTaskRow(row, zone, today, callbacks, onMoveTask, drag, dependencies)
                        }
                    }
                }
            }
        }
        if (drag.draggedLocalId != null && !drag.parked) {
            ProjectDragScrollZone(
                drag = drag,
                listState = listState,
                modifier = Modifier.align(Alignment.BottomCenter).padding(16.dp),
            )
        }
        // The one thing a drag opens: the action panel, beside the carried row.
        SubtaskDragPanel(
            drag = drag,
            dependencies = dependencies,
            rows = rows,
            placement = placement,
            modifier = Modifier.align(Alignment.TopStart).padding(horizontal = 12.dp),
        )
    }
}

@Composable
private fun BoardTaskRow(
    row: TaskListRow,
    zone: ZoneId,
    today: LocalDate,
    callbacks: ProjectBoardCallbacks,
    onMoveTask: (Task) -> Unit,
    drag: SubtaskDragState,
    dependencies: SubtaskDependencies,
) {
    val localId = row.task.localId
    val draggable = row.task.status == TaskStatus.OPEN
    val moveLabel = stringResource(R.string.dialog_moveSection_title)
    DisposableEffect(localId) { onDispose { drag.forget(localId) } }
    Box(
        modifier =
            Modifier
                .subtaskDragSource(row, drag, dependencies, onPressWithoutDrag = { onMoveTask(row.task) })
                .subtaskDragFade(row, drag)
                .semantics {
                    customActions =
                        listOf(
                            CustomAccessibilityAction(moveLabel) {
                                onMoveTask(row.task)
                                true
                            },
                        )
                },
    ) {
        TaskRow(
            row = row,
            zone = zone,
            today = today,
            selectionMode = false,
            selected = false,
            onToggleComplete = { callbacks.onToggleComplete(row.task) },
            onOpen = {
                if (drag.draggedLocalId != null) {
                    if (localId == drag.draggedLocalId) drag.reset() else drag.selectTarget(localId)
                } else {
                    callbacks.onOpenTask(row.task)
                }
            },
            onSelectToggle = { onMoveTask(row.task) },
            // An open row's long press belongs to the drag (see subtaskDragSource),
            // which falls back to asking for a column when the finger does not move;
            // the row's own handler stays, empty, so a long hold is never read as a
            // tap. A finished row cannot be picked up, so its long press asks directly.
            onStartSelection = { if (!draggable) onMoveTask(row.task) },
            onRemoveLabel = callbacks.onRemoveLabel,
        )
        SubtaskDragMarks(row, drag, dependencies)
    }
}

/** A column heading: what it is called, how much is in it, and what can be done to it. */
@Composable
private fun ColumnHeading(
    column: BoardColumn,
    onAdd: () -> Unit,
    onRename: () -> Unit,
    onDelete: () -> Unit,
    onMoveEarlier: () -> Unit,
    onMoveLater: () -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    Row(
        modifier = Modifier.fillMaxWidth().padding(start = 12.dp, top = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Text(
            text = column.title ?: stringResource(R.string.dialog_moveSection_noSection),
            style = MaterialTheme.typography.titleSmall,
            color = MaterialTheme.colorScheme.onSurface,
        )
        Text(
            text = (column.open.size + column.done.size).toString(),
            style = MaterialTheme.typography.labelMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.weight(1f),
        )
        IconButton(onClick = onAdd) {
            Icon(
                imageVector = Icons.Filled.Add,
                contentDescription = stringResource(R.string.section_addTaskAriaLabel),
            )
        }
        if (column.sectionLocalId != null) {
            Box {
                IconButton(onClick = { open = true }) {
                    Icon(
                        imageVector = Icons.Filled.MoreVert,
                        contentDescription = stringResource(R.string.project_actionsAriaLabel),
                    )
                }
                DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
                    MenuItem(stringResource(R.string.section_renameAriaLabel)) {
                        open = false
                        onRename()
                    }
                    if (column.canMoveEarlier) {
                        MenuItem(stringResource(R.string.native_section_moveEarlier)) {
                            open = false
                            onMoveEarlier()
                        }
                    }
                    if (column.canMoveLater) {
                        MenuItem(stringResource(R.string.native_section_moveLater)) {
                            open = false
                            onMoveLater()
                        }
                    }
                    MenuItem(stringResource(R.string.section_deleteAriaLabel)) {
                        open = false
                        onDelete()
                    }
                }
            }
        }
    }
    HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
}

@Composable
private fun ColumnNote(text: String) {
    Text(
        text = text,
        style = MaterialTheme.typography.bodyMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp),
    )
}

/** Everything the board asks before it does it. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun BoardDialogs(
    state: ProjectBoardUiState,
    today: LocalDate,
    activeLockDate: LocalDate?,
    addingTo: BoardColumn?,
    renaming: BoardColumn?,
    deleting: BoardColumn?,
    moving: Task?,
    addingSection: Boolean,
    renamingProject: Boolean,
    deletingProject: Boolean,
    lockingProject: Boolean,
    dismissAll: () -> Unit,
    callbacks: ProjectBoardCallbacks,
) {
    if (addingTo != null) {
        NameDialog(
            title = stringResource(R.string.page_context_addTask),
            label = stringResource(R.string.common_title),
            initial = "",
            confirmLabel = stringResource(R.string.common_add),
            onConfirm = { title -> callbacks.onAddTask(addingTo.sectionLocalId, title) },
            onDismiss = dismissAll,
        )
    }
    if (addingSection) {
        NameDialog(
            title = stringResource(R.string.dialog_section_newTitle),
            label = stringResource(R.string.common_title),
            initial = "",
            confirmLabel = stringResource(R.string.common_create),
            onConfirm = callbacks.onCreateSection,
            onDismiss = dismissAll,
        )
    }
    if (renaming?.sectionLocalId != null) {
        NameDialog(
            title = stringResource(R.string.dialog_section_renameTitle),
            label = stringResource(R.string.common_title),
            initial = renaming.title.orEmpty(),
            confirmLabel = stringResource(R.string.common_save),
            onConfirm = { title -> callbacks.onRenameSection(renaming.sectionLocalId, title) },
            onDismiss = dismissAll,
        )
    }
    if (deleting?.sectionLocalId != null) {
        ConfirmDeleteDialog(
            title = stringResource(R.string.page_project_confirmDeleteSectionTitle),
            body = stringResource(R.string.page_project_confirmDeleteSectionDesc),
            onConfirm = { callbacks.onDeleteSection(deleting.sectionLocalId) },
            onDismiss = dismissAll,
        )
    }
    if (renamingProject && state.project != null) {
        NameDialog(
            title = stringResource(R.string.dialog_project_editTitle),
            label = stringResource(R.string.common_title),
            initial = state.project.title,
            confirmLabel = stringResource(R.string.common_save),
            onConfirm = callbacks.onRename,
            onDismiss = dismissAll,
        )
    }
    if (deletingProject) {
        ConfirmDeleteDialog(
            title = stringResource(R.string.page_project_confirmDeleteTitle),
            body = stringResource(R.string.page_project_confirmDeleteDesc),
            onConfirm = callbacks.onDelete,
            onDismiss = dismissAll,
        )
    }
    if (lockingProject && state.project != null) {
        ProjectLockDialog(
            projectTitle = state.project.title,
            today = today,
            currentLockDate = activeLockDate,
            onConfirm = callbacks.onLockWork,
            onDismiss = dismissAll,
        )
    }
    if (moving != null) {
        ModalBottomSheet(onDismissRequest = dismissAll, sheetState = rememberModalBottomSheetState()) {
            Text(
                text = stringResource(R.string.dialog_moveSection_title),
                style = MaterialTheme.typography.titleMedium,
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
            )
            for (column in state.columns) {
                val here = column.sectionLocalId == moving.sectionLocalId
                ListItem(
                    headlineContent = {
                        Text(column.title ?: stringResource(R.string.dialog_moveSection_noSection))
                    },
                    supportingContent =
                        if (here) {
                            { Text(stringResource(R.string.native_section_currentColumn)) }
                        } else {
                            null
                        },
                    modifier =
                        Modifier.clickable(enabled = !here) {
                            callbacks.onMoveTask(moving.localId, column.sectionLocalId)
                            dismissAll()
                        },
                )
            }
        }
    }
}
