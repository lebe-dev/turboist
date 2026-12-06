package ru.tinyops.turboist.nativeapp.tasks

import ru.tinyops.turboist.core.model.Task
import ru.tinyops.turboist.nativeapp.R

/**
 * The finished work of the day, or `null` when nothing was finished on it.
 *
 * The block starts folded because it is history beside work that is still
 * waiting: worth being able to reach, and not worth the room while the day is
 * still being worked through.
 */
fun completedTodaySection(
    tasks: List<Task>,
    projectTitles: Map<Long, String>,
): TaskListSection? {
    if (tasks.isEmpty()) return null
    return TaskListSection(
        key = "completed-today",
        heading = SectionHeading.Named(R.string.native_today_completed),
        rows = taskListRows(tasks, projectTitles),
        foldedByDefault = true,
    )
}
