package ru.tinyops.turboist.core.sync.drain

import org.junit.Test
import ru.tinyops.turboist.core.network.ApiErrorCodes
import ru.tinyops.turboist.core.sync.write.NewTask
import ru.tinyops.turboist.core.sync.write.SettingsWriteRepo
import ru.tinyops.turboist.core.sync.write.TaskDestination
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/**
 * The weekly focus lock on its way to the server, and the server's own refusal
 * on the way back.
 */
class WeekLockDrainTest : DrainTest() {
    @Test
    fun `turning the week lock on is sent once, under its own key`() =
        runReplicaTest {
            SettingsWriteRepo(db, writer).lockWeek()

            val result = drainer.drain()

            assertTrue(result.isDrained)
            assertEquals(1, result.sent)
            val sent = scripted.seen.single { !it.path.startsWith(ScriptedServer.SYNC_PREFIX) }
            assertEquals("POST", sent.method)
            assertEquals(ScriptedServer.WEEK_LOCK, sent.path)
            assertEquals("op-1", sent.key)
            assertTrue(queue().isEmpty())
        }

    @Test
    fun `a write the server's week lock refuses is set aside under that reason`() =
        runReplicaTest {
            tasks.create(TaskDestination.Inbox, NewTask(title = "This week, please", dueAt = NOW))
            tasks.create(TaskDestination.Inbox, NewTask(title = "Unrelated"))
            scripted.faults +=
                ScriptedServer.Fault.Refuse(
                    409,
                    ApiErrorCodes.WEEK_LOCKED,
                    """{"lockedUntil":"2024-03-11T00:00:00.000Z","projectId":null}""",
                )

            val result = drainer.drain()

            assertTrue(result.isDrained)
            assertEquals(1, result.quarantined)
            assertEquals(1, result.sent)
            assertEquals(ApiErrorCodes.WEEK_LOCKED, setAside().single().errorCode)
        }
}
