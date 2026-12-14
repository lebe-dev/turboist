package ru.tinyops.turboist.nativeapp.tasks.ui

import androidx.annotation.StringRes
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.AnchoredDraggableState
import androidx.compose.foundation.gestures.DraggableAnchors
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.anchoredDraggable
import androidx.compose.foundation.gestures.animateTo
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.ExpandLess
import androidx.compose.material.icons.filled.ExpandMore
import androidx.compose.material.icons.outlined.CopyAll
import androidx.compose.material.icons.outlined.EventAvailable
import androidx.compose.material.icons.outlined.Inventory2
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import ru.tinyops.turboist.core.model.DayPart
import ru.tinyops.turboist.core.model.Label
import ru.tinyops.turboist.core.model.PlanState
import ru.tinyops.turboist.core.model.Task
import ru.tinyops.turboist.core.model.TaskStatus
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.shell.LocalShellChrome
import ru.tinyops.turboist.nativeapp.tasks.SectionHeading
import ru.tinyops.turboist.nativeapp.tasks.TaskListRow
import ru.tinyops.turboist.nativeapp.tasks.TaskListSection
import ru.tinyops.turboist.nativeapp.tasks.TaskListUiState
import ru.tinyops.turboist.nativeapp.tasks.dueDate
import ru.tinyops.turboist.nativeapp.ui.ListRowType
import java.time.LocalDate
import java.time.ZoneId
import kotlin.math.roundToInt

/**
 * What a list says when it holds nothing at all.
 *
 * `null` where a list is built from blocks that name their own emptiness: such a
 * screen keeps its headings whatever it holds, and replacing them with one
 * message would take away the place work is moved *to*.
 */
data class EmptyListText(
    val title: String,
    val description: String,
)

/**
 * What a row can be asked to do, gathered so a screen passes one object instead
 * of six lambdas.
 *
 * The last two are about a picked set rather than a row. [selectionActions] is
 * `null` on a list wired without them, which leaves the picking gesture and the
 * count in place and takes only the buttons away.
 */
data class TaskListCallbacks(
    val onToggleComplete: (Task) -> Unit,
    val onOpen: (Task) -> Unit,
    val onPark: (Task) -> Unit,
    /** Puts a task on the given day — the swiped row's "tomorrow". */
    val onMoveToDay: (Task, LocalDate) -> Unit,
    /**
     * Copies a task onto the given day. `null` on a list that does not offer
     * "duplicate to tomorrow" among the swipe actions.
     */
    val onDuplicateToDay: ((Task, LocalDate) -> Unit)? = null,
    val onStartSelection: (Task) -> Unit,
    /** Enters selection mode with nothing picked; `null` on a list that offers no bulk actions. */
    val onBeginSelection: (() -> Unit)? = null,
    val onSelectToggle: (Task) -> Unit,
    val onClearSelection: () -> Unit,
    val onRefresh: () -> Unit,
    val onSelectAllInSection: (List<Long>) -> Unit = {},
    val selectionActions: SelectionActions? = null,
    /**
     * Moves a task to another phase of the day — a row carried onto another
     * phase. `null` on a list that is not cut into phases, which leaves its rows
     * where they are.
     */
    val onMoveToDayPart: ((Task, DayPart) -> Unit)? = null,
    /**
     * Completes a task with the moment it was actually finished. `null` on a list
     * that ticks late work off straight away; a list that offers it asks which
     * day late work was finished on before writing anything.
     */
    val onCompleteAt: ((Task, Long) -> Unit)? = null,
    /**
     * Takes one tag off a task, which is what a tapped tag on a row offers.
     * `null` on a list without a write path, which leaves its tags static.
     */
    val onRemoveLabel: ((Task, Label) -> Unit)? = null,
)

