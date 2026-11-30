package ru.tinyops.turboist.nativeapp.tasks

import ru.tinyops.turboist.core.model.Task
import ru.tinyops.turboist.core.model.view.dayOf
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId

/** The hour and minute a day chosen in hindsight is recorded at. */
private const val END_OF_DAY_HOUR = 23
private const val END_OF_DAY_MINUTE = 59

/** How one way of finishing late work is named on screen. */
sealed interface CompletionDayLabel {
    /** The task was finished just now, on the day the user is in. */
    data object Today : CompletionDayLabel

    /** The task was finished yesterday. */
    data object Yesterday : CompletionDayLabel

    /** The task was finished on the day it was due. */
    data class DueDate(val day: LocalDate) : CompletionDayLabel
}

/**
 * One day the user can say late work was finished on.
 *
 * [at] is the moment the completion is recorded with: now for today, and the
 * last minute of the day for a day named in hindsight.
 */
data class CompletionDayChoice(
    val day: LocalDate,
    val label: CompletionDayLabel,
    val at: Long,
)

/** The last minute of [day] in [zone], which is how a day chosen in hindsight is recorded. */
private fun endOfDay(
    day: LocalDate,
    zone: ZoneId,
): Long = day.atTime(END_OF_DAY_HOUR, END_OF_DAY_MINUTE).atZone(zone).toInstant().toEpochMilli()

/**
 * The days a late task can be said to have been finished on.
 *
 * Today and yesterday are always offered, because those are the two answers that
 * cover most of what actually happens. The due date is offered as well when it is
 * neither of them — the task was finished on time, just ticked off late — but
 * only for work that has really slipped: a date in the future is not a day the
 * task was finished on.
 */
fun completionDayChoices(
    task: Task,
    today: LocalDate,
    zone: ZoneId,
    now: Instant,
): List<CompletionDayChoice> {
    val yesterday = today.minusDays(1)
    val choices =
        mutableListOf(
            CompletionDayChoice(today, CompletionDayLabel.Today, now.toEpochMilli()),
            CompletionDayChoice(yesterday, CompletionDayLabel.Yesterday, endOfDay(yesterday, zone)),
        )
    val due = task.dueAt?.let { dayOf(it, zone) }
    if (due != null && due.isBefore(today) && due != yesterday) {
        choices += CompletionDayChoice(due, CompletionDayLabel.DueDate(due), endOfDay(due, zone))
    }
    return choices
}
