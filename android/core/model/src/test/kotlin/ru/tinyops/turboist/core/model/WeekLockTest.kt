package ru.tinyops.turboist.core.model

import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** The weekly focus lock, answered from plain facts. Times are epoch milliseconds. */
class WeekLockTest {
    private val now = 1_000L
    private val until = 10_000L
    private val thisWeek = 5_000L
    private val nextWeek = 12_000L
    private val allowed = 1L
    private val other = 2L

    private fun refuses(
        before: WeekLock.Placement?,
        after: WeekLock.Placement,
        lockUntil: Long? = until,
        weekProjects: Set<Long> = setOf(allowed),
    ) = WeekLock.refuses(lockUntil, now, before, after) { weekProjects }

    private fun open(
        project: Long?,
        due: Long?,
        planState: PlanState = PlanState.NONE,
    ) = WeekLock.Placement(project, due, open = true, planState = planState)

    @Test
    fun `a lock runs until its end and not a moment longer`() {
        assertFalse(WeekLock.isActive(null, now))
        assertTrue(WeekLock.isActive(until, now))
        assertFalse(WeekLock.isActive(until, until))
        assertFalse(WeekLock.isActive(until, until + 1))
    }

    @Test
    fun `without a lock nothing is refused`() {
        assertFalse(refuses(null, open(other, thisWeek), lockUntil = null))
        assertFalse(refuses(null, open(null, thisWeek, PlanState.WEEK), lockUntil = null))
        assertFalse(refuses(null, open(other, thisWeek), lockUntil = now - 1))
    }

    @Test
    fun `scheduling in an allowed project for this week is allowed`() {
        assertFalse(refuses(null, open(allowed, thisWeek)))
    }

    @Test
    fun `scheduling in an unplanned project or inbox for this week is refused`() {
        assertTrue(refuses(null, open(other, thisWeek)))
        assertTrue(refuses(null, open(null, thisWeek)))
    }

    @Test
    fun `scheduling for next week or undated is allowed in any project`() {
        assertFalse(refuses(null, open(other, nextWeek)))
        assertFalse(refuses(null, open(other, until)))
        assertFalse(refuses(null, open(null, null)))
    }

    @Test
    fun `rescheduling an already current-week task in the same project is allowed`() {
        assertFalse(refuses(open(other, thisWeek), open(other, thisWeek + 500), weekProjects = emptySet()))
        assertFalse(refuses(open(null, thisWeek), open(null, thisWeek + 500), weekProjects = emptySet()))
    }

    @Test
    fun `moving an already current-week task to an unplanned project is refused`() {
        assertTrue(refuses(open(allowed, thisWeek), open(other, thisWeek)))
    }

    @Test
    fun `adding a task to the week plan is refused`() {
        assertTrue(refuses(null, open(allowed, null, PlanState.WEEK)))
        assertTrue(refuses(open(allowed, null, PlanState.NONE), open(allowed, null, PlanState.WEEK)))
        assertTrue(refuses(open(allowed, null, PlanState.BACKLOG), open(allowed, null, PlanState.WEEK)))
    }

    @Test
    fun `editing a task already in the week plan and planning for backlog are allowed`() {
        assertFalse(refuses(open(allowed, null, PlanState.WEEK), open(allowed, thisWeek, PlanState.WEEK)))
        assertFalse(refuses(open(other, null, PlanState.NONE), open(other, null, PlanState.BACKLOG)))
    }

    @Test
    fun `closed tasks are never refused`() {
        assertFalse(refuses(null, WeekLock.Placement(other, thisWeek, open = false, planState = PlanState.WEEK)))
    }

    @Test
    fun `completion is allowed only in allowed projects`() {
        assertFalse(WeekLock.refusesCompletion(until, now, allowed) { setOf(allowed) })
        assertTrue(WeekLock.refusesCompletion(until, now, other) { setOf(allowed) })
        assertTrue(WeekLock.refusesCompletion(until, now, null) { setOf(allowed) })
        assertFalse(WeekLock.refusesCompletion(null, now, other) { setOf(allowed) })
    }
}