/**
 * A list of tasks, cut into the blocks the screen decided on.
 *
 * The list is a rendering of the replica and never of a response, so there is no
 * error state and no retry here: what the device knows is on screen, whether or
 * not it can reach the server at this moment. Pulling it down does not reload
 * the list — it asks the sync engine to catch up, and the rows change on their
 * own when it does.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TaskList(
    state: TaskListUiState,
    zone: ZoneId,
    today: LocalDate,
    empty: EmptyListText?,
    callbacks: TaskListCallbacks,
    modifier: Modifier = Modifier,
) {
    // While tasks are picked the toolbar owns the bottom edge, so the shell's
    // capture button and navigation bar step aside for exactly that long.
    val chrome = LocalShellChrome.current
    if (chrome != null) {
        DisposableEffect(chrome, state.selectionMode) {
            chrome.selectionActive = state.selectionMode
            onDispose { chrome.selectionActive = false }
        }
        val begin = callbacks.onBeginSelection
        DisposableEffect(chrome, begin) {
            chrome.beginSelection = begin
            onDispose { if (chrome.beginSelection === begin) chrome.beginSelection = null }
        }
    }
    val actions = callbacks.selectionActions
    val toolbarShown = state.selectionMode && actions != null
    // The blocks the user unfolded; one that starts folded stays so until tapped.
    val unfolded = remember { mutableStateMapOf<String, Boolean>() }
    // The row being carried between phases, on a list that offers that at all.
    val dragState = remember { DayPartDragState() }
    val drag = dragState.takeIf { callbacks.onMoveToDayPart != null }
    // Late work is not finished by being ticked off: the day it was actually done
    // is a question worth asking, so the tick opens that question instead.
    val completeAt = callbacks.onCompleteAt
    var pendingCompletion by remember { mutableStateOf<Task?>(null) }
    val rowCallbacks =
        remember(callbacks, zone, today) {
            if (completeAt == null) {
                callbacks
            } else {
                callbacks.copy(
                    onToggleComplete = { task ->
                        val late =
                            task.status == TaskStatus.OPEN &&
                                dueUrgency(task.dueAt, zone, today) == DueUrgency.OVERDUE
                        if (late) pendingCompletion = task else callbacks.onToggleComplete(task)
                    },
                )
            }
        }
    // Where the list sits on screen, so the island can open beside the carried row.
    // Kept as a layout handle and measured only while a row is carried: the list
    // moves on every frame the top bar collapses, and a rectangle held as state
    // would recompose the whole screen on each of them.
    val listPlacement = remember { ListPlacement() }

    Box(modifier = modifier.fillMaxSize()) {
        Column(modifier = Modifier.fillMaxSize()) {
            if (state.announcement != null) AnnouncementBanner(state.announcement, LIST_GUTTER, OUTER_CORNER)
            if (state.planStats != null) PlanStatsBar(state.planStats, LIST_GUTTER)
            // The age of the appointments, when they are stale, belongs above the
            // whole list: it qualifies every band on the screen at once, and one
            // line is less noise than the same note repeated under each heading.
            if (state.calendarAsOf != null) CalendarAsOfNote(state.calendarAsOf, zone)
            if (state.selectionMode) {
                SelectionHeader(count = state.selected.size, onClear = callbacks.onClearSelection)
            }

            PullToRefreshBox(
                isRefreshing = state.refreshing,
                onRefresh = callbacks.onRefresh,
                modifier = Modifier.fillMaxSize().onPlaced { listPlacement.coordinates = it },
            ) {
                if (state.isEmpty && empty != null) {
                    EmptyList(empty)
                    return@PullToRefreshBox
                }
                LazyColumn(
                    modifier = Modifier.fillMaxSize(),
                    contentPadding =
                        PaddingValues(
                            start = LIST_GUTTER,
                            end = LIST_GUTTER,
                            // The last row has to be able to scroll clear of
                            // whatever floats over the bottom of the list.
                            bottom = if (toolbarShown) TOOLBAR_CLEARANCE else FAB_CLEARANCE,
                        ),
                ) {
                    for (section in state.sections) {
                        val folded = section.foldedByDefault && unfolded[section.key] != true
                        // Only a phase's block takes a carried row, and only its
                        // rows can be carried. Late work is carried out of its own
                        // block into a phase, which also puts it on today.
                        val part = (section.heading as? SectionHeading.Phase)?.part
                        val carriable = part != null || section.heading is SectionHeading.Overdue
                        section.dividerRes?.let { dividerRes ->
                            item(key = "divider-" + section.key, contentType = ListRowType.DIVIDER) {
                                LabelledDivider(stringResource(dividerRes))
                            }
                        }
                        item(key = "heading-" + section.key, contentType = ListRowType.HEADING) {
                            SectionHeader(
                                section = section,
                                selectionMode = state.selectionMode,
                                onSelectAll = {
                                    callbacks.onSelectAllInSection(section.rows.map { it.task.localId })
                                },
                                folded = folded,
                                onToggleFold = { unfolded[section.key] = folded },
                                dropActive = drag.wouldLandIn(part),
                                modifier = Modifier.dayPartDropTarget("heading-" + section.key, part, drag),
                            )
                        }
                        if (folded) continue
                        if (section.events.isNotEmpty()) {
                            item(key = "events-" + section.key, contentType = ListRowType.EVENTS) {
                                Box(modifier = Modifier.dayPartDropTarget("events-" + section.key, part, drag)) {
                                    CalendarEventBand(section.events, zone)
                                }
                            }
                        }
                        if (section.rows.isEmpty() && section.emptyRes != null) {
                            item(key = "empty-" + section.key, contentType = ListRowType.NOTE) {
                                EmptySection(section.emptyRes)
                            }
                        }
                        itemsIndexed(
                            section.rows,
                            key = { _, row -> "task-" + row.task.localId },
                            contentType = { _, _ -> ListRowType.TASK },
                        ) { index, row ->
                            SwipeableTaskRow(
                                row = row,
                                zone = zone,
                                today = today,
                                selectionMode = state.selectionMode,
                                selected = row.task.localId in state.selected,
                                callbacks = rowCallbacks,
                                shape = segmentShape(index, section.rows.size),
                                part = part,
                                carriable = carriable,
                                drag = drag,
                                modifier =
                                    Modifier
                                        .dayPartDropTarget("task-" + row.task.localId, part, drag)
                                        .padding(top = if (index == 0) 0.dp else SEGMENT_GAP),
                            )
                        }
                    }
                }
                if (drag != null) {
                    DayPartDropBar(
                        drag = drag,
                        placement = listPlacement,
                        modifier = Modifier.padding(horizontal = LIST_GUTTER),
                    )
                }
            }
        }
        if (drag != null) DayPartDragTooltip(drag, listPlacement)
        if (toolbarShown && actions != null) {
            SelectionToolbar(
                count = state.selected.size,
                actions = actions,
                modifier =
                    Modifier
                        .align(Alignment.BottomCenter)
                        .padding(horizontal = 12.dp, vertical = 16.dp),
            )
        }
        val late = pendingCompletion
        if (late != null && completeAt != null) {
            OverdueCompletionDialog(
                task = late,
                today = today,
                zone = zone,
                onPick = { finishedAt ->
                    pendingCompletion = null
                    completeAt.invoke(late, finishedAt)
                },
                onDismiss = { pendingCompletion = null },
            )
        }
    }
}

/**
 * Where the list was last laid out. Plain bookkeeping rather than state: nothing
 * is drawn from it until a row is picked up, and that recomposition reads it.
 *
 * Shared with the task screen, which floats the drag panel over its own page the
 * same way a day list floats its island.
 */
