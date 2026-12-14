package ru.tinyops.turboist.core.model

/**
 * The weekly focus lock, as a rule over plain facts.
 *
 * Turned on from the Planning screen, the lock runs until the next Monday 00:00
 * and cannot be lifted early. While it runs:
 * - Adding an open task to `planState = week` is refused (week plan freeze),
 *   while moving to `backlog` or `none` remains allowed.
 * - Scheduling an open task with `dueAt < until` (current week) is allowed only
 *   if the task was already open and dated before `until` in the same project,
 *   or if its project is in [weekProjects] (projects with at least one open
 *   `planState = week` task or `weekLockExempt = true`). Inbox and projectless
 *   tasks are excluded.
 * - Completing an open task is allowed only if its project is in [weekProjects].
 */
object WeekLock {
    /** Whether a lock ending at [until] still runs at [now]. Both are epoch milliseconds. */
    fun isActive(
        until: Long?,
        now: Long,
    ): Boolean = until != null && now < until

    /**
     * Where a task stands as far as the weekly lock cares.
     *
     * @property projectLocalId `null` for the inbox or a bare context.
     */
    data class Placement(
        val projectLocalId: Long?,
        val dueAt: Long?,
        val open: Boolean,
        val planState: PlanState = PlanState.NONE,
    )

    /**
     * Whether a write that leaves a task at [after] is refused.
     *
     * [before] is the task as it was, `null` for a new one. [weekProjects] is
     * the set of projects with open `planState = week` tasks or `weekLockExempt`;
     * it is consulted lazily only when needed.
     */
    fun refuses(
        until: Long?,
        now: Long,
        before: Placement?,
        after: Placement,
        weekProjects: () -> Set<Long>,
    ): Boolean {
        if (!isActive(until, now) || until == null || !after.open) return false
        if (addsToWeekPlan(before, after)) return true
        val due = after.dueAt
        if (due == null || due >= until) return false
        return !isAllowedInCurrentWeek(before, after, until, weekProjects)
    }

    private fun addsToWeekPlan(
        before: Placement?,
        after: Placement,
    ): Boolean = after.planState == PlanState.WEEK && before?.planState != PlanState.WEEK

    private fun isAllowedInCurrentWeek(
        before: Placement?,
        after: Placement,
        until: Long,
        weekProjects: () -> Set<Long>,
    ): Boolean {
        val alreadyInCurrentWeek =
            before != null &&
                before.open &&
                before.dueAt != null &&
                before.dueAt < until &&
                before.projectLocalId == after.projectLocalId
        if (alreadyInCurrentWeek) return true
        val project = after.projectLocalId ?: return false
        return project in weekProjects()
    }

    /** Whether the lock refuses completing an open task in [projectLocalId]. */
    fun refusesCompletion(
        until: Long?,
        now: Long,
        projectLocalId: Long?,
        weekProjects: () -> Set<Long>,
    ): Boolean {
        if (!isActive(until, now)) return false
        val project = projectLocalId ?: return true
        return project !in weekProjects()
    }
}
