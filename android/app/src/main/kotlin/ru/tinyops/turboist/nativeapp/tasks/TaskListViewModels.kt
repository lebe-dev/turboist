package ru.tinyops.turboist.nativeapp.tasks

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.shareIn
import kotlinx.coroutines.flow.stateIn
import ru.tinyops.turboist.core.model.DayPart
import ru.tinyops.turboist.core.model.Task
import ru.tinyops.turboist.core.model.view.TimeWindow
import ru.tinyops.turboist.core.model.view.ViewWindows
import ru.tinyops.turboist.core.model.view.countsTowardWeekPlan
import ru.tinyops.turboist.core.model.view.weekPlanStats
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.calendar.CalendarRepository
import ru.tinyops.turboist.nativeapp.quickadd.RecentProjects
import ru.tinyops.turboist.nativeapp.sync.SyncScheduler
import java.time.DayOfWeek
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import javax.inject.Inject

/**
 * What every task list screen is, whatever query stands behind it.
 *
 * The screen reads three things from here and nothing else: the rows, the zone
 * the user's days are measured in, and which day counts as today. The last two
 * are here rather than in the presenter because they are not state the screen
 * changes — they are the frame a due date is read against, and a list left open
 * over midnight has to be handed the new one.
 */
abstract class TaskListViewModel(
    clock: DayClock,
) : ViewModel() {
    /** The zone every date on the screen is read in. */
    val zone: ZoneId = clock.zone

    /** The day the screen calls "today", and again when it turns over. */
    val today: StateFlow<LocalDate> =
        clock.days().stateIn(viewModelScope, SharingStarted.WhileSubscribed(STOP_TIMEOUT_MILLIS), clock.today())

    /** The rows, the writes and the refresh gesture. */
    abstract val presenter: TaskListPresenter

    /**
     * True on a list cut into the phases of one day, where a row can be carried
     * from one phase to another. Elsewhere a phase is not what the list is cut
     * on, and there would be nothing on screen to drop a row onto.
     */
    open val offersDayPartDrops: Boolean = false

    /** Whether a swiped row offers a copy of the task dated tomorrow. */
    open val offersDuplicateToTomorrow: Boolean = false

    /**
     * True on a list where ticking off work whose day has gone by asks which day
     * it was actually finished on. Only the day that shows late work asks, since
     * that is where the question is worth putting.
     */
    open val asksCompletionDay: Boolean = false

    protected companion object {
        /** Matches the presenter's own grace period, so both stop watching together. */
        const val STOP_TIMEOUT_MILLIS = 5_000L
    }
}

/**
 * The day the user is in, and which phase of it is happening now.
 *
 * The two travel together because a screen that re-read one without the other
 * could draw yesterday's list with today's highlight for up to a minute.
 */
private data class DayMoment(
    val dayStart: Long,
    val activePart: DayPart?,
)

/**
 * The week on screen, and the day inside it that counts as today.
 *
 * The day is kept alongside the window because a week view left open across
 * midnight must move the word "Today" onto the next heading, and the window
 * itself does not change when that happens.
 */
private data class WeekMoment(
    val dayStart: Long,
    val window: TimeWindow,
)

@OptIn(ExperimentalCoroutinesApi::class)
/**
 * Builds a screen's blocks away from the main thread, and passes on only blocks
 * that differ from the last.
 *
 * Cutting a list into phases or days, nesting subtasks and folding the calendar
 * in is real work on a long list, and it reruns on every commit the replica
 * takes — during a sync, many times a second. Done in the view model's own scope
 * it would run on the thread that draws, in the middle of whatever the user is
 * scrolling. An answer equal to the last one, which is what most of those
 * commits produce for any one screen, goes no further than the comparison.
 */
private fun <T> Flow<T>.offMainThread(): Flow<T> = distinctUntilChanged().flowOn(Dispatchers.Default)

private fun DayClock.moments(schedule: DayPartSchedule): Flow<DayMoment> =
    ticks()
        .map { DayMoment(ViewWindows.dayStart(it, zone), schedule.activeAt(it, zone)) }
        .distinctUntilChanged()