internal class ListPlacement {
    var coordinates: LayoutCoordinates? = null

    fun bounds(): Rect = coordinates?.rootBounds() ?: Rect.Zero
}

/**
 * The shape of a row inside its block: the block reads as one card, so only its
 * outer corners are fully rounded and the seams between rows are barely cut.
 */
internal fun segmentShape(
    index: Int,
    count: Int,
): Shape {
    val top = if (index == 0) OUTER_CORNER else INNER_CORNER
    val bottom = if (index == count - 1) OUTER_CORNER else INNER_CORNER
    return RoundedCornerShape(topStart = top, topEnd = top, bottomStart = bottom, bottomEnd = bottom)
}

/** True while [task] can be picked up and carried to another phase of the day. */
private fun isCarriable(
    task: Task,
    carriable: Boolean,
    drag: DayPartDragState?,
    onMoveToDayPart: ((Task, DayPart) -> Unit)?,
    selectionMode: Boolean,
): Boolean = drag != null && carriable && onMoveToDayPart != null && !selectionMode && task.status == TaskStatus.OPEN

/**
 * The actions a swiped row uncovers: tomorrow, unless the task is already on
 * it; the backlog, unless it is already parked.
 */
private fun rowActions(
    task: Task,
    zone: ZoneId,
    today: LocalDate,
    callbacks: TaskListCallbacks,
): List<RowAction> =
    buildList {
        val tomorrow = today.plusDays(1)
        if (task.dueDate(zone) != tomorrow) {
            add(
                RowAction(
                    Icons.Outlined.EventAvailable,
                    R.string.common_tomorrow,
                ) { callbacks.onMoveToDay(task, tomorrow) },
            )
        }
        callbacks.onDuplicateToDay?.let { duplicate ->
            add(
                RowAction(
                    Icons.Outlined.CopyAll,
                    R.string.native_swipe_duplicateTomorrow,
                ) { duplicate(task, tomorrow) },
            )
        }
        if (task.planState != PlanState.BACKLOG) {
            add(RowAction(Icons.Outlined.Inventory2, R.string.native_swipe_backlog) { callbacks.onPark(task) })
        }
    }

