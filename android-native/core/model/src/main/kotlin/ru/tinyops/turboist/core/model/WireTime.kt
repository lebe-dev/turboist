package ru.tinyops.turboist.core.model

import java.time.DateTimeException
import java.time.Instant
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.ZoneOffset
import java.time.format.DateTimeFormatter
import java.time.format.DateTimeParseException

/**
 * The single conversion between the timestamps the API speaks and the numbers the
 * replica stores.
 *
 * Every timestamp on the wire is UTC with exactly three fractional digits and a
 * literal `Z` — `2024-03-09T12:34:56.789Z`. On the device the same instant is one
 * `Long` of epoch milliseconds, which sorts, compares and indexes without parsing
 * anything.
 *
 * Writing is strict, because the server accepts only its own format. Reading is
 * lenient over ISO-8601 instants — a value with a different fractional precision
 * or a numeric offset still names an unambiguous moment, and refusing it would
 * cost the user a whole page of data over a formatting detail. Anything finer
 * than a millisecond is truncated, never rounded, so a timestamp can never move
 * forward past the moment it names.
 */
object WireTime {
    /** The exact shape the server emits and accepts. */
    const val FORMAT: String = "uuuu-MM-dd'T'HH:mm:ss.SSS'Z'"

    private val formatter: DateTimeFormatter =
        DateTimeFormatter.ofPattern(FORMAT).withZone(ZoneOffset.UTC)

    // Reading goes through the offset form rather than through Instant.parse:
    // it accepts both `Z` and a numeric offset on every platform level the app
    // supports, whereas Instant.parse only learned numeric offsets on newer
    // runtimes and would fail on an older device.
    private val reader: DateTimeFormatter = DateTimeFormatter.ISO_OFFSET_DATE_TIME

    /** Epoch milliseconds to the wire form. */
    fun format(epochMillis: Long): String = formatter.format(Instant.ofEpochMilli(epochMillis))

    /** Epoch milliseconds to the wire form, passing an absent value through. */
    fun formatOrNull(epochMillis: Long?): String? = epochMillis?.let(::format)

    /**
     * The wire form to epoch milliseconds.
     *
     * @throws IllegalArgumentException when the text does not name an instant.
     */
    fun parse(text: String): Long =
        parseOrNull(text) ?: throw IllegalArgumentException("timestamp is not an ISO-8601 instant")

    /** The wire form to epoch milliseconds, answering `null` for absent, blank or malformed input. */
    fun parseOrNull(text: String?): Long? {
        if (text.isNullOrBlank()) return null
        val trimmed = text.trim()
        canonicalUtcMillis(trimmed)?.let { return it }
        return try {
            OffsetDateTime.parse(trimmed, reader).toInstant().toEpochMilli()
        } catch (_: DateTimeParseException) {
            null
        } catch (_: ArithmeticException) {
            // An instant so far from the epoch that milliseconds do not fit in a Long.
            null
        }
    }

    /**
     * Reads the shape the server actually sends — `yyyy-MM-ddTHH:mm:ss`, an
     * optional fraction of one to nine digits, and `Z` — by hand, answering
     * `null` for anything else so the ISO reader decides it.
     *
     * A complete copy of a workspace carries tens of thousands of timestamps,
     * and the general reader, which is case-insensitive and resolves fields one
     * at a time, made reading them the most expensive part of applying the copy.
     * The answer is the reader's own, which the tests hold this to.
     */
    private fun canonicalUtcMillis(text: String): Long? {
        if (!hasCanonicalFrame(text)) return null
        val millis = fractionMillis(text) ?: return null
        val clock = clockSeconds(text) ?: return null
        val day = epochDay(text) ?: return null
        return (day * SECONDS_PER_DAY + clock) * MILLIS_PER_SECOND + millis
    }

