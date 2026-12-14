package ru.tinyops.turboist.nativeapp.quickadd

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.map
import ru.tinyops.turboist.core.database.dao.LabelDao
import ru.tinyops.turboist.core.database.dao.ProjectDao
import ru.tinyops.turboist.core.database.dao.SettingsDao
import ru.tinyops.turboist.core.database.dao.TaskDao
import ru.tinyops.turboist.core.database.dao.TaskViewDao
import ru.tinyops.turboist.core.database.entity.LabelRow
import ru.tinyops.turboist.core.database.entity.toDomain
import ru.tinyops.turboist.core.model.AppSettings
import ru.tinyops.turboist.core.model.Label
import ru.tinyops.turboist.core.model.Project
import ru.tinyops.turboist.core.model.ProjectStatus
import ru.tinyops.turboist.core.model.view.ViewWindows
import ru.tinyops.turboist.core.network.TurboistJson
import ru.tinyops.turboist.core.network.dto.AppSettingsDto
import ru.tinyops.turboist.core.network.dto.UserSettingsDto
import ru.tinyops.turboist.core.network.mapping.toAppSettings
import ru.tinyops.turboist.core.network.mapping.toUserSettings
import ru.tinyops.turboist.nativeapp.tasks.DayClock
import javax.inject.Inject
import javax.inject.Singleton

/**
 * Everything the capture surface offers to choose from.
 *
 * Read as one value because the three answer one question together — where can
 * this go, what can it be tagged with, and what will the installation do to it
 * on its own — and a sheet that saw them at three different instants could offer
 * a label it then failed to find.
 */
data class QuickAddWorkspace(
    val projects: List<Project> = emptyList(),
    val labels: List<Label> = emptyList(),
    val appSettings: AppSettings = AppSettings(),
    /**
     * Local ids of the projects holding today's tasks (overdue ones included), in the order
     * the Today list shows them, each once. Inbox tasks have no project and are left out.
     */
    val todayProjectLocalIds: List<Long> = emptyList(),
    /** When the Today focus lock ends, in epoch milliseconds, or `null` when none was ever turned on. */
    val todayLockUntil: Long? = null,
    /** When the weekly focus lock ends, in epoch milliseconds, or `null` when none was ever turned on. */
    val weekLockUntil: Long? = null,
    /** Projects allowed under an active weekly lock (week-planned or weekLockExempt). */
    val weekAllowedProjectIds: Set<Long> = emptySet(),
    /** The names of each project's labels, by project local id; a project with none is absent. */
    val projectLabelNames: Map<Long, List<String>> = emptyMap(),
    /** The names of the labels the bug shortcut applies, from the replicated settings; empty hides the shortcut. */
    val bugLabelNames: List<String> = emptyList(),
    /** Whether the settings ask for a dedicated bug button beside the capture button. */
    val bugButtonEnabled: Boolean = false,
)

/** The replicated user preferences capture reads. */
private data class CapturePrefs(
    val todayLockUntil: Long?,
    val weekLockUntil: Long?,
    val bugLabelIds: List<Long>,
    val bugButtonEnabled: Boolean,
)

/**
 * What the capture surface reads.
 *
 * A standing query over the replica, like every other screen: capture works with
 * no network at all, and a project created on another device appears in the
 * picker the moment it is replicated rather than when the sheet is next opened.
 */
