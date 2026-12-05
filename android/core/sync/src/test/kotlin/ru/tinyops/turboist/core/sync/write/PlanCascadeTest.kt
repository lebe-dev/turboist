package ru.tinyops.turboist.core.sync.write

import kotlinx.coroutines.test.runTest
import org.junit.Test
import ru.tinyops.turboist.core.database.entity.TaskRow
import ru.tinyops.turboist.core.model.INBOX_ID
import ru.tinyops.turboist.core.model.PlanState
import ru.tinyops.turboist.core.model.TaskStatus
import ru.tinyops.turboist.core.network.Clearable
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull

/**
 * Planning a task plans the work inside it.
 *
 * Both decisions carry downwards, at any depth, and the device applies them
 * itself: a subtask left in yesterday's plan until the queue drained would
 * contradict, on screen, the choice the user just made.
 *
 * The two cascades differ in one deliberate way. Parking clears the day a task
 * was scheduled for, because a parked task has no day at all; committing to the
 * week keeps it, because a subtask scheduled for a concrete day inside that week
 * is still valid planning.
 */
class PlanCascadeTest : WriteTest() {
    @Test
    fun `parking a task parks the work under it and clears its day`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = givenTask(title = "Release", serverId = 11, projectLocalId = projectLocalId)
            val child = scheduled("Tag it", parent, projectLocalId)
            val grandchild = scheduled("Sign the tag", child, projectLocalId)

            tasks.plan(parent, PlanState.BACKLOG)