    /** True when the separators of `yyyy-MM-ddTHH:mm:ss…Z` are where the shape puts them. */
    private fun hasCanonicalFrame(text: String): Boolean {
        val bounded = text.length >= SHORTEST && text.last().equals('Z', ignoreCase = true)
        val date = bounded && text[FIRST_DASH_AT] == '-' && text[SECOND_DASH_AT] == '-'
        val time = text.length >= SHORTEST && text[FIRST_COLON_AT] == ':' && text[SECOND_COLON_AT] == ':'
        return date && time && text[TIME_MARK_AT].equals('T', ignoreCase = true)
    }

    /** Seconds into the day, or `null` when a field is not a time of day. */
    private fun clockSeconds(text: String): Long? {
        val hour = number(text, HOUR_AT, PAIR)
        val minute = number(text, MINUTE_AT, PAIR)
        val second = number(text, SECOND_AT, PAIR)
        if (hour !in 0 until HOURS_PER_DAY || minute !in 0 until SIXTY || second !in 0 until SIXTY) return null
        return hour * SECONDS_PER_HOUR + minute * SECONDS_PER_MINUTE + second
    }

    /** Days since the epoch, or `null` when the date is not one the calendar has. */
    private fun epochDay(text: String): Long? {
        val year = number(text, YEAR_AT, YEAR_WIDTH)
        val month = number(text, MONTH_AT, PAIR)
        val day = number(text, DAY_AT, PAIR)
        if (year < 0 || month < 0 || day < 0) return null
        return try {
            LocalDate.of(year, month, day).toEpochDay()
        } catch (_: DateTimeException) {
            null
        }
    }

    /**
     * The whole milliseconds of the fraction, truncated, or `null` for a shape
     * left to the reader.
     */
    private fun fractionMillis(text: String): Int? {
        if (text.length == SHORTEST) return 0
        val count = text.length - FRACTION_AT - 1
        val digitsValid = count in 1..MAX_FRACTION_DIGITS && number(text, FRACTION_AT, count) >= 0
        if (text[DOT_AT] != '.' || !digitsValid) return null
        val kept = minOf(count, MILLI_DIGITS)
        var millis = number(text, FRACTION_AT, kept)
        repeat(MILLI_DIGITS - kept) { millis *= DECIMAL }
        return millis
    }

    /** The number spelled by [width] ASCII digits at [start], or -1 when any of them is not one. */
    private fun number(
        text: String,
        start: Int,
        width: Int,
    ): Int {
        var value = 0
        for (i in start until start + width) {
            val c = text[i]
            if (c !in '0'..'9') return -1
            value = value * DECIMAL + (c - '0')
        }
        return value
    }

    // Where each part of `yyyy-MM-ddTHH:mm:ss.fffZ` sits.
    private const val YEAR_AT = 0
    private const val YEAR_WIDTH = 4
    private const val FIRST_DASH_AT = 4
    private const val MONTH_AT = 5
    private const val SECOND_DASH_AT = 7
    private const val DAY_AT = 8
    private const val TIME_MARK_AT = 10
    private const val HOUR_AT = 11
    private const val FIRST_COLON_AT = 13
    private const val MINUTE_AT = 14
    private const val SECOND_COLON_AT = 16
    private const val SECOND_AT = 17
    private const val DOT_AT = 19
    private const val FRACTION_AT = 20
    private const val PAIR = 2

    /** `yyyy-MM-ddTHH:mm:ssZ`, the shortest text the hand reader accepts. */
    private const val SHORTEST = 20
    private const val MAX_FRACTION_DIGITS = 9
    private const val MILLI_DIGITS = 3
    private const val DECIMAL = 10
    private const val HOURS_PER_DAY = 24
    private const val SIXTY = 60
    private const val SECONDS_PER_DAY = 86_400L
    private const val SECONDS_PER_HOUR = 3_600L
    private const val SECONDS_PER_MINUTE = 60L
    private const val MILLIS_PER_SECOND = 1_000L
}
