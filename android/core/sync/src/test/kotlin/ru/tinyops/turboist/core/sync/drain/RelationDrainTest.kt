package ru.tinyops.turboist.core.sync.drain

import org.junit.Test
import ru.tinyops.turboist.core.database.entity.TaskRelationRow
import ru.tinyops.turboist.core.model.RelationType
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/**
 * Unlinking two tasks, which shares the delete's problem: the row leaves the
 * replica in the same transaction that queues the write.
 *
 * The queue therefore has to carry the server's name for the edge itself. A
 * relation learned from a catch-up was never created by this process, so no
 * in-memory answer from a create can stand in for the row once it is gone.
 */
class RelationDrainTest : DrainTest() {
    @Test
    fun `a link learned from the server is removed by the server's own id`() =
        runReplicaTest {
            val blocker = givenSyncedTask(serverId = 41, title = "Sign the contract")
            val blocked = givenSyncedTask(serverId = 42, title = "Start the work")
            scripted.givenTask(41)
            scripted.givenTask(42)
            val relation =
                db.taskRelations().insert(
                    TaskRelationRow(
                        serverId = 900,
                        sourceTaskLocalId = blocker,
                        targetTaskLocalId = blocked,
                        type = RelationType.BLOCKS,
                        createdAt = NOW,
                    ),
                )

            tasks.removeRelation(blocked, relation)

            val result = drainer.drain()

            assertTrue(result.isDrained)
            assertEquals(1, result.sent)
            assertEquals(listOf("/api/v1/tasks/42/relations/900"), scripted.writes().map { it.path })
            assertEquals(listOf("DELETE"), scripted.writes().map { it.method })
            assertTrue(queue().isEmpty())
            assertTrue(setAside().isEmpty(), "a removal must not end up in the refused pile")
        }
}
