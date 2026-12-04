package ru.tinyops.turboist.core.model

/**
 * A task title with the spaces and full stops it ends with taken off.
 *
 * Empty when nothing but stops was typed, so a caller that needs a title can
 * tell there is none.
 */
fun String.withoutTitleTail(): String = trim().trimEnd { it == '.' || it.isWhitespace() }

/**
 * The title a task is written down with: [withoutTitleTail], except that a title
 * made only of stops is kept as typed, since stripping it would leave nothing to
 * write down.
 */
fun String.asTaskTitle(): String {
    val trimmed = trim()
    return trimmed.withoutTitleTail().ifEmpty { trimmed }
}
