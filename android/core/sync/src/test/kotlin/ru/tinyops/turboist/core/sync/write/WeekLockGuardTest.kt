package ru.tinyops.turboist.core.sync.write

import kotlinx.coroutines.test.runTest
import org.junit.Test
import ru.tinyops.turboist.core.database.sync.ReplicaEntityKind
import ru.tinyops.turboist.core.model.INBOX_ID
import ru.tinyops.turboist.core.model.PlanState
import ru.tinyops.turboist.core.model.TaskStatus
import ru.tinyops.turboist.core.model.WireTime
import ru.tinyops.turboist.core.network.Clearable
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

/**
 * The weekly focus lock, repeated on the device, and its composition with
 * [TodayLockGuardTest].
 */
class WeekLockGuardTest : WriteTest() {
    // NOW is Saturday 2024-03-09T12:34:00Z; MIDNIGHT is Sunday 00:00Z; next Monday 00:00Z is MIDNIGHT + DAY.
    private val weekEnd = MIDNIGHT + DAY
    private val thisWeek = NOW + HOUR
    private val nextWeek = weekEnd + HOUR
    private val today = NOW - 60_000

    private suspend fun givenWeekLock(until: Long = weekEnd) =
        givenUserSettings("""{"locale":"ru","weekLockUntil":"${WireTime.format(until)}"}""")

    private suspend fun givenBothLocks(
        todayUntil: Long = MIDNIGHT,
        weekUntil: Long = weekEnd,
    ) = givenUserSettings(
        """{"locale":"ru","todayLockUntil":"${WireTime.format(todayUntil)}",""" +
            """"weekLockUntil":"${WireTime.format(weekUntil)}"}""",
    )

    private suspend fun givenWeekPlannedTask(
        title: String,
        serverId: Long,
        projectLocalId: Long,
    ): Long {
        val id = givenTask(title = title, serverId = serverId, projectLocalId = projectLocalId)
        db.tasks().update(checkNotNull(db.tasks().byLocalId(id)).copy(planState = PlanState.WEEK))
        return id
    }

    private suspend fun givenFocusWeek(): Pair<Long, Long> {
        val ctx = givenContext()
        val planned = givenProject(ctx, title = "Planned", serverId = 1)
        val other = givenProject(ctx, title = "Other", serverId = 2)
        givenWeekPlannedTask(title = "Week's work", serverId = 10, projectLocalId = planned)
        givenWeekLock()
        return planned to other
    }

    // --- turning it on -------------------------------------------------------

    @Test
    fun `locking week runs until next Monday midnight and is queued once`() =
        runTest {
            val lock = SettingsWriteRepo(db, writer, ZONE)

            lock.lockWeek()

            assertEquals(weekEnd, rules.userSettings().weekLockUntil)
            assertEquals(listOf<OutboxOp>(LockWeekOp), queuedOps())
            assertEquals(ReplicaEntityKind.USER_SETTINGS, queue().single().entity)
        }

    @Test
    fun `locking week preserves other preferences and keeps an active lock`() =
        runTest {
            givenUserSettings("""{"locale":"ru","newer":{"x":1}}""")
            SettingsWriteRepo(db, writer, ZONE).lockWeek()

            val stored = assertNotNull(db.settings().userSettings()).payload
            assertTrue("\"locale\":\"ru\"" in stored)
            assertTrue("\"newer\"" in stored)

            val later = weekEnd + 3 * HOUR
            givenWeekLock(later)
            SettingsWriteRepo(db, writer, ZONE).lockWeek()
            assertEquals(later, rules.userSettings().weekLockUntil)
        }

    @Test
    fun `an expired week lock is replaced by a fresh one`() =
        runTest {
            givenWeekLock(NOW - HOUR)

            SettingsWriteRepo(db, writer, ZONE).lockWeek()

            assertEquals(weekEnd, rules.userSettings().weekLockUntil)
        }

    // --- current-week scheduling ---------------------------------------------

    @Test
    fun `scheduling in a week-planned or exempt project succeeds`() =
        runTest {
            val (planned, other) = givenFocusWeek()

            tasks.create(TaskDestination.InProject(planned), NewTask(title = "Allowed", dueAt = thisWeek))
            projects.patch(other, ProjectEdit(weekLockExempt = true))
            tasks.create(TaskDestination.InProject(other), NewTask(title = "Exempt", dueAt = thisWeek))

            assertEquals(3, db.tasks().openInProject(planned).size + db.tasks().openInProject(other).size)
        }

    @Test
    fun `scheduling in an unplanned project or inbox for this week is refused`() =
        runTest {
            val (_, other) = givenFocusWeek()

            assertFailsWith<WriteRefused.WeekLocked> {
                tasks.create(TaskDestination.InProject(other), NewTask(title = "Blocked", dueAt = thisWeek))
            }
            assertFailsWith<WriteRefused.WeekLocked> {
                tasks.create(TaskDestination.Inbox, NewTask(title = "Inbox blocked", dueAt = thisWeek))
            }
            assertTrue(queue().isEmpty())
        }

    @Test
    fun `scheduling for next week or undated succeeds in any project`() =
        runTest {
            val (_, other) = givenFocusWeek()

            tasks.create(TaskDestination.InProject(other), NewTask(title = "Next week", dueAt = nextWeek))
            tasks.create(TaskDestination.InProject(other), NewTask(title = "At boundary", dueAt = weekEnd))
            tasks.create(TaskDestination.Inbox, NewTask(title = "Undated"))

            assertEquals(3, queue().size)
        }

