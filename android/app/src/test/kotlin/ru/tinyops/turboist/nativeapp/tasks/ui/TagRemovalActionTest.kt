package ru.tinyops.turboist.nativeapp.tasks.ui

import ru.tinyops.turboist.nativeapp.tasks.label
import ru.tinyops.turboist.nativeapp.tasks.task
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull

/**
 * What a tap on a tag offers.
 *
 * The chip itself is Compose, but the part worth pinning down is the action it
 * opens: it has to reach the host with the task and the tag the user tapped, and
 * it has to be absent on a row whose host cannot write, where tags stay facts
 * rather than buttons.
 */
class TagRemovalActionTest {
    @Test
    fun `a tag on a writable row offers to take that very tag off that very task`() {
        val health = label(2, "health")
        val subject = task(7, labels = listOf(label(1, "money"), health))
        val removed = mutableListOf<Pair<Long, String>>()

        val action =
            tagRemovalAction(subject, health) { task, label ->
                removed += task.localId to label.name
            }

        assertNotNull(action)
        action()
        assertEquals(listOf(7L to "health"), removed)
    }

    @Test
    fun `a tag on a read-only row has no action at all`() {
        assertNull(tagRemovalAction(task(7), label(2, "health"), null))
    }
}
