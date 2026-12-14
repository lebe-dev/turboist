package ru.tinyops.turboist.core.sync.write

import kotlinx.coroutines.test.runTest
import org.junit.Test
import ru.tinyops.turboist.core.database.sync.ReplicaEntityKind
import ru.tinyops.turboist.core.model.PlanState
import ru.tinyops.turboist.core.model.ProjectLock
import ru.tinyops.turboist.core.model.ProjectStatus
import ru.tinyops.turboist.core.model.TaskStatus
import ru.tinyops.turboist.core.model.WireTime
import ru.tinyops.turboist.core.network.Clearable
import java.time.LocalDate
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * Per-project work lock rules enforced locally on the replica.
 */
class ProjectLockGuardTest : WriteTest() {
    // NOW is Saturday 2024-03-09T12:34:00Z.
    private val unlockDate: LocalDate = LocalDate.of(2024, 3, 20)
    private val unlockMillis: Long = ProjectLock.untilMillis(unlockDate, ZONE)
    private val afterUnlock: Long = unlockMillis + DAY

    private suspend fun givenLockedProject(until: Long = unlockMillis): Pair<Long, Long> {
        val ctx = givenContext()
        val locked = givenProject(ctx, title = "Locked", serverId = 1)
        val open = givenProject(ctx, title = "Open", serverId = 2)
        db.projects().update(checkNotNull(db.projects().byLocalId(locked)).copy(workLockedUntil = until))
        return locked to open
    }

    // --- lock activation, bounds, and irreversibility ------------------------

    @Test
    fun `locking an open project persists workLockedUntil and queues LockProjectOp`() =
        runTest {
            val ctx = givenContext()
            val project = givenProject(ctx, title = "Focus", serverId = 1)

            projects.lockWork(project, unlockDate)

            assertEquals(unlockMillis, db.projects().byLocalId(project)?.workLockedUntil)
            assertEquals(listOf<OutboxOp>(LockProjectOp(project, "2024-03-20")), queuedOps())
            assertEquals(ReplicaEntityKind.PROJECT, queue().single().entity)
        }

    @Test
    fun `locking refuses past dates, dates over one month, and non-open projects`() =
        runTest {
            val ctx = givenContext()
            val project = givenProject(ctx, title = "Focus", serverId = 1)

            assertFailsWith<WriteRefused.Invalid> {
                projects.lockWork(project, LocalDate.of(2024, 3, 9))
            }
            assertFailsWith<WriteRefused.Invalid> {
                projects.lockWork(project, LocalDate.of(2024, 4, 10))
            }
            // Exact 1 calendar month boundary is allowed.
            projects.lockWork(project, LocalDate.of(2024, 4, 9))
            assertEquals(
                ProjectLock.untilMillis(LocalDate.of(2024, 4, 9), ZONE),
                db.projects().byLocalId(project)?.workLockedUntil,
            )

            val archived = givenProject(ctx, title = "Archived", serverId = 2)
            db.projects().update(
                checkNotNull(db.projects().byLocalId(archived)).copy(status = ProjectStatus.ARCHIVED),
            )
            assertFailsWith<WriteRefused.Invalid> {
                projects.lockWork(archived, unlockDate)
            }
        }

    @Test
    fun `active lock cannot be shortened or kept equal, but can be extended within one month`() =
        runTest {
            val (locked, _) = givenLockedProject()

            assertFailsWith<WriteRefused.Invalid> {
                projects.lockWork(locked, LocalDate.of(2024, 3, 15))
            }
            assertFailsWith<WriteRefused.Invalid> {
                projects.lockWork(locked, unlockDate)
            }

            val extended = LocalDate.of(2024, 4, 1)
            projects.lockWork(locked, extended)
            assertEquals(
                ProjectLock.untilMillis(extended, ZONE),
                db.projects().byLocalId(locked)?.workLockedUntil,
            )
        }

    // --- date scheduling restrictions ----------------------------------------

    @Test
    fun `creating a dated task in a locked project is refused regardless of date`() =
        runTest {
            val (locked, _) = givenLockedProject()

            assertFailsWith<WriteRefused.ProjectLocked> {
                tasks.create(TaskDestination.InProject(locked), NewTask(title = "Today", dueAt = NOW))
            }
            assertFailsWith<WriteRefused.ProjectLocked> {
                tasks.create(TaskDestination.InProject(locked), NewTask(title = "Future", dueAt = afterUnlock))
            }
            // Undated task capture remains allowed.
            val undated = tasks.create(TaskDestination.InProject(locked), NewTask(title = "Idea"))
            assertEquals("Idea", db.tasks().byLocalId(undated.entityLocalId)?.title)
        }

    @Test
    fun `patching dueAt is refused, while editing non-date fields and clearing dueAt succeed`() =
        runTest {
            val (locked, _) = givenLockedProject()
            val undated = givenTask(title = "Undated", serverId = 10, projectLocalId = locked)
            val dated = givenTask(title = "Dated", serverId = 11, projectLocalId = locked, dueAt = NOW + HOUR)

            assertFailsWith<WriteRefused.ProjectLocked> {
                tasks.patch(undated, TaskEdit(dueAt = Clearable.Set(afterUnlock)))
            }
            assertFailsWith<WriteRefused.ProjectLocked> {
                tasks.patch(dated, TaskEdit(dueAt = Clearable.Set(afterUnlock)))
            }

            // Editing non-date fields on an already-dated task without touching dueAt succeeds.
            tasks.patch(dated, TaskEdit(title = "Renamed"))
            assertEquals("Renamed", db.tasks().byLocalId(dated)?.title)
            assertEquals(NOW + HOUR, db.tasks().byLocalId(dated)?.dueAt)

            // Clearing dueAt succeeds.
            tasks.patch(dated, TaskEdit(dueAt = Clearable.Clear))
            assertNull(db.tasks().byLocalId(dated)?.dueAt)
        }

