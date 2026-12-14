package ru.tinyops.turboist.nativeapp.tasks

import ru.tinyops.turboist.core.model.Label
import ru.tinyops.turboist.core.model.Task
import ru.tinyops.turboist.core.sync.write.TaskEdit

/**
 * Taking one tag off a task, as the edit that does it.
 *
 * The label field is read and written as a set of names, so a removal is the
 * remaining set rather than an instruction to drop one: everything the task
 * carries besides [label] is kept, in the order it already has. A label the task
 * does not carry sends nothing at all.
 *
 * Recording an automatically applied label as deliberately removed is the sync
 * layer's work, so a removal made here is retried offline like any other write.
 */
fun labelRemovalEdit(
    task: Task,
    label: Label,
): TaskEdit {
    val names = task.labels.map { it.name }
    val remaining = names.filterNot { it == label.name }
    if (remaining.size == names.size) return TaskEdit()
    return TaskEdit(labels = remaining)
}
