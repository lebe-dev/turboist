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

/**
 * Moving a task to another day moves the work inside it.
 *
 * The device applies the cascade itself: a subtask left on the day the parent
 * left would contradict, on screen, the change the user just made. The server
 * applies the same rule to the request the edit queues.
 */
class DueCascadeTest : WriteTest() {
    @Test
    fun `moving a task to another day moves the whole open subtree`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = scheduled("Release", null, projectLocalId)
            val child = scheduled("Tag it", parent, projectLocalId)
            val grandchild = scheduled("Sign the tag", child, projectLocalId)
            val day = NOW + 2 * 86_400_000L

            tasks.patch(parent, TaskEdit(dueAt = Clearable.Set(day), dueHasTime = true))

            for (localId in listOf(parent, child, grandchild)) {
                val row = assertNotNull(db.tasks().byLocalId(localId))
                assertEquals(day, row.dueAt, "the subtree moves with its parent")
                assertEquals(true, row.dueHasTime)
            }
        }

    @Test
    fun `a subtask scheduled for a day of its own follows the parent`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = givenTask(title = "Release", serverId = 11, projectLocalId = projectLocalId)
            val child = scheduled("Tag it", parent, projectLocalId)
            val day = NOW + 3 * 86_400_000L

            tasks.patch(parent, TaskEdit(dueAt = Clearable.Set(day)))

            val row = assertNotNull(db.tasks().byLocalId(child))
            assertEquals(day, row.dueAt)
            assertEquals(false, row.dueHasTime, "the parent's time flag travels with the day")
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
                        dueAt = NOW,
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
                        dueAt = NOW,
                        createdAt = NOW,
                        updatedAt = NOW,
                    ),
                )

            tasks.patch(parent, TaskEdit(dueAt = Clearable.Set(NOW + 86_400_000L)))

            assertEquals(NOW, assertNotNull(db.tasks().byLocalId(done)).dueAt, "finished work is history")
            assertEquals(NOW, assertNotNull(db.tasks().byLocalId(captured)).dueAt, "the inbox is left alone")
        }

    @Test
    fun `repeating the same day leaves the subtree where it is`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = scheduled("Release", null, projectLocalId)
            val child = scheduled("Tag it", parent, projectLocalId)
            val own = NOW + 3 * 86_400_000L
            db.tasks().update(assertNotNull(db.tasks().byLocalId(child)).copy(dueAt = own))

            tasks.patch(parent, TaskEdit(dueAt = Clearable.Set(NOW)))

            assertEquals(own, assertNotNull(db.tasks().byLocalId(child)).dueAt)
        }

    @Test
    fun `clearing the date leaves the subtasks on the day they were scheduled for`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = scheduled("Release", null, projectLocalId)
            val child = scheduled("Tag it", parent, projectLocalId)

            tasks.patch(parent, TaskEdit(dueAt = Clearable.Clear))

            val row = assertNotNull(db.tasks().byLocalId(child))
            assertEquals(NOW, row.dueAt, "clearing is not a move to another day")
        }

    @Test
    fun `a task parked with a day keeps the subtree in the backlog without one`() =
        runTest {
            val projectLocalId = givenProject(givenContext())
            val parent = givenTask(title = "Release", serverId = 11, projectLocalId = projectLocalId)
            val child = scheduled("Tag it", parent, projectLocalId)

            tasks.patch(parent, TaskEdit(planState = PlanState.BACKLOG, dueAt = Clearable.Set(NOW + 86_400_000L)))

            val row = assertNotNull(db.tasks().byLocalId(child))
            assertEquals(null, row.dueAt, "a parked task has no day")
            assertEquals(PlanState.BACKLOG, row.planState)
        }

    /** An open subtask already carrying a day, which the cascade overwrites. */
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
