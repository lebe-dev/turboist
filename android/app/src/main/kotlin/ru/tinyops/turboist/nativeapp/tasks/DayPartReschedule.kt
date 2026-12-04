package ru.tinyops.turboist.nativeapp.tasks

import ru.tinyops.turboist.core.model.DayPart
import ru.tinyops.turboist.core.model.Task
import ru.tinyops.turboist.core.model.view.dayOf
import ru.tinyops.turboist.core.network.Clearable
import ru.tinyops.turboist.core.sync.write.TaskEdit
import java.time.LocalDate
import java.time.ZoneId

/**
 * Moves a task to another phase of the day, putting a task whose day has gone by
 * on today: choosing a phase for late work is a decision about today, not about
 * the day it should have been done.
 *
 * A task already in the chosen phase still moves, because the day it belongs to
 * is what changes. The time of day is dropped with the old date, exactly as it
 * is when an overdue task is rescheduled by hand: the user picked a phase, not
 * an hour.
 */
fun dayPartEdit(
    task: Task,
    part: DayPart,
    zone: ZoneId,
    today: LocalDate,
): TaskEdit {
    if (part == DayPart.UNKNOWN) return TaskEdit()
    val phase = dayPartEdit(task, part)
    val late = task.dueAt?.let { dayOf(it, zone).isBefore(today) } ?: false
    if (!late) return phase
    val todayStart = today.atStartOfDay(zone).toInstant().toEpochMilli()
    return TaskEdit(
        dayPart = phase.dayPart,
        dueAt = Clearable.Set(todayStart),
        dueHasTime = if (task.dueHasTime) false else null,
    )
}
