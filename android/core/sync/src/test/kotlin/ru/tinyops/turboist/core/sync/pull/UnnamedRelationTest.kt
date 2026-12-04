package ru.tinyops.turboist.core.sync.pull

import org.junit.Test
import ru.tinyops.turboist.core.database.entity.TaskRelationRow
import ru.tinyops.turboist.core.model.RelationType
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

/**
 * A link made on this device that the server's answer did not name.
 *
 * Adding a link normally comes back with the edge the server made, and that
 * answer names the local row. When it does not, the row waits for the server's
 * own copy in a catch-up — and the copy has to land on the same row. A second
 * row for the same pair cannot exist, so inserting one would abort the page
 * transaction and leave the device unable to sync.
 */
class UnnamedRelationTest : SyncTest() {
    @Test
    fun `the server's copy names the link this device made instead of duplicating it`() =
        runReplicaTest {
            enqueueJson(
                snapshotJson(
                    cursor = 100,
                    tasks = listOf(taskJson(31, "Sign the contract"), taskJson(32, "Start the work")),
                ),
            )
            assertTrue(puller.pull().isApplied)
            val blocker = assertNotNull(db.tasks().byServerId(31))
            val blocked = assertNotNull(db.tasks().byServerId(32))
            val localRelation =
                db.taskRelations().insert(
                    TaskRelationRow(
                        sourceTaskLocalId = blocker.localId,
                        targetTaskLocalId = blocked.localId,
                        type = RelationType.BLOCKS,
                        createdAt = NOW,
                    ),
                )

            enqueueJson(
                changesJson(
                    listOf(upsert("task_relation", 101, 41, relationJson(41, sourceTaskId = 31, targetTaskId = 32))),
                    cursor = 150,
                ),
            )

            val result = puller.pull()

            assertTrue(result.isApplied, "the page applies rather than failing on a second copy of the link")
            val relation = assertNotNull(db.taskRelations().byLocalId(localRelation))
            assertEquals(41, relation.serverId, "the local row took the server's name")
            assertEquals(1, db.taskRelations().count())
            assertEquals(150L, assertNotNull(db.syncState().get()).cursor)
        }
}
