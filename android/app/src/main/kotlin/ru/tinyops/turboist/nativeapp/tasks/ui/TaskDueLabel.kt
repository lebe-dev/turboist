package ru.tinyops.turboist.nativeapp.tasks.ui

import androidx.compose.runtime.Composable
import androidx.compose.ui.res.stringResource
import ru.tinyops.turboist.core.model.Task
import ru.tinyops.turboist.core.model.view.RelativeDay
import ru.tinyops.turboist.core.model.view.dayOf
import ru.tinyops.turboist.core.model.view.relativeDay
import ru.tinyops.turboist.nativeapp.R
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale
import java.util.concurrent.ConcurrentHashMap

/**
 * How a due date reads on a row: a named day where the day has a name, a short
 * date otherwise, followed by the time when the task was given one.
 *
 * A task due "on the 9th" and a task due "at 12:34 on the 9th" are different
 * statements, and only the second one has a time to show. Printing midnight for
 * the first would invent a deadline the user never set.
 */
@Composable
fun dueLabel(
    task: Task,
    zone: ZoneId,
    today: LocalDate,
): String? {
    val dueAt = task.dueAt ?: return null
    val day = dayOf(dueAt, zone)
    val named =
        when (relativeDay(day, today)) {
            RelativeDay.TODAY -> stringResource(R.string.common_today)
            RelativeDay.TOMORROW -> stringResource(R.string.common_tomorrow)
            RelativeDay.YESTERDAY -> stringResource(R.string.common_yesterday)
            RelativeDay.OTHER -> day.format(DueFormats.date())
        }
    if (!task.dueHasTime) return named
    val time =
        Instant.ofEpochMilli(dueAt)
            .atZone(zone)
            .toLocalTime()
            .format(DueFormats.time())
    return "$named · $time"
}

/**
 * The localized formatters a row's due date is written with, built once per
 * locale. Building one resolves the locale's pattern, and a list scrolling past
 * a screenful of dated rows would otherwise pay that on every row it draws.
 *
 * Keyed by the formatting locale exactly as the factory methods read it, so a
 * change of language is picked up on the next row drawn.
 */
private object DueFormats {
    private val dates = ConcurrentHashMap<Locale, DateTimeFormatter>()
    private val times = ConcurrentHashMap<Locale, DateTimeFormatter>()

    fun date(): DateTimeFormatter =
        dates.getOrPut(Locale.getDefault(Locale.Category.FORMAT)) {
            DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM)
        }

    fun time(): DateTimeFormatter =
        times.getOrPut(Locale.getDefault(Locale.Category.FORMAT)) {
            DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT)
        }
}

/** A date written the way a row writes it, for places that name a day outside a row. */
fun mediumDateLabel(day: LocalDate): String = day.format(DueFormats.date())

/** The heading of a day block: a named day where there is one, a full date otherwise. */
@Composable
fun dayHeadingLabel(
    day: LocalDate?,
    relative: RelativeDay?,
): String =
    when {
        day == null -> stringResource(R.string.common_noDate)
        relative == RelativeDay.TODAY -> stringResource(R.string.common_today)
        relative == RelativeDay.TOMORROW -> stringResource(R.string.common_tomorrow)
        relative == RelativeDay.YESTERDAY -> stringResource(R.string.common_yesterday)
        else -> day.format(DateTimeFormatter.ofLocalizedDate(FormatStyle.FULL))
    }

/** How a due date reads against today — the two states worth emphasising, and everything else. */
enum class DueUrgency {
    /** The day has passed. */
    OVERDUE,

    /** The day is today. */
    TODAY,

    /** Any other day, and a task with no due date at all. */
    ORDINARY,
}

/**
 * Which of the three a task's due date falls into.
 *
 * Compared by calendar day rather than by instant, exactly as the server and the
 * web client compare it: a task due at nine this morning is still due today at
 * lunchtime, and reading it as overdue would nag about work that is not late.
 */
fun dueUrgency(
    dueAt: Long?,
    zone: ZoneId,
    today: LocalDate,
): DueUrgency {
    val day = dayOf(dueAt ?: return DueUrgency.ORDINARY, zone)
    return when {
        day.isBefore(today) -> DueUrgency.OVERDUE
        day == today -> DueUrgency.TODAY
        else -> DueUrgency.ORDINARY
    }
}