/** Today: what has slipped past its date, then the day itself, phase by phase. */
@HiltViewModel
class TodayViewModel
    @Inject
    constructor(
        repository: TaskListRepository,
        actions: TaskListActions,
        bulk: BulkTaskActions,
        recent: RecentProjects,
        sync: SyncScheduler,
        calendar: CalendarRepository,
        private val clock: DayClock,
    ) : TaskListViewModel(clock) {
        @OptIn(ExperimentalCoroutinesApi::class)
        private val sections =
            clock.moments(DayPartSchedule.Default).flatMapLatest { moment ->
                combine(
                    repository.observeOverdue(moment.dayStart),
                    repository.observeToday(moment.dayStart),
                    repository.observeCompletedToday(moment.dayStart),
                    repository.observeProjectTitles(),
                    calendar.observe(ViewWindows.day(moment.dayStart)),
                ) { overdue, today, completed, titles, events ->
                    val day = dayPartSections(today, titles, moment.activePart)
                    listOfNotNull(overdueSection(overdue, titles)) +
                        withPhaseEvents(day, events, clock.zone, DayPartSchedule.Default, moment.activePart) +
                        listOfNotNull(completedTodaySection(completed, titles))
                }
            }.offMainThread()

        @OptIn(ExperimentalCoroutinesApi::class)
        private val announcement =
            combine(
                repository.observeUserSettings(),
                clock.ticks().map { DayPartSchedule.Default.activeAt(it, clock.zone) }.distinctUntilChanged(),
            ) { settings, active -> todayAnnouncement(settings, active) }

        override val presenter =
            TaskListPresenter(
                viewModelScope,
                sections,
                actions,
                sync,
                announcement,
                calendar.cachedAsOf,
                bulk,
                repository.observeMoveOptions(),
                recent.observe(),
            )

        override val offersDayPartDrops: Boolean = true
        override val offersDuplicateToTomorrow: Boolean = true
        override val asksCompletionDay: Boolean = true
    }

/** Tomorrow: the next day, phase by phase. Nothing is overdue in the future. */
@HiltViewModel
class TomorrowViewModel
    @Inject
    constructor(
        repository: TaskListRepository,
        actions: TaskListActions,
        bulk: BulkTaskActions,
        recent: RecentProjects,
        sync: SyncScheduler,
        calendar: CalendarRepository,
        private val clock: DayClock,
    ) : TaskListViewModel(clock) {
        @OptIn(ExperimentalCoroutinesApi::class)
        private val sections =
            clock.moments(DayPartSchedule.Default).flatMapLatest { moment ->
                combine(
                    repository.observeTomorrow(moment.dayStart),
                    repository.observeProjectTitles(),
                    calendar.observe(ViewWindows.day(moment.dayStart + ViewWindows.DAY_MILLIS)),
                ) { tasks, titles, events ->
                    // Tomorrow has no phase happening yet, so no phase is
                    // highlighted: marking one would claim a time that has not
                    // arrived.
                    val blocks = dayPartSections(tasks, titles, activePart = null)
                    withPhaseEvents(blocks, events, clock.zone, DayPartSchedule.Default, activePart = null)
                }
            }.offMainThread()

        override val presenter =
            TaskListPresenter(
                viewModelScope,
                sections,
                actions,
                sync,
                calendarAsOf = calendar.cachedAsOf,
                bulk = bulk,
                moveOptions = repository.observeMoveOptions(),
                recentProjects = recent.observe(),
            )
    }

/**
 * The week, day by day.
 *
 * The list is cut on calendar days rather than on phases: a week is read as
 * "when", and the phase a task is meant for only becomes a useful division once
 * the day it belongs to is the day happening now.
 */