/** Where a row rests after it has been swiped. */
private enum class RowSwipe { SETTLED, REVEALED }

/** One action a swiped row uncovers. */
private data class RowAction(
    val icon: ImageVector,
    @param:StringRes val labelRes: Int,
    val run: () -> Unit,
)

/**
 * A row with its swipe gesture.
 *
 * Swiping towards the start uncovers the actions behind the row — tomorrow,
 * unless the task is already on it; the backlog, unless it is already parked —
 * and the row stays open until one of them is tapped or the row is swiped or
 * tapped shut. Taking the action on the swipe itself made it far too easy to
 * park a task by accident while scrolling.
 *
 * Ticking a task off is not a swipe: it belongs to the control on the left of
 * the row and to the named actions an assistive reader is offered, so a scroll
 * cannot complete work by accident.
 *
 * The swipe does not dismiss the row: it leaves the list only if the change
 * takes it out of the query behind it, which is the honest outcome — a completed
 * task disappears from a day view and stays put on a project's.
 */
@Composable
private fun SwipeableTaskRow(
    row: TaskListRow,
    zone: ZoneId,
    today: LocalDate,
    selectionMode: Boolean,
    selected: Boolean,
    callbacks: TaskListCallbacks,
    shape: Shape,
    part: DayPart?,
    carriable: Boolean,
    drag: DayPartDragState?,
    modifier: Modifier = Modifier,
) {
    val task = row.task
    val onMoveToDayPart = callbacks.onMoveToDayPart
    // While the row can be carried, its long press belongs to the drag, which
    // starts the selection itself when the finger lifts without moving.
    val canPickUp = isCarriable(task, carriable, drag, onMoveToDayPart, selectionMode)
    val scope = rememberCoroutineScope()
    val density = LocalDensity.current
    val swipe = remember { AnchoredDraggableState(RowSwipe.SETTLED) }
    val close: () -> Unit = { scope.launch { swipe.animateTo(RowSwipe.SETTLED) } }
    val actions = rowActions(task, zone, today, callbacks)
    // Carrying the row is out of reach of an assistive reader, so each other
    // phase is offered as a named action instead.
    val phaseMoves = if (canPickUp) DROP_DAY_PARTS.filter { it != part } else emptyList()
    val panelWidth = ACTION_WIDTH * actions.size
    val revealing by remember { derivedStateOf { swipe.offset.let { !it.isNaN() && it < 0f } } }

    // Picking starts with every row shut: an open one would hold actions that
    // are not what a tap means any more.
    if (selectionMode) {
        LaunchedEffect(Unit) { swipe.animateTo(RowSwipe.SETTLED) }
    }

    // The swipes are unreachable to anyone driving the screen with an assistive
    // reader, so the same actions are offered as named actions on the row. The
    // names are worked out only when an assistive service asks for them: a row
    // scrolled into view would otherwise format a sentence per phase of the day
    // on the frame it appears, for a reader that is usually not there.
    val resources = LocalResources.current
    Box(
        modifier =
            modifier
                .dayPartDragSource(
                    task = task,
                    part = part,
                    drag = drag,
                    enabled = canPickUp,
                    onPressWithoutDrag = { callbacks.onStartSelection(task) },
                    onDrop = { carried, target -> onMoveToDayPart?.invoke(carried, target) },
                ).dayPartDragFade(task, drag)
                .clip(shape)
                .onSizeChanged {
                    val panel = with(density) { panelWidth.toPx() }
                    swipe.updateAnchors(
                        DraggableAnchors {
                            RowSwipe.SETTLED at 0f
                            RowSwipe.REVEALED at -panel
                        },
                    )
                }.semantics {
                    customActions =
                        listOf(
                            CustomAccessibilityAction(resources.getString(R.string.task_markComplete)) {
                                callbacks.onToggleComplete(task)
                                true
                            },
                        ) +
                        actions.map { action ->
                            CustomAccessibilityAction(resources.getString(action.labelRes)) {
                                action.run()
                                true
                            }
                        } +
                        phaseMoves.map { target ->
                            val label =
                                resources.getString(
                                    R.string.native_dayPartDrag_willMove,
                                    resources.getString(dayPartLabel(target)),
                                )
                            CustomAccessibilityAction(label) {
                                onMoveToDayPart?.invoke(task, target)
                                true
                            }
                        }
                },
    ) {
        if (revealing) {
            RowActionPanel(
                actions = actions,
                onAction = { action ->
                    close()
                    action.run()
                },
                modifier = Modifier.matchParentSize(),
            )
        }
        TaskRow(
            row = row,
            zone = zone,
            today = today,
            selectionMode = selectionMode,
            selected = selected,
            onToggleComplete = { callbacks.onToggleComplete(task) },
            // A tap on an open row shuts it: opening the task from under the
            // actions would leave them hanging there on the way back.
            onOpen = { if (swipe.currentValue == RowSwipe.SETTLED) callbacks.onOpen(task) else close() },
            onSelectToggle = { callbacks.onSelectToggle(task) },
            onStartSelection = { if (!canPickUp) callbacks.onStartSelection(task) },
            onRemoveLabel = callbacks.onRemoveLabel,
            modifier =
                Modifier
                    .offset { IntOffset(swipe.offset.takeUnless { it.isNaN() }?.roundToInt() ?: 0, 0) }
                    .anchoredDraggable(swipe, Orientation.Horizontal, enabled = !selectionMode)
                    .background(MaterialTheme.colorScheme.surfaceContainerLow),
        )
    }
}