@Singleton
class QuickAddRepository
    @Inject
    constructor(
        private val projects: ProjectDao,
        private val labels: LabelDao,
        private val settings: SettingsDao,
        private val tasks: TaskDao,
        private val views: TaskViewDao,
        private val clock: DayClock,
    ) {
        fun observeWorkspace(): Flow<QuickAddWorkspace> =
            combine(
                combine(projects.observeAll(), projects.observeLabelLinks(), ::Pair),
                labels.observeAll(),
                observeAppSettings(),
                combine(observeTodayProjectIds(), tasks.observeWeekProjectLocalIds(), ::Pair),
                observeCapturePrefs(),
            ) { (projectRows, links), labelRows, appSettings, (todayIds, weekIds), prefs ->
                val names = labelRows.associate { it.localId to it.name }
                QuickAddWorkspace(
                    projects = projectRows.map { it.toDomain() }.filter(::isOffered).sortedWith(PICKER_ORDER),
                    labels = labelRows.map(LabelRow::toDomain),
                    appSettings = appSettings,
                    todayProjectLocalIds = todayIds,
                    todayLockUntil = prefs.todayLockUntil,
                    weekLockUntil = prefs.weekLockUntil,
                    weekAllowedProjectIds = weekIds.toSet(),
                    bugLabelNames =
                        prefs.bugLabelIds.mapNotNull { id -> labelRows.firstOrNull { it.serverId == id }?.name },
                    bugButtonEnabled = prefs.bugButtonEnabled,
                    projectLabelNames =
                        links
                            .groupBy({ it.projectLocalId }, { names[it.labelLocalId] })
                            .mapValues { (_, found) -> found.filterNotNull().sorted() }
                            .filterValues { it.isNotEmpty() },
                )
            }

        /** The projects of everything on the Today list, overdue first, each once. */
        @OptIn(ExperimentalCoroutinesApi::class)
        private fun observeTodayProjectIds(): Flow<List<Long>> =
            clock.days().flatMapLatest { day ->
                val dayStart = ViewWindows.dayStart(day.atStartOfDay(clock.zone).toInstant(), clock.zone)
                combine(views.queryOverdue(dayStart, null), views.queryToday(dayStart)) { overdue, today ->
                    (overdue + today).mapNotNull { it.projectLocalId }.distinct()
                }
            }

        /** The replicated preferences capture reads; an unreadable document counts as none set. */
        private fun observeCapturePrefs(): Flow<CapturePrefs> =
            settings.observeUserSettings().map { row ->
                val payload = row?.payload ?: return@map CapturePrefs(null, null, emptyList(), false)
                runCatching { TurboistJson.decodeFromString(UserSettingsDto.serializer(), payload) }
                    .map { it.toUserSettings() }
                    .map { CapturePrefs(it.todayLockUntil, it.weekLockUntil, it.bugLabelIds, it.bugButtonEnabled) }
                    .getOrElse { CapturePrefs(null, null, emptyList(), false) }
            }

        /**
         * The installation's title rules as last replicated.
         *
         * A document this build cannot read falls back to no rules rather than
         * failing: a newer server must not be able to stop the user writing
         * something down. The cost of the fallback is that a label the rules
         * would have attached is attached by the server instead, one sync later.
         */
        private fun observeAppSettings(): Flow<AppSettings> =
            settings.observeAppSettings().map { row ->
                val payload = row?.payload ?: return@map AppSettings()
                runCatching { TurboistJson.decodeFromString(AppSettingsDto.serializer(), payload) }
                    .map { it.toAppSettings() }
                    .getOrElse { AppSettings() }
            }

        /**
         * Whether a project is somewhere new work can go.
         *
         * A finished project is not: filing into it would reopen a decision the
         * user has already made. Everything else is offered, archived projects
         * included — an archive is out of the way, not closed.
         */
        private fun isOffered(project: Project): Boolean = project.status != ProjectStatus.COMPLETED

        private companion object {
            /**
             * The order the picker lists projects in: pinned first, longest-pinned
             * of those first, then everything else by title regardless of case.
             * The same order the web client's picker uses, so the two lists read
             * the same way.
             */
            val PICKER_ORDER: Comparator<Project> =
                compareByDescending<Project> { it.isPinned }
                    .thenBy { if (it.isPinned) it.pinnedAt ?: Long.MAX_VALUE else 0L }
                    .thenBy(String.CASE_INSENSITIVE_ORDER) { it.title }
        }
    }
