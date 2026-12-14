package ru.tinyops.turboist.nativeapp.tasks

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/**
 * Taking one tag off a task.
 *
 * A removal is written as the labels that stay, so the promise worth checking is
 * the one the user sees: only the tag they picked goes, the rest keep their
 * order, and nothing is queued when there is nothing to remove.
 */
class TaskLabelEditsTest {
    @Test
    fun `taking one tag off a task sends the labels that stay, in their order`() {
        val task =
            task(
                1,
                labels = listOf(label(1, "money"), label(2, "health"), label(3, "work")),
            )

        val edit = labelRemovalEdit(task, label(2, "health"))

        assertEquals(listOf("labels"), edit.touchedFields())
        assertEquals(listOf("money", "work"), edit.labels)
    }

    @Test
    fun `taking off the last tag sends an empty set rather than nothing`() {
        // An empty list is the statement "this task has no labels"; leaving the
        // field out would keep the one the user just removed.
        val edit = labelRemovalEdit(task(1, labels = listOf(label(1, "money"))), label(1, "money"))

        assertEquals(emptyList<String>(), edit.labels)
    }

    @Test
    fun `taking off a label the task does not carry changes nothing`() {
        val task = task(1, labels = listOf(label(1, "money")))

        assertTrue(labelRemovalEdit(task, label(2, "health")).touchedFields().isEmpty())
    }
}