/**
 * The actions a row uncovers when it is swiped towards the start, each named under its icon.
 */
@Composable
private fun RowActionPanel(
    actions: List<RowAction>,
    onAction: (RowAction) -> Unit,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier = modifier.background(MaterialTheme.colorScheme.surfaceContainerHigh),
        horizontalArrangement = Arrangement.End,
    ) {
        for (action in actions) {
            Column(
                modifier =
                    Modifier
                        .width(ACTION_WIDTH)
                        .fillMaxHeight()
                        .clickable { onAction(action) }
                        .padding(horizontal = 4.dp, vertical = 8.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.Center,
            ) {
                Icon(
                    imageVector = action.icon,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Text(
                    text = stringResource(action.labelRes),
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                    maxLines = 2,
                    modifier = Modifier.padding(top = 4.dp),
                )
            }
        }
    }
}

/** A rule across the list with a name on it, marking where a new stretch of the list begins. */
@Composable
private fun LabelledDivider(label: String) {
    Column(modifier = Modifier.fillMaxWidth().padding(top = 24.dp)) {
        HorizontalDivider()
        Text(
            text = label,
            style = MaterialTheme.typography.labelLarge,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(start = 8.dp, top = 8.dp),
        )
    }
}

/**
 * The heading above a block, or nothing at all for a list that has no blocks.
 *
 * While tasks are being picked the heading also offers the whole block at once.
 * Picking twenty rows one at a time is the gesture selection mode exists to
 * avoid, and the heading is the only place on screen that knows which rows make
 * up a block.
 */
@Composable
private fun SectionHeader(
    section: TaskListSection,
    modifier: Modifier = Modifier,
    selectionMode: Boolean = false,
    onSelectAll: () -> Unit = {},
    folded: Boolean = false,
    onToggleFold: () -> Unit = {},
    dropActive: Boolean = false,
) {
    val heading = section.heading
    if (heading is SectionHeading.None) {
        if (selectionMode && section.rows.isNotEmpty()) SelectAllRow(onSelectAll)
        return
    }
    val overdue = heading is SectionHeading.Overdue
    val emphasised = heading is SectionHeading.Phase && heading.active
    Row(
        modifier =
            modifier
                .fillMaxWidth()
                .dropHighlight(dropActive)
                .then(
                    if (section.foldedByDefault) {
                        Modifier.clickable(role = Role.Button, onClick = onToggleFold)
                    } else {
                        Modifier
                    },
                ).padding(start = 8.dp, end = 0.dp, top = 20.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(
            text = headingText(heading),
            style = MaterialTheme.typography.titleSmall,
            fontWeight = FontWeight.SemiBold,
            color =
                when {
                    overdue -> MaterialTheme.colorScheme.error
                    emphasised -> MaterialTheme.colorScheme.primary
                    else -> MaterialTheme.colorScheme.onSurfaceVariant
                },
        )
        if (heading is SectionHeading.Phase) {
            // The parts of a day are headed by their name alone: on the day
            // views a number beside each of them was noise, not information.
            Spacer(modifier = Modifier.weight(1f))
        } else {
            Text(
                // Everything the block holds, appointments included: the number
                // answers "how much is in here", and a heading with two meetings
                // under it must not read as a zero.
                text = (section.rows.size + section.events.size).toString(),
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.weight(1f),
            )
        }
        if (selectionMode && section.rows.isNotEmpty()) {
            TextButton(onClick = onSelectAll) { Text(stringResource(R.string.selection_bar_selectAll)) }
        }
        if (section.foldedByDefault) {
            Icon(
                imageVector = if (folded) Icons.Filled.ExpandMore else Icons.Filled.ExpandLess,
                contentDescription = null,
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(end = 8.dp).size(20.dp),
            )
        }
    }
}

/** The whole-block gesture on a list whose blocks carry no heading of their own. */
@Composable
private fun SelectAllRow(onSelectAll: () -> Unit) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.End,
    ) {
        TextButton(onClick = onSelectAll) { Text(stringResource(R.string.selection_bar_selectAll)) }
    }
}

