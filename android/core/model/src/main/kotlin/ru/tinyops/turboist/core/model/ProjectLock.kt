package ru.tinyops.turboist.core.model

import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId

/**
 * Per-project irreversible work lock rules.
 *
 * While a project work lock is active (`now < until`), tasks in that project
 * cannot be assigned or rescheduled to any due date, cannot be added to the
 * week plan, and cannot be completed. Undated task creation, editing non-date
 * fields, clearing due dates, backlog planning, cancelling, deleting, and
 * moving tasks out remain allowed.
 */
object ProjectLock {
    /** Whether a lock ending at [until] is still active at [now]. Both are epoch milliseconds. */
    fun isActive(
        until: Long?,
        now: Long,
    ): Boolean = until != null && now < until

    /** Where a task stands as far as the project work lock cares. */
    data class Placement(
        val projectLocalId: Long?,
        val dueAt: Long?,
        val open: Boolean,
        val planState: PlanState = PlanState.NONE,
    )

    /**
     * Whether a write that leaves a task at [after] is refused by [until] on
     * [after]'s project.
     *
     * [before] is the task as it stood before the write (`null` for a new task).
     */
    fun refuses(
        until: Long?,
        now: Long,
        before: Placement?,
        after: Placement,
    ): Boolean {
        if (!isActive(until, now) || !after.open || after.projectLocalId == null) return false
        val sameProject = before != null && before.projectLocalId == after.projectLocalId
        if (after.planState == PlanState.WEEK && (!sameProject || before.planState != PlanState.WEEK)) {
            return true
        }
        if (after.dueAt != null) {
            val keepsExistingDate =
                sameProject &&
                    before.open &&
                    before.dueAt == after.dueAt
            if (!keepsExistingDate) return true
        }
        return false
    }

    /** Whether the project work lock refuses completing a task with [open] status. */
    fun refusesCompletion(
        until: Long?,
        now: Long,
        open: Boolean,
    ): Boolean = open && isActive(until, now)

    /** Maximum selectable unlock date (one calendar month from [now] in [zone]). */
    fun maxLockDate(
        now: Long,
        zone: ZoneId,
    ): LocalDate = Instant.ofEpochMilli(now).atZone(zone).toLocalDate().plusMonths(1)

    /** Start-of-day instant in epoch milliseconds for [date] in [zone]. */
    fun untilMillis(
        date: LocalDate,
        zone: ZoneId,
    ): Long = date.atStartOfDay(zone).toInstant().toEpochMilli()

    /**
     * Whether [date] is a valid unlock date at [now] in [zone] given an optional
     * existing lock [currentUntil].
     */
    fun isValidLockDate(
        date: LocalDate,
        now: Long,
        currentUntil: Long?,
        zone: ZoneId,
    ): Boolean {
        val candidate = untilMillis(date, zone)
        val maxUntil = untilMillis(maxLockDate(now, zone), zone)
        if (candidate <= now || candidate > maxUntil) return false
        if (isActive(currentUntil, now) && currentUntil != null && candidate <= currentUntil) return false
        return true
    }
}