            for (localId in listOf(parent, child, grandchild)) {
                val row = assertNotNull(db.tasks().byLocalId(localId))
                assertEquals(PlanState.BACKLOG, row.planState)
                assertNull(row.dueAt, "a parked task has no day")
                assertEquals(false, row.dueHasTime)
            }
        }

    @Test
    fun `committing a task to the week keeps the days its subtasks are scheduled for`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = givenTask(title = "Release", serverId = 11, projectLocalId = projectLocalId)
            val child = scheduled("Tag it", parent, projectLocalId)

            tasks.plan(parent, PlanState.WEEK)

            val row = assertNotNull(db.tasks().byLocalId(child))
            assertEquals(PlanState.WEEK, row.planState)
            assertEquals(NOW, row.dueAt, "a day inside the week is still valid planning")
        }

    @Test
    fun `a cascade leaves finished work and the inbox alone`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = givenTask(title = "Release", serverId = 11, projectLocalId = projectLocalId)
            val done =
                db.tasks().insert(
                    TaskRow(
                        serverId = 12,
                        title = "Already done",
                        projectLocalId = projectLocalId,
                        parentLocalId = parent,
                        status = TaskStatus.COMPLETED,
                        completedAt = NOW,
                        createdAt = NOW,
                        updatedAt = NOW,
                    ),
                )
            val captured =
                db.tasks().insert(
                    TaskRow(
                        serverId = 13,
                        title = "Still in the inbox",
                        inboxId = INBOX_ID,
                        parentLocalId = parent,
                        createdAt = NOW,
                        updatedAt = NOW,
                    ),
                )

            tasks.plan(parent, PlanState.BACKLOG)

            assertEquals(
                PlanState.NONE,
                assertNotNull(db.tasks().byLocalId(done)).planState,
                "finished work is history, not something to re-plan",
            )
            assertEquals(
                PlanState.NONE,
                assertNotNull(db.tasks().byLocalId(captured)).planState,
                "the backlog lives inside contexts; moving something out of the inbox is a separate decision",
            )
        }

    @Test
    fun `setting the plan while editing cascades the same way as planning does`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = givenTask(title = "Release", serverId = 11, projectLocalId = projectLocalId)
            val child = scheduled("Tag it", parent, projectLocalId)

            tasks.patch(parent, TaskEdit(planState = PlanState.BACKLOG))

            assertEquals(PlanState.BACKLOG, assertNotNull(db.tasks().byLocalId(child)).planState)
        }

    @Test
    fun `parking while editing unschedules the task and the whole open subtree`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = scheduled("Release", null, projectLocalId)
            val child = scheduled("Tag it", parent, projectLocalId)
            val grandchild = scheduled("Sign the tag", child, projectLocalId)

            tasks.patch(parent, TaskEdit(planState = PlanState.BACKLOG))

            for (localId in listOf(parent, child, grandchild)) {
                val row = assertNotNull(db.tasks().byLocalId(localId))
                assertEquals(PlanState.BACKLOG, row.planState)
                assertNull(row.dueAt, "a parked task has no day")
                assertEquals(false, row.dueHasTime, "a parked task has no time either")
            }
        }

    @Test
    fun `parking unschedules a subtask that was already planned for a day in the week`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = givenTask(title = "Release", serverId = 11, projectLocalId = projectLocalId)
            val child = scheduled("Tag it", parent, projectLocalId)
            db.tasks().update(assertNotNull(db.tasks().byLocalId(child)).copy(planState = PlanState.WEEK))

            tasks.plan(parent, PlanState.BACKLOG)

            val row = assertNotNull(db.tasks().byLocalId(child))
            assertEquals(PlanState.BACKLOG, row.planState)
            assertNull(row.dueAt, "the week's day goes with the parent into the backlog")
            assertEquals(false, row.dueHasTime)
        }

    @Test
    fun `an edit that parks a task and names a day keeps that day`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val task = givenTask(title = "Release", serverId = 11, projectLocalId = projectLocalId)
            val day = NOW + 86_400_000L

            tasks.patch(task, TaskEdit(planState = PlanState.BACKLOG, dueAt = Clearable.Set(day)))

            assertEquals(day, assertNotNull(db.tasks().byLocalId(task)).dueAt, "the edit said so explicitly")
        }

    @Test
    fun `giving a parked task a day takes it out of the backlog`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val task = givenTask(title = "Release", serverId = 11, projectLocalId = projectLocalId)
            tasks.plan(task, PlanState.BACKLOG)

            tasks.patch(task, TaskEdit(dueAt = Clearable.Set(NOW + 86_400_000L)))

            assertEquals(PlanState.NONE, assertNotNull(db.tasks().byLocalId(task)).planState)
        }

    @Test
    fun `taking a task out of the backlog takes the parked work under it along`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = givenTask(title = "Release", serverId = 11, projectLocalId = projectLocalId)
            val child = scheduled("Tag it", parent, projectLocalId)
            val grandchild = scheduled("Sign the tag", child, projectLocalId)
            tasks.plan(parent, PlanState.BACKLOG)

            tasks.plan(parent, PlanState.NONE)

            for (localId in listOf(child, grandchild)) {
                assertEquals(PlanState.NONE, assertNotNull(db.tasks().byLocalId(localId)).planState)
            }
        }

    @Test
    fun `taking a task out of the backlog leaves a subtask already in the week there`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = givenTask(title = "Release", serverId = 11, projectLocalId = projectLocalId)
            val child = scheduled("Tag it", parent, projectLocalId)
            tasks.plan(parent, PlanState.BACKLOG)
            db.tasks().update(assertNotNull(db.tasks().byLocalId(child)).copy(planState = PlanState.WEEK))

            tasks.plan(parent, PlanState.NONE)

            assertEquals(PlanState.WEEK, assertNotNull(db.tasks().byLocalId(child)).planState)
        }

    @Test
    fun `giving a parked task a day takes its parked subtasks out of the backlog too`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = givenTask(title = "Release", serverId = 11, projectLocalId = projectLocalId)
            val child = scheduled("Tag it", parent, projectLocalId)
            tasks.plan(parent, PlanState.BACKLOG)

            tasks.patch(parent, TaskEdit(dueAt = Clearable.Set(NOW + 86_400_000L)))

            assertEquals(PlanState.NONE, assertNotNull(db.tasks().byLocalId(child)).planState)
        }

    @Test
    fun `taking a task out of the week takes the planned work under it along`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = givenTask(title = "Release", serverId = 11, projectLocalId = projectLocalId)
            val child = scheduled("Tag it", parent, projectLocalId)
            val grandchild = scheduled("Sign the tag", child, projectLocalId)
            tasks.plan(parent, PlanState.WEEK)

            tasks.plan(parent, PlanState.NONE)

            for (localId in listOf(child, grandchild)) {
                val row = assertNotNull(db.tasks().byLocalId(localId))
                assertEquals(PlanState.NONE, row.planState)
                assertEquals(NOW, row.dueAt, "unplanning does not undo a day the user picked")
            }
        }

    @Test
    fun `taking a task out of the week leaves a parked subtask in the backlog`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = givenTask(title = "Release", serverId = 11, projectLocalId = projectLocalId)
            val child = scheduled("Tag it", parent, projectLocalId)
            tasks.plan(parent, PlanState.WEEK)
            db.tasks().update(assertNotNull(db.tasks().byLocalId(child)).copy(planState = PlanState.BACKLOG))

            tasks.plan(parent, PlanState.NONE)

            assertEquals(
                PlanState.BACKLOG,
                assertNotNull(db.tasks().byLocalId(child)).planState,
                "a parked subtask is a separate decision",
            )
        }

    @Test
    fun `unplanning a task through an edit takes its week subtasks out of the plan`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = givenTask(title = "Release", serverId = 11, projectLocalId = projectLocalId)
            val child = scheduled("Tag it", parent, projectLocalId)
            tasks.plan(parent, PlanState.WEEK)

            tasks.patch(parent, TaskEdit(planState = PlanState.NONE))

            assertEquals(PlanState.NONE, assertNotNull(db.tasks().byLocalId(child)).planState)
        }

    @Test
    fun `unplanning a task through an edit takes its parked subtasks out of the backlog`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = givenTask(title = "Release", serverId = 11, projectLocalId = projectLocalId)
            val child = scheduled("Tag it", parent, projectLocalId)
            tasks.plan(parent, PlanState.BACKLOG)

            tasks.patch(parent, TaskEdit(planState = PlanState.NONE))

            assertEquals(PlanState.NONE, assertNotNull(db.tasks().byLocalId(child)).planState)
        }

    @Test
    fun `planning queues one request and lets the server cascade on its side`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = givenTask(title = "Release", serverId = 11, projectLocalId = projectLocalId)
            scheduled("Tag it", parent, projectLocalId)

            tasks.plan(parent, PlanState.WEEK)

            val op = queuedOps().single() as PlanTaskOp
            assertEquals(parent, op.taskLocalId)
            assertEquals("week", op.state)
        }

    /** An open subtask with a day of its own, which is what the two cascades treat differently. */
    private suspend fun scheduled(
        title: String,
        parentLocalId: Long?,
        projectLocalId: Long,
    ): Long =
        db.tasks().insert(
            TaskRow(
                title = title,
                projectLocalId = projectLocalId,
                parentLocalId = parentLocalId,
                dueAt = NOW,
                dueHasTime = true,
                createdAt = NOW,
                updatedAt = NOW,
            ),
        )
}
