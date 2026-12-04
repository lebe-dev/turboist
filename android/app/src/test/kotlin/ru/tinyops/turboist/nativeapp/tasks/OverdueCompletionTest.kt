package ru.tinyops.turboist.nativeapp.tasks

import java.time.Instant
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId
import kotlin.test.Test
import kotlin.test.assertEquals

/**
 * The days late work can be said to have been finished on.
 *
 * The completion instant is what the history credits and what a repeating task
 * advances from, so the day chosen here has to land on the right end of it.
 */
class OverdueCompletionTest {
    private val zone: ZoneId = ZoneId.of("Europe/Moscow")
    private val today: LocalDate = LocalDate.of(2026, 3, 12)
    private val now: Instant = Instant.parse("2026-03-12T09:15:00Z")

    private fun millisAt(
        date: LocalDate,
        time: LocalTime,
    ): Long = date.atTime(time).atZone(zone).toInstant().toEpochMilli()

    @Test
    fun `today is recorded at the moment the task was ticked off`() {
        val choices = completionDayChoices(task(1), today, zone, now)

        assertEquals(CompletionDayLabel.Today, choices[0].label)
        assertEquals(today, choices[0].day)
        assertEquals(now.toEpochMilli(), choices[0].at)
    }

    @Test
    fun `yesterday is recorded at the end of yesterday`() {
        val choices = completionDayChoices(task(1), today, zone, now)
        val yesterday = today.minusDays(1)

        assertEquals(CompletionDayLabel.Yesterday, choices[1].label)
        assertEquals(yesterday, choices[1].day)
        assertEquals(millisAt(yesterday, LocalTime.of(23, 59)), choices[1].at)
    }

    @Test
    fun `the due date is offered when it is older than yesterday`() {
        val due = today.minusDays(4)
        val choices =
            completionDayChoices(
                task(1, dueAt = millisAt(due, LocalTime.MIDNIGHT)),
                today,
                zone,
                now,
            )

        assertEquals(CompletionDayLabel.DueDate(due), choices[2].label)
        assertEquals(millisAt(due, LocalTime.of(23, 59)), choices[2].at)
    }

    @Test
    fun `a task due yesterday has no due-date choice, since yesterday already covers it`() {
        val due = today.minusDays(1)
        val choices =
            completionDayChoices(
                task(1, dueAt = millisAt(due, LocalTime.MIDNIGHT)),
                today,
                zone,
                now,
            )

        assertEquals(2, choices.size)
    }

    @Test
    fun `a due date in the future is not a day the task was finished on`() {
        val choices =
            completionDayChoices(
                task(1, dueAt = millisAt(today.plusDays(2), LocalTime.MIDNIGHT)),
                today,
                zone,
                now,
            )

        assertEquals(2, choices.size)
    }
}
