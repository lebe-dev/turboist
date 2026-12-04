package ru.tinyops.turboist.core.model

import kotlin.test.Test
import kotlin.test.assertEquals

class TaskTitleTest {
    @Test
    fun `spaces and stops at the end are taken off`() {
        assertEquals("Buy milk", "  Buy milk. ".withoutTitleTail())
        assertEquals("Wait", "Wait... ".withoutTitleTail())
        assertEquals("Read v1.2 notes", "Read v1.2 notes . .".withoutTitleTail())
    }

    @Test
    fun `dots inside a title are kept`() {
        assertEquals("v1.2 release", "v1.2 release".withoutTitleTail())
    }

    @Test
    fun `a title made only of stops is empty without its tail`() {
        assertEquals("", " ... ".withoutTitleTail())
        assertEquals("...", " ... ".asTaskTitle())
    }
}