/** Lights the heading of the phase a carried row would land in, the way the drop bar lights it. */
@Composable
private fun Modifier.dropHighlight(active: Boolean): Modifier =
    if (active) {
        clip(RoundedCornerShape(OUTER_CORNER)).background(MaterialTheme.colorScheme.secondaryContainer)
    } else {
        this
    }

@Composable
private fun headingText(heading: SectionHeading): String =
    when (heading) {
        is SectionHeading.None -> ""
        is SectionHeading.Overdue -> stringResource(R.string.page_today_overdueTitle)
        is SectionHeading.Phase -> stringResource(dayPartLabel(heading.part))
        is SectionHeading.Day -> dayHeadingLabel(heading.day, heading.relative)
        is SectionHeading.Named -> stringResource(heading.titleRes)
    }

/**
 * The wording for a phase of the day. A phase this build does not recognise
 * reads as "any time", which is where the grouping already put its tasks.
 *
 * Shared with the screens that let a phase be chosen, so a heading and a picker
 * cannot end up calling the same phase two different things.
 */
fun dayPartLabel(part: DayPart): Int =
    when (part) {
        DayPart.MORNING -> R.string.task_dayPart_morning
        DayPart.AFTERNOON -> R.string.task_dayPart_afternoon
        DayPart.EVENING -> R.string.task_dayPart_evening
        DayPart.NONE, DayPart.UNKNOWN -> R.string.task_dayPart_anytime
    }

/**
 * What a list says when it holds nothing.
 *
 * Phrased as a state of the work rather than as a failure, because on a device
 * that reads its own replica an empty list means there is nothing to do — not
 * that something went wrong fetching it.
 */
@Composable
internal fun EmptyList(empty: EmptyListText) {
    Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            modifier = Modifier.padding(32.dp),
        ) {
            Text(
                text = empty.title,
                style = MaterialTheme.typography.titleMedium,
                color = MaterialTheme.colorScheme.onSurface,
                textAlign = TextAlign.Center,
            )
            Text(
                text = empty.description,
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                textAlign = TextAlign.Center,
                modifier = Modifier.padding(top = 8.dp),
            )
        }
    }
}

/** What a block of a list says while it is waiting for its first row. */
@Composable
private fun EmptySection(
    @StringRes textRes: Int,
) {
    Text(
        text = stringResource(textRes),
        style = MaterialTheme.typography.bodyMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 12.dp),
    )
}

/** How far the cards of a list sit in from the screen's edges. */
private val LIST_GUTTER = 12.dp

/** The corner a block of rows is rounded with on the outside. */
private val OUTER_CORNER = 20.dp

/** The corner cut into the seam between two rows of one block. */
private val INNER_CORNER = 4.dp

/** The gap between two rows of one block. */
private val SEGMENT_GAP = 2.dp

/** Room under the last row for the capture button to float over nothing. */
private val FAB_CLEARANCE = 96.dp

/** The width of one action a swiped row uncovers. */
private val ACTION_WIDTH = 76.dp

/** Room under the last row for the selection toolbar. */
private val TOOLBAR_CLEARANCE = 112.dp