    @Test
    fun `rescheduling an already current-week task in the same project succeeds`() =
        runTest {
            val (_, other) = givenFocusWeek()
            val task = givenTask(title = "Existing", serverId = 20, projectLocalId = other, dueAt = thisWeek)

            tasks.patch(task, TaskEdit(dueAt = Clearable.Set(thisWeek + 60_000)))

            assertEquals(1, queue().size)
        }

    @Test
    fun `moving an already current-week task into an unplanned project is refused`() =
        runTest {
            val (planned, other) = givenFocusWeek()
            val task = givenTask(title = "Existing", serverId = 20, projectLocalId = planned, dueAt = thisWeek)

            assertFailsWith<WriteRefused.WeekLocked> {
                tasks.move(task, TaskDestination.InProject(other))
            }
            assertTrue(queue().isEmpty())
        }

    // --- week plan freeze and backlog ----------------------------------------

    @Test
    fun `adding a task to the week plan is refused while backlog remains allowed`() =
        runTest {
            val (planned, other) = givenFocusWeek()
            val task = givenTask(title = "Not in week", serverId = 20, projectLocalId = planned)

            assertFailsWith<WriteRefused.WeekLocked> {
                tasks.plan(task, PlanState.WEEK)
            }
            assertFailsWith<WriteRefused.WeekLocked> {
                tasks.patch(task, TaskEdit(planState = PlanState.WEEK))
            }
            assertFailsWith<WriteRefused.WeekLocked> {
                tasks.create(
                    TaskDestination.InProject(planned),
                    NewTask(title = "New week", planState = PlanState.WEEK),
                )
            }
            assertTrue(queue().isEmpty())

            val otherTask = givenTask(title = "For backlog", serverId = 21, projectLocalId = other)
            tasks.plan(otherTask, PlanState.BACKLOG)
            assertEquals(1, queue().size)
        }

    // --- completion ----------------------------------------------------------

    @Test
    fun `completing tasks is allowed only in week-planned or exempt projects`() =
        runTest {
            val (planned, other) = givenFocusWeek()
            val allowedTask = givenTask(title = "Allowed", serverId = 20, projectLocalId = planned)
            val blockedTask = givenTask(title = "Blocked", serverId = 21, projectLocalId = other)
            val inboxTask = givenTask(title = "Inbox", serverId = 22, inboxId = INBOX_ID)

            assertFailsWith<WriteRefused.WeekLocked> { tasks.complete(blockedTask) }
            assertFailsWith<WriteRefused.WeekLocked> { tasks.complete(inboxTask) }
            assertTrue(queue().isEmpty())

            tasks.complete(allowedTask)
            assertEquals(TaskStatus.COMPLETED, db.tasks().byLocalId(allowedTask)?.status)
        }

    @Test
    fun `bulk complete and bulk move filter out week-locked tasks`() =
        runTest {
            val (planned, other) = givenFocusWeek()
            val allowedTask = givenTask(title = "Allowed", serverId = 20, projectLocalId = planned)
            val blockedTask = givenTask(title = "Blocked", serverId = 21, projectLocalId = other)

            val completed = tasks.bulkComplete(listOf(allowedTask, blockedTask))
            assertEquals(listOf(allowedTask), completed.accepted)
            assertEquals(listOf(blockedTask), completed.weekLocked)

            val movedTask = givenTask(title = "Move me", serverId = 22, projectLocalId = planned, dueAt = thisWeek)
            val moved = tasks.bulkMove(listOf(movedTask), TaskDestination.InProject(other))
            assertTrue(moved.accepted.isEmpty())
            assertEquals(listOf(movedTask), moved.weekLocked)
        }

    // --- composition with TodayLockGuard -------------------------------------

    @Test
    fun `both locks apply simultaneously`() =
        runTest {
            val ctx = givenContext()
            val todayExemptOnly =
                givenProject(ctx, title = "TodayExempt", serverId = 1)
            projects.patch(todayExemptOnly, ProjectEdit(todayLockExempt = true))
            val weekPlannedOnly =
                givenProject(ctx, title = "WeekPlanned", serverId = 2)
            givenWeekPlannedTask(
                title = "Planned undated",
                serverId = 10,
                projectLocalId = weekPlannedOnly,
            )
            givenBothLocks()

            // Today-exempt but not week-planned/week-exempt: rejected by WeekLock.
            assertFailsWith<WriteRefused.WeekLocked> {
                tasks.create(TaskDestination.InProject(todayExemptOnly), NewTask(title = "Today", dueAt = today))
            }

            // Week-planned but not on Today and not today-exempt: rejected by TodayLock.
            assertFailsWith<WriteRefused.TodayLocked> {
                tasks.create(TaskDestination.InProject(weekPlannedOnly), NewTask(title = "Today", dueAt = today))
            }

            // Adding weekLockExempt to todayExemptOnly satisfies both locks.
            projects.patch(todayExemptOnly, ProjectEdit(weekLockExempt = true))
            tasks.create(TaskDestination.InProject(todayExemptOnly), NewTask(title = "Both ok", dueAt = today))
            assertEquals(1, db.tasks().openInProject(todayExemptOnly).size)
        }

    private companion object {
        const val HOUR: Long = 3_600_000L
        const val DAY: Long = 24 * HOUR
        val MIDNIGHT: Long = WireTime.parse("2024-03-10T00:00:00.000Z")
    }
}