    @Test
    fun `moving a dated task into a locked project is refused, while moving undated in or dated out succeeds`() =
        runTest {
            val (locked, open) = givenLockedProject()
            val openDated = givenTask(title = "Open dated", serverId = 10, projectLocalId = open, dueAt = afterUnlock)
            val openUndated = givenTask(title = "Open undated", serverId = 11, projectLocalId = open)
            val lockedDated = givenTask(title = "Locked dated", serverId = 12, projectLocalId = locked, dueAt = NOW)

            assertFailsWith<WriteRefused.ProjectLocked> {
                tasks.move(openDated, TaskDestination.InProject(locked))
            }

            tasks.move(openUndated, TaskDestination.InProject(locked))
            assertEquals(locked, db.tasks().byLocalId(openUndated)?.projectLocalId)

            tasks.move(lockedDated, TaskDestination.InProject(open))
            assertEquals(open, db.tasks().byLocalId(lockedDated)?.projectLocalId)
        }

    @Test
    fun `reopening a dated task in a locked project is refused while undated succeeds`() =
        runTest {
            val (locked, _) = givenLockedProject()
            val datedDone = givenTask(title = "Done dated", serverId = 10, projectLocalId = locked, dueAt = NOW)
            val undatedDone = givenTask(title = "Done undated", serverId = 11, projectLocalId = locked)
            db.tasks().update(checkNotNull(db.tasks().byLocalId(datedDone)).copy(status = TaskStatus.COMPLETED))
            db.tasks().update(checkNotNull(db.tasks().byLocalId(undatedDone)).copy(status = TaskStatus.COMPLETED))

            assertFailsWith<WriteRefused.ProjectLocked> {
                tasks.uncomplete(datedDone)
            }

            tasks.uncomplete(undatedDone)
            assertEquals(TaskStatus.OPEN, db.tasks().byLocalId(undatedDone)?.status)
        }

    // --- week plan and completion restrictions -------------------------------

    @Test
    fun `week planning is refused while backlog and none succeed`() =
        runTest {
            val (locked, _) = givenLockedProject()
            val task = givenTask(title = "Task", serverId = 10, projectLocalId = locked)

            assertFailsWith<WriteRefused.ProjectLocked> {
                tasks.plan(task, PlanState.WEEK)
            }
            assertFailsWith<WriteRefused.ProjectLocked> {
                tasks.create(TaskDestination.InProject(locked), NewTask(title = "Week", planState = PlanState.WEEK))
            }

            tasks.plan(task, PlanState.BACKLOG)
            assertEquals(PlanState.BACKLOG, db.tasks().byLocalId(task)?.planState)
            tasks.plan(task, PlanState.NONE)
            assertEquals(PlanState.NONE, db.tasks().byLocalId(task)?.planState)
        }

    @Test
    fun `completing a task in a locked project is refused while cancelling and deleting succeed`() =
        runTest {
            val (locked, _) = givenLockedProject()
            val t1 = givenTask(title = "One", serverId = 10, projectLocalId = locked)
            val t2 = givenTask(title = "Two", serverId = 11, projectLocalId = locked)

            assertFailsWith<WriteRefused.ProjectLocked> {
                tasks.complete(t1)
            }

            tasks.cancel(t1)
            assertEquals(TaskStatus.CANCELLED, db.tasks().byLocalId(t1)?.status)

            tasks.delete(t2)
            assertNull(db.tasks().byLocalId(t2))
        }

    // --- composition with Today and Week locks -------------------------------

    @Test
    fun `project work lock overrides todayLockExempt and weekLockExempt`() =
        runTest {
            val (locked, _) = givenLockedProject()
            projects.patch(locked, ProjectEdit(todayLockExempt = true, weekLockExempt = true))
            givenUserSettings(
                """{"locale":"en","todayLockUntil":"${WireTime.format(MIDNIGHT)}",""" +
                    """"weekLockUntil":"${WireTime.format(MIDNIGHT + DAY)}"}""",
            )
            val task = givenTask(title = "Exempt task", serverId = 10, projectLocalId = locked)

            assertFailsWith<WriteRefused.ProjectLocked> {
                tasks.create(TaskDestination.InProject(locked), NewTask(title = "Today", dueAt = NOW))
            }
            assertFailsWith<WriteRefused.ProjectLocked> {
                tasks.plan(task, PlanState.WEEK)
            }
            assertFailsWith<WriteRefused.ProjectLocked> {
                tasks.complete(task)
            }
        }

    @Test
    fun `expired project work lock allows scheduling and completion`() =
        runTest {
            val (expired, _) = givenLockedProject(until = NOW - HOUR)
            val created = tasks.create(TaskDestination.InProject(expired), NewTask(title = "Now", dueAt = NOW))
            tasks.plan(created.entityLocalId, PlanState.WEEK)
            tasks.complete(created.entityLocalId)

            assertTrue(db.tasks().byLocalId(created.entityLocalId)?.status == TaskStatus.COMPLETED)
        }

    private companion object {
        const val HOUR: Long = 3_600_000L
        const val DAY: Long = 24 * HOUR
        val MIDNIGHT: Long = WireTime.parse("2024-03-10T00:00:00.000Z")
    }
}