@HiltViewModel
class WeekViewModel
    @Inject
    constructor(
        repository: TaskListRepository,
        actions: TaskListActions,
        bulk: BulkTaskActions,
        recent: RecentProjects,
        sync: SyncScheduler,
        calendar: CalendarRepository,
        private val clock: DayClock,
    ) : TaskListViewModel(clock) {
        private val moments =
            clock.ticks()
                .map {
                    WeekMoment(
                        ViewWindows.dayStart(it, clock.zone),
                        ViewWindows.weekWithSundayLookahead(it, clock.zone),
                    )
                }
                .distinctUntilChanged()

        @OptIn(ExperimentalCoroutinesApi::class)
        private val week: Flow<List<Task>> =
            moments
                .flatMapLatest { repository.observeWeek(it.window) }
                // Read by both the day blocks and the header; one standing query feeds both.
                .shareIn(viewModelScope, SharingStarted.WhileSubscribed(STOP_TIMEOUT_MILLIS), replay = 1)

        @OptIn(ExperimentalCoroutinesApi::class)
        private val sections =
            moments
                .flatMapLatest { moment ->
                    combine(
                        week,
                        repository.observeProjectTitles(),
                        calendar.observe(moment.window),
                    ) { tasks, titles, events ->
                        val today = dayOf(moment.dayStart)
                        // On Sunday the window reaches into the following week; mark where it starts.
                        val nextMonday = today.plusDays(1).takeIf { today.dayOfWeek == DayOfWeek.SUNDAY }
                        withNextWeekDivider(
                            withTodayFolded(
                                withDayEvents(
                                    dueDaySections(tasks, titles, clock.zone, today),
                                    events,
                                    clock.zone,
                                    today,
                                ),
                            ),
                            nextMonday,
                        )
                    }
                }.offMainThread()

        /**
         * Which labels the planned week is made of. What was planned for the week
         * counts, and so do repeating tasks; a task that is here merely because a
         * single due date falls inside it says nothing about what the week was
         * planned around.
         */
        private val planStats =
            combine(
                week,
                repository.observeTroikiProjectIds(),
                repository.observeUserSettings(),
            ) { tasks, troikiProjects, settings ->
                PlanStatsHeader(
                    weekPlanStats(tasks.filter { it.countsTowardWeekPlan() }, troikiProjects),
                    showTroiki = settings.troikiEnabled,
                )
            }.offMainThread()

        /** The calendar day the week view calls "today" when it names a heading. */
        private fun dayOf(dayStart: Long) = Instant.ofEpochMilli(dayStart).atZone(clock.zone).toLocalDate()

        override val presenter =
            TaskListPresenter(
                viewModelScope,
                sections,
                actions,
                sync,
                calendarAsOf = calendar.cachedAsOf,
                bulk = bulk,
                moveOptions = repository.observeMoveOptions(),
                recentProjects = recent.observe(),
                planStats = planStats,
            )
    }

/**
 * The planning view: what is parked, and what has been committed to the week.
 *
 * Both blocks are drawn even when empty. They are the two ends of one decision,
 * and a block that vanished when its last task left would take the place the
 * user moves work *to* off the screen.
 */
@HiltViewModel
class NextWeekViewModel
    @Inject
    constructor(
        repository: TaskListRepository,
        actions: TaskListActions,
        bulk: BulkTaskActions,
        recent: RecentProjects,
        sync: SyncScheduler,
        clock: DayClock,
    ) : TaskListViewModel(clock) {
        @OptIn(ExperimentalCoroutinesApi::class)
        private val planned: Flow<List<Task>> =
            clock.ticks()
                .map { ViewWindows.week(it, clock.zone) }
                .distinctUntilChanged()
                .flatMapLatest { window -> repository.observePlannedForWeek(window) }
                // Read by both the blocks and the header; one standing query feeds both.
                .shareIn(viewModelScope, SharingStarted.WhileSubscribed(STOP_TIMEOUT_MILLIS), replay = 1)

        private val sections =
            combine(
                repository.observeBacklog(),
                planned,
                repository.observeProjectTitles(),
            ) { backlog, planned, titles ->
                listOf(
                    namedSection(
                        key = "backlog",
                        titleRes = R.string.page_nextWeek_backlogTitle,
                        tasks = backlog,
                        projectTitles = titles,
                        emptyRes = R.string.page_nextWeek_backlogEmptyDesc,
                    ),
                    namedSection(
                        key = "planned",
                        titleRes = R.string.page_nextWeek_nextWeekTitle,
                        tasks = planned,
                        projectTitles = titles,
                        emptyRes = R.string.page_nextWeek_weekEmptyDesc,
                    ),
                )
            }.offMainThread()

        /** The planned block only: what is parked in the backlog is not part of the week. */
        private val planStats =
            combine(
                planned,
                repository.observeTroikiProjectIds(),
                repository.observeUserSettings(),
            ) { tasks, troikiProjects, settings ->
                PlanStatsHeader(weekPlanStats(tasks, troikiProjects), showTroiki = settings.troikiEnabled)
            }.offMainThread()

        override val presenter =
            TaskListPresenter(
                viewModelScope,
                sections,
                actions,
                sync,
                bulk = bulk,
                moveOptions = repository.observeMoveOptions(),
                recentProjects = recent.observe(),
                planStats = planStats,
            )
    }
